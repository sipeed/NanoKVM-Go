package syslog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"

	"NanoKVM-Server/proto"
)

const serverAppName = "NanoKVM-Server"

// Service owns the settings and the running forwarder. It is also the logrus
// hook for the server's own messages, which do not reach journald.
type Service struct {
	path        string
	openJournal openJournalFunc
	counters    counters
	current     atomic.Pointer[forwarder]
	hostname    string
	procID      string

	mu     sync.Mutex // serializes changes of the settings
	config Config
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

var (
	defaultService     *Service
	defaultServiceOnce sync.Once
)

// Default returns the service of the running server.
func Default() *Service {
	defaultServiceOnce.Do(func() {
		defaultService = NewService(ConfigFile)
		log.AddHook(defaultService)
	})
	return defaultService
}

// NewService returns a stopped service using the settings file at path.
func NewService(path string) *Service {
	hostname, _ := os.Hostname()
	return &Service{
		path:        path,
		openJournal: openJournalctl,
		hostname:    hostname,
		procID:      strconv.Itoa(os.Getpid()),
		config:      DefaultConfig(),
	}
}

// Start reads the stored settings and starts forwarding if they say so.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()

	config, err := LoadConfig(s.path)
	if err != nil {
		log.Errorf("syslog forwarding disabled: %v", err)
	}
	s.apply(config)
}

// Stop ends forwarding and waits for its goroutines.
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop()
}

// Counters returns the messages sent and dropped since the server started.
func (s *Service) Counters() (sent, dropped uint64) {
	return s.counters.sent.Load(), s.counters.dropped.Load()
}

func (s *Service) stop() {
	s.current.Store(nil)
	if s.cancel != nil {
		s.cancel()
		s.wg.Wait()
		s.cancel = nil
	}
}

// apply replaces the running forwarder. s.mu must be held.
func (s *Service) apply(config Config) {
	s.stop()
	s.config = config
	if !config.Enabled {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	f := newForwarder(config, &s.counters)
	s.current.Store(f)

	// Changing the settings must not send the same entries again. Until
	// something was delivered (say, after a typo in the server name), the
	// backlog is still wanted.
	backlog := journalBacklog
	if s.counters.sent.Load() > 0 {
		backlog = 0
	}

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		f.run(ctx)
	}()
	go func() {
		defer s.wg.Done()
		followJournal(ctx, s.openJournal, backlog, journalRetry, f.enqueue, func() { s.counters.dropped.Add(1) })
	}()
}

// Levels implements logrus.Hook.
func (s *Service) Levels() []log.Level {
	return log.AllLevels
}

// Fire implements logrus.Hook. It must not log.
func (s *Service) Fire(entry *log.Entry) error {
	f := s.current.Load()
	if f == nil {
		return nil
	}

	f.enqueue(Message{
		Facility: facilityDaemon,
		Severity: severityOf(entry.Level),
		Time:     entry.Time,
		Hostname: s.hostname,
		AppName:  serverAppName,
		ProcID:   s.procID,
		Text:     textOf(entry),
	})
	return nil
}

func severityOf(level log.Level) int {
	switch level {
	case log.PanicLevel, log.FatalLevel:
		return severityCritical
	case log.ErrorLevel:
		return severityError
	case log.WarnLevel:
		return severityWarning
	case log.InfoLevel:
		return severityInfo
	default:
		return severityDebug
	}
}

// textOf renders an entry like the server's log file does, plus its fields.
func textOf(entry *log.Entry) string {
	var text strings.Builder
	if entry.HasCaller() {
		fmt.Fprintf(&text, "[%s:%d] ", filepath.Base(entry.Caller.File), entry.Caller.Line)
	}
	text.WriteString(entry.Message)

	keys := make([]string, 0, len(entry.Data))
	for key := range entry.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(&text, " %s=%v", key, entry.Data[key])
	}
	return text.String()
}

func (s *Service) settings() proto.GetSyslogRsp {
	s.mu.Lock()
	config := s.config
	s.mu.Unlock()

	sent, dropped := s.Counters()
	response := proto.GetSyslogRsp{
		Enabled:  config.Enabled,
		Host:     config.Host,
		Port:     config.Port,
		Protocol: config.Protocol,
		Sent:     sent,
		Dropped:  dropped,
	}
	if f := s.current.Load(); f != nil {
		response.Connected, response.LastError = f.status()
	}
	return response
}

// GetSettings handles GET /api/vm/syslog.
func (s *Service) GetSettings(c *gin.Context) {
	var rsp proto.Response
	rsp.OkRspWithData(c, s.settings())
}

// SetSettings handles POST /api/vm/syslog: store the settings and apply them.
func (s *Service) SetSettings(c *gin.Context) {
	var req proto.SetSyslogReq
	var rsp proto.Response

	if err := proto.ParseFormRequest(c, &req); err != nil {
		rsp.ErrRsp(c, -1, "invalid arguments")
		return
	}

	config := Config{
		Enabled:  *req.Enabled,
		Host:     strings.TrimSpace(req.Host),
		Port:     req.Port,
		Protocol: req.Protocol,
	}
	if err := config.Validate(); err != nil {
		rsp.ErrRsp(c, -2, err.Error())
		return
	}

	if err := s.saveAndApply(config); err != nil {
		log.Errorf("failed to save syslog settings: %v", err)
		rsp.ErrRsp(c, -3, "failed to save the settings")
		return
	}

	rsp.OkRspWithData(c, s.settings())
}

func (s *Service) saveAndApply(config Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := SaveConfig(s.path, config); err != nil {
		return err
	}
	s.apply(config)
	return nil
}
