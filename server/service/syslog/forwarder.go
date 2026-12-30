package syslog

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	// Messages held in memory while the receiver is slow or away.
	queueSize = 1024

	dialTimeout  = 10 * time.Second
	writeTimeout = 10 * time.Second
	// UDP has no connection: resolve the server name again from time to time.
	udpRefresh = 5 * time.Minute
	// A connection that lives this long ends an outage.
	stableAfter = 30 * time.Second
)

// counters outlive a change of settings, as metrics expect.
type counters struct {
	sent    atomic.Uint64
	dropped atomic.Uint64
}

// forwarder sends queued messages to one receiver.
type forwarder struct {
	config     Config
	counters   *counters
	queue      chan Message
	rootCAs    *x509.CertPool // nil: system trust store
	minBackoff time.Duration
	maxBackoff time.Duration

	mu        sync.Mutex
	connected bool
	lastError string

	outage bool // an outage has been logged and has not ended
}

func newForwarder(config Config, counters *counters) *forwarder {
	return &forwarder{
		config:     config,
		counters:   counters,
		queue:      make(chan Message, queueSize),
		minBackoff: time.Second,
		maxBackoff: 30 * time.Second,
	}
}

// enqueue never blocks: if the queue is full, the message is dropped.
func (f *forwarder) enqueue(message Message) {
	select {
	case f.queue <- message:
	default:
		f.counters.dropped.Add(1)
	}
}

func (f *forwarder) status() (bool, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connected, f.lastError
}

func (f *forwarder) setStatus(connected bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connected = connected
	if err != nil {
		f.lastError = err.Error()
	} else if connected {
		f.lastError = ""
	}
}

func (f *forwarder) dial(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	dialer := net.Dialer{KeepAlive: 30 * time.Second}
	switch f.config.Protocol {
	case ProtocolUDP:
		return dialer.DialContext(ctx, "udp", f.config.address())
	case ProtocolTLS:
		tlsDialer := tls.Dialer{NetDialer: &dialer, Config: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    f.rootCAs,
		}}
		return tlsDialer.DialContext(ctx, "tcp", f.config.address())
	default:
		return dialer.DialContext(ctx, "tcp", f.config.address())
	}
}

// run connects, sends and reconnects until ctx ends.
func (f *forwarder) run(ctx context.Context) {
	backoff := f.minBackoff

	for ctx.Err() == nil {
		conn, err := f.dial(ctx)
		if err == nil {
			f.setStatus(true, nil)
			if f.config.Protocol == ProtocolUDP {
				f.logRestored() // there is no connection to wait for
			}
			started := time.Now()
			// Stopping must not wait for a receiver that no longer reads.
			stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
			err = f.send(ctx, conn)
			stop()
			closeConn(ctx, conn)
			if time.Since(started) >= stableAfter {
				backoff = f.minBackoff
			}
		}
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			continue // UDP refresh
		}

		f.setStatus(false, err)
		f.logOutage(err)

		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, f.maxBackoff)
	}

	f.setStatus(false, nil)
}

// closeConn drops the connection. When stopping, the TLS close notification is
// skipped: to a stalled receiver it blocks for seconds.
func closeConn(ctx context.Context, conn net.Conn) {
	if secure, ok := conn.(*tls.Conn); ok && ctx.Err() != nil {
		conn = secure.NetConn()
	}
	_ = conn.Close()
}

// logOutage reports the start of an outage once. The message is queued like
// any other, and the file log does not grow while the receiver flaps.
func (f *forwarder) logOutage(err error) {
	if !f.outage {
		f.outage = true
		log.Warnf("syslog forwarding: receiver unreachable: %v", err)
	}
}

func (f *forwarder) logRestored() {
	if f.outage {
		f.outage = false
		log.Info("syslog forwarding: receiver reachable again")
	}
}

// send writes queued messages to conn until ctx ends (nil), the UDP socket is
// due for a refresh (nil) or the connection fails.
func (f *forwarder) send(ctx context.Context, conn net.Conn) error {
	var refresh, stable <-chan time.Time
	var closed chan error

	if f.config.Protocol == ProtocolUDP {
		refresh = time.After(udpRefresh)
	} else {
		stable = time.After(stableAfter)
		// Receivers never send data, so a returning read means the peer is
		// gone. Noticing it here loses fewer messages than the next write.
		closed = make(chan error, 1)
		go func() {
			_, err := io.Copy(io.Discard, conn)
			if err == nil {
				err = errors.New("connection closed by the receiver")
			}
			closed <- err
		}()
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-refresh:
			return nil
		case <-stable:
			f.logRestored()
		case err := <-closed:
			return err
		case message := <-f.queue:
			payload := frame(f.config.Protocol, message.format(f.config.Protocol))
			_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if ctx.Err() != nil {
				return nil // the line above may have undone the deadline of a stop
			}
			if _, err := conn.Write(payload); err != nil {
				f.counters.dropped.Add(1)
				if f.config.Protocol != ProtocolUDP {
					return err
				}
				// An unreachable UDP receiver makes single writes fail.
				f.setStatus(true, err)
				continue
			}
			f.counters.sent.Add(1)
		}
	}
}
