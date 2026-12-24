package ai

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"NanoKVM-Server/service/hid"
)

func stopTyping() {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/hid/typing/stop", nil)
	(&hid.Service{}).StopTyping(c)
}

// stoppingOutput calls stop after the given number of keyboard reports.
type stoppingOutput struct {
	remoteRouteOutput
	after int
	stop  func()
}

func (output *stoppingOutput) PressKey(ctx context.Context, report []byte) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return output.WriteKeyboardReport(report)
}

func (output *stoppingOutput) WriteKeyboardReport(report []byte) error {
	_ = output.remoteRouteOutput.WriteKeyboardReport(report)
	if len(output.writes) == output.after {
		output.stop()
	}
	return nil
}

func TestTypeTextStop(t *testing.T) {
	shiftA := []byte{2, 0, 4, 0, 0, 0, 0, 0}
	b := []byte{0, 0, 5, 0, 0, 0, 0, 0}
	tests := []struct {
		name    string
		after   int
		byAgent bool
		want    [][]byte
		wantErr error
	}{
		{"while a key is down", 1, false, [][]byte{shiftA, keyUpReport}, hid.ErrTypingStopped},
		{"between keys", 2, false, [][]byte{shiftA, keyUpReport}, hid.ErrTypingStopped},
		{"during the last key", 3, false, [][]byte{shiftA, keyUpReport, b, keyUpReport}, nil},
		{"canceled by the agent", 1, true, [][]byte{shiftA, keyUpReport}, context.Canceled},
	}
	for _, tt := range tests {
		// A delay that is not cut short would run into the test timeout.
		for _, delay := range []time.Duration{0, time.Hour} {
			if delay > 0 && tt.after != 1 {
				continue
			}
			t.Run(tt.name+" "+delay.String(), func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				output := &stoppingOutput{after: tt.after, stop: stopTyping}
				if tt.byAgent {
					output.stop = cancel
				}
				_, err := newRemoteWithHID(output).TypeText(ctx, "Ab", delay)
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("TypeText error = %v, want %v", err, tt.wantErr)
				}
				if !equalReports(output.writes, tt.want) {
					t.Fatalf("reports = %v, want %v", output.writes, tt.want)
				}
			})
		}
	}
}

func TestStopReachesQueuedTypeText(t *testing.T) {
	output := &remoteRouteOutput{}
	released := false
	remote := &Remote{hid: output, release: func() { released = true }}
	result := make(chan error, 1)

	remote.hidMu.Lock()
	go func() {
		_, err := remote.TypeText(t.Context(), "a", 0)
		result <- err
	}()
	// It cannot type while the lock is held, and must return without the lock.
	deadline := time.After(5 * time.Second)
	for stopped := false; !stopped; {
		stopTyping()
		select {
		case err := <-result:
			if !errors.Is(err, hid.ErrTypingStopped) {
				t.Fatalf("TypeText error = %v, want %v", err, hid.ErrTypingStopped)
			}
			stopped = true
		case <-time.After(time.Millisecond):
		case <-deadline:
			t.Fatal("Stop did not end the queued text")
		}
	}
	remote.hidMu.Unlock()
	// Any report would release keys that another session is holding.
	if len(output.writes) != 0 || released {
		t.Fatalf("queued text touched the keyboard: reports %v, released %v", output.writes, released)
	}
	if _, err := remote.TypeText(t.Context(), "a", 0); err != nil {
		t.Fatalf("typing after a stop: %v", err)
	}
}

func equalReports(got, want [][]byte) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !bytes.Equal(got[i], want[i]) {
			return false
		}
	}
	return true
}
