package ai

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"NanoKVM-Server/service/hid"
	"NanoKVM-Server/service/inputrouter"
)

// keyboardOutput records keyboard reports and calls first at the first one.
type keyboardOutput struct {
	remoteRouteOutput
	mu    sync.Mutex
	first func()
}

func (output *keyboardOutput) WriteKeyboardReport(report []byte) error {
	output.mu.Lock()
	defer output.mu.Unlock()
	if len(output.writes) == 0 {
		output.first()
	}
	return output.remoteRouteOutput.WriteKeyboardReport(report)
}

// A paste that starts and ends while an agent holds a key must not release that key
// early or press it again.
func TestPasteWaitsForTheKeyOfAnAgent(t *testing.T) {
	const hold = 200 * time.Millisecond // a paste of one key takes about 35 ms
	for name, press := range map[string]func(*Remote) error{
		"type_text": func(remote *Remote) error {
			_, err := remote.TypeText(t.Context(), "b", hold)
			return err
		},
		"press_keys": func(remote *Remote) error { return remote.PressKeys([]string{"KeyB"}, hold) },
	} {
		t.Run(name, func(t *testing.T) {
			pasted := make(chan struct{})
			output := &keyboardOutput{first: func() {
				go func() {
					defer close(pasted)
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest(http.MethodPost, "/api/hid/paste", strings.NewReader(url.Values{"content": {"a"}}.Encode()))
					c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					(&hid.Service{}).Paste(c)
				}()
			}}
			hid.SetInputRouterSink(inputrouter.New(output, inputrouter.NewTraceHub(16)))
			t.Cleanup(func() { hid.SetInputRouterSink(nil) })

			if err := press(NewRemote()); err != nil {
				t.Fatal(err)
			}
			<-pasted

			var presses []byte
			for i, report := range output.writes {
				if bytes.Equal(report, keyUpReport) {
					continue
				}
				if i > 0 && !bytes.Equal(output.writes[i-1], keyUpReport) {
					t.Fatalf("two keys at once: reports = %v", output.writes)
				}
				presses = append(presses, report[2])
			}
			if want := []byte{5, 4}; !bytes.Equal(presses, want) {
				t.Fatalf("pressed keys = %v, want %v: reports = %v", presses, want, output.writes)
			}
		})
	}
}
