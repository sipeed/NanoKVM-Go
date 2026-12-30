package syslog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

type settingsResponse struct {
	Code int `json:"code"`
	Data struct {
		Enabled   bool   `json:"enabled"`
		Host      string `json:"host"`
		Port      int    `json:"port"`
		Protocol  string `json:"protocol"`
		Connected bool   `json:"connected"`
		Sent      uint64 `json:"sent"`
		Dropped   uint64 `json:"dropped"`
		LastError string `json:"lastError"`
	} `json:"data"`
}

func testService(t *testing.T) *Service {
	t.Helper()

	service := NewService(filepath.Join(t.TempDir(), "syslog.json"))
	// No journald on the test host: the journal stays silent.
	service.openJournal = func(ctx context.Context, _ int) (io.ReadCloser, error) {
		reader, writer := io.Pipe()
		go func() {
			<-ctx.Done()
			_ = writer.Close()
		}()
		return reader, nil
	}
	t.Cleanup(service.Stop)
	return service
}

func request(t *testing.T, service *Service, method, body string) settingsResponse {
	t.Helper()

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/syslog", service.GetSettings)
	router.POST("/syslog", service.SetSettings)

	req := httptest.NewRequest(method, "/syslog", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d", recorder.Code)
	}
	var response settingsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestGetSettingsDefault(t *testing.T) {
	service := testService(t)
	service.Start()

	response := request(t, service, http.MethodGet, "")

	if response.Code != 0 || response.Data.Enabled || response.Data.Port != 514 || response.Data.Protocol != "udp" {
		t.Fatalf("%+v", response)
	}
}

func TestSetSettingsRejectsInvalid(t *testing.T) {
	service := testService(t)
	service.Start()

	for _, body := range []string{
		`{`,
		`{"host":"h","port":514,"protocol":"udp"}`,
		`{"enabled":true,"host":"","port":514,"protocol":"udp"}`,
		`{"enabled":true,"host":"h","port":0,"protocol":"udp"}`,
		`{"enabled":true,"host":"h","port":514,"protocol":"icmp"}`,
	} {
		if response := request(t, service, http.MethodPost, body); response.Code == 0 {
			t.Errorf("accepted %s", body)
		}
	}
	if config, err := LoadConfig(service.path); err != nil || config != DefaultConfig() {
		t.Fatalf("invalid settings were stored: %+v %v", config, err)
	}
}

func TestSetSettingsAppliesAtOnce(t *testing.T) {
	receiver := listenUDP(t, "127.0.0.1:0")
	target := configFor(t, receiver.LocalAddr(), ProtocolUDP)
	service := testService(t)
	service.Start()

	logger := logrus.New()
	logger.SetOutput(io.Discard)
	logger.AddHook(service)

	body, _ := json.Marshal(target)
	if response := request(t, service, http.MethodPost, string(body)); response.Code != 0 {
		t.Fatalf("%+v", response)
	}
	if stored, err := LoadConfig(service.path); err != nil || stored != target {
		t.Fatalf("stored = %+v %v", stored, err)
	}

	logger.WithField("user", "admin").Warn("login failed")
	got := readDatagram(t, receiver)

	if !strings.HasPrefix(got, "<28>1 ") || !strings.Contains(got, " NanoKVM-Server ") ||
		!strings.HasSuffix(got, " login failed user=admin") {
		t.Fatalf("got %q", got)
	}

	target.Enabled = false
	body, _ = json.Marshal(target)
	response := request(t, service, http.MethodPost, string(body))
	if response.Code != 0 || response.Data.Enabled || response.Data.Connected {
		t.Fatalf("%+v", response)
	}
	if response.Data.Sent == 0 {
		t.Fatal("counters must survive a change of settings")
	}
}

func TestHookWithoutForwardingDoesNothing(t *testing.T) {
	service := testService(t)
	service.Start()

	entry := logrus.NewEntry(logrus.New())
	if err := service.Fire(entry); err != nil {
		t.Fatal(err)
	}
	if _, dropped := service.Counters(); dropped != 0 {
		t.Fatalf("dropped = %d", dropped)
	}
}

func TestStartResumesStoredSettings(t *testing.T) {
	receiver := listenUDP(t, "127.0.0.1:0")
	service := testService(t)
	if err := SaveConfig(service.path, configFor(t, receiver.LocalAddr(), ProtocolUDP)); err != nil {
		t.Fatal(err)
	}

	service.Start()
	entry := logrus.NewEntry(logrus.New())
	entry.Level = logrus.ErrorLevel
	entry.Message = "after restart"
	if err := service.Fire(entry); err != nil {
		t.Fatal(err)
	}

	if got := readDatagram(t, receiver); !strings.HasSuffix(got, " after restart") {
		t.Fatalf("got %q", got)
	}
}

func TestBacklogOnlyUntilSomethingWasDelivered(t *testing.T) {
	receiver := listenUDP(t, "127.0.0.1:0")
	target := configFor(t, receiver.LocalAddr(), ProtocolUDP)
	service := testService(t)
	backlogs := make(chan int, 10)
	silent := service.openJournal
	service.openJournal = func(ctx context.Context, backlog int) (io.ReadCloser, error) {
		backlogs <- backlog
		return silent(ctx, backlog)
	}

	// Nothing delivered yet (for example a typo in the server name): a change
	// of settings asks for the backlog again.
	for i := 0; i < 2; i++ {
		if err := service.saveAndApply(target); err != nil {
			t.Fatal(err)
		}
		if got := <-backlogs; got != journalBacklog {
			t.Fatalf("start %d: backlog = %d", i, got)
		}
	}

	entry := logrus.NewEntry(logrus.New())
	entry.Message = "delivered"
	if err := service.Fire(entry); err != nil {
		t.Fatal(err)
	}
	readDatagram(t, receiver)
	eventually(t, "the sent counter", func() bool { sent, _ := service.Counters(); return sent > 0 })

	if err := service.saveAndApply(target); err != nil {
		t.Fatal(err)
	}
	if got := <-backlogs; got != 0 {
		t.Fatalf("after a delivery: backlog = %d", got)
	}
}
