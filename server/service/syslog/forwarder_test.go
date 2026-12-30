package syslog

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

const waitTime = 5 * time.Second

func startForwarder(t *testing.T, config Config, configure ...func(*forwarder)) *forwarder {
	t.Helper()

	f := newForwarder(config, &counters{})
	f.minBackoff = 5 * time.Millisecond
	f.maxBackoff = 20 * time.Millisecond
	for _, apply := range configure {
		apply(f)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(waitTime):
			t.Error("forwarder did not stop")
		}
	})
	return f
}

func configFor(t *testing.T, address net.Addr, protocol string) Config {
	t.Helper()

	host, port, err := net.SplitHostPort(address.String())
	if err != nil {
		t.Fatal(err)
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return Config{Enabled: true, Host: host, Port: number, Protocol: protocol}
}

func listenUDP(t *testing.T, address string) net.PacketConn {
	t.Helper()

	conn, err := net.ListenPacket("udp", address)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", address, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readDatagram(t *testing.T, conn net.PacketConn) string {
	t.Helper()

	buffer := make([]byte, 65536)
	_ = conn.SetReadDeadline(time.Now().Add(waitTime))
	n, _, err := conn.ReadFrom(buffer)
	if err != nil {
		t.Fatal(err)
	}
	return string(buffer[:n])
}

// accept returns a reader for the octet-counted frames of the next connection.
func accept(t *testing.T, listener net.Listener) (net.Conn, func() string) {
	t.Helper()

	type result struct {
		conn net.Conn
		err  error
	}
	accepted := make(chan result, 1)
	go func() {
		conn, err := listener.Accept()
		accepted <- result{conn, err}
	}()

	var conn net.Conn
	select {
	case r := <-accepted:
		if r.err != nil {
			t.Fatal(r.err)
		}
		conn = r.conn
	case <-time.After(waitTime):
		t.Fatal("no connection")
	}
	t.Cleanup(func() { _ = conn.Close() })

	reader := bufio.NewReader(conn)
	return conn, func() string {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(waitTime))
		prefix, err := reader.ReadString(' ')
		if err != nil {
			t.Fatal(err)
		}
		length, err := strconv.Atoi(strings.TrimSuffix(prefix, " "))
		if err != nil {
			t.Fatalf("not an octet count: %q", prefix)
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(reader, payload); err != nil {
			t.Fatal(err)
		}
		return string(payload)
	}
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()

	deadline := time.Now().Add(waitTime)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestForwardUDP(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			receiver := listenUDP(t, address)
			f := startForwarder(t, configFor(t, receiver.LocalAddr(), ProtocolUDP))

			f.enqueue(testMessage("over udp"))

			if got, want := readDatagram(t, receiver), string(testMessage("over udp").format(ProtocolUDP)); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			eventually(t, "the sent counter", func() bool { return f.counters.sent.Load() == 1 })
		})
	}
}

func TestForwardTCP(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			listener, err := net.Listen("tcp", address)
			if err != nil {
				t.Skipf("cannot listen on %s: %v", address, err)
			}
			t.Cleanup(func() { _ = listener.Close() })
			f := startForwarder(t, configFor(t, listener.Addr(), ProtocolTCP))

			f.enqueue(testMessage("first\nline"))
			f.enqueue(testMessage("second"))
			_, next := accept(t, listener)

			if got := next(); !strings.HasSuffix(got, " first\nline") {
				t.Fatalf("got %q", got)
			}
			if got := next(); !strings.HasSuffix(got, " second") {
				t.Fatalf("got %q", got)
			}
			if connected, lastError := f.status(); !connected || lastError != "" {
				t.Fatalf("status = %v %q", connected, lastError)
			}
		})
	}
}

func TestForwardTCPReconnects(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	f := startForwarder(t, configFor(t, listener.Addr(), ProtocolTCP))

	f.enqueue(testMessage("before"))
	conn, next := accept(t, listener)
	next()

	_ = conn.Close()
	_, next = accept(t, listener)
	// the reason stays empty only once the new connection is up
	eventually(t, "the new connection", func() bool { connected, _ := f.status(); return connected })
	f.enqueue(testMessage("after"))

	if got := next(); !strings.HasSuffix(got, " after") {
		t.Fatalf("got %q", got)
	}
}

func testCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "syslog test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(certificate)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func listenTLS(t *testing.T, certificate tls.Certificate) net.Listener {
	t.Helper()

	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func TestForwardTLS(t *testing.T) {
	certificate, pool := testCertificate(t)
	listener := listenTLS(t, certificate)
	f := startForwarder(t, configFor(t, listener.Addr(), ProtocolTLS), func(f *forwarder) { f.rootCAs = pool })

	f.enqueue(testMessage("secret"))
	_, next := accept(t, listener)

	if got := next(); !strings.HasSuffix(got, " secret") {
		t.Fatalf("got %q", got)
	}
}

func TestForwardTLSRejectsUnknownCertificate(t *testing.T) {
	certificate, _ := testCertificate(t)
	listener := listenTLS(t, certificate)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(io.Discard, conn)
				_ = conn.Close()
			}()
		}
	}()
	f := startForwarder(t, configFor(t, listener.Addr(), ProtocolTLS))

	f.enqueue(testMessage("secret"))

	eventually(t, "the certificate error", func() bool {
		_, lastError := f.status()
		return strings.Contains(lastError, "certificate")
	})
	if connected, _ := f.status(); connected || f.counters.sent.Load() != 0 {
		t.Fatal("nothing may be sent to an untrusted receiver")
	}
}

func TestQueueDropsNewestWhenFull(t *testing.T) {
	f := newForwarder(Config{Enabled: true, Host: "127.0.0.1", Port: 1, Protocol: ProtocolTCP}, &counters{})

	for i := 0; i < queueSize+10; i++ {
		f.enqueue(testMessage(fmt.Sprint(i)))
	}

	if got := f.counters.dropped.Load(); got != 10 {
		t.Fatalf("dropped = %d", got)
	}
	if got := (<-f.queue).Text; got != "0" {
		t.Fatalf("oldest message = %q", got)
	}
}

func TestUnreachableReceiverKeepsMessages(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr()
	_ = listener.Close()

	f := startForwarder(t, configFor(t, address, ProtocolTCP))
	f.enqueue(testMessage("waiting"))
	eventually(t, "a connection error", func() bool {
		_, lastError := f.status()
		return lastError != ""
	})

	listener, err = net.Listen("tcp", address.String())
	if err != nil {
		t.Skipf("port taken meanwhile: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	_, next := accept(t, listener)

	if got := next(); !strings.HasSuffix(got, " waiting") {
		t.Fatalf("got %q", got)
	}
	if got := f.counters.dropped.Load(); got != 0 {
		t.Fatalf("dropped = %d", got)
	}
}

func TestStopDoesNotWaitForAStalledReceiver(t *testing.T) {
	certificate, pool := testCertificate(t)
	plain, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plain.Close() })

	for protocol, listener := range map[string]net.Listener{ProtocolTCP: plain, ProtocolTLS: listenTLS(t, certificate)} {
		t.Run(protocol, func(t *testing.T) {
			release := make(chan struct{})
			t.Cleanup(func() { close(release) })
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				raw := conn
				if secure, ok := conn.(*tls.Conn); ok {
					if secure.Handshake() != nil {
						return
					}
					raw = secure.NetConn()
				}
				_ = raw.(*net.TCPConn).SetReadBuffer(4096)
				<-release // never read
			}()

			f := newForwarder(configFor(t, listener.Addr(), protocol), &counters{})
			f.rootCAs = pool
			for i := 0; i < queueSize; i++ {
				f.enqueue(testMessage(strings.Repeat("x", maxStream)))
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan struct{})
			go func() {
				defer close(done)
				f.run(ctx)
			}()

			// wait until the socket buffers are full and a write blocks
			eventually(t, "the first write", func() bool { return f.counters.sent.Load() > 0 })
			var sent uint64
			for now := f.counters.sent.Load(); now != sent; now = f.counters.sent.Load() {
				sent = now
				time.Sleep(200 * time.Millisecond)
			}
			if sent >= queueSize {
				t.Skip("the socket buffers took the whole queue")
			}

			cancel()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("run still blocked after cancel")
			}
		})
	}
}
