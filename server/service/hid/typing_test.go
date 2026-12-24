package hid

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"NanoKVM-Server/proto"
)

func requestStop(t *testing.T, query string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/hid/typing/stop"+query, nil)
	(&Service{}).StopTyping(c)
	if code := responseCode(t, recorder); code != 0 {
		t.Errorf("StopTyping code = %d, want 0", code)
	}
}

func pasteCode(t *testing.T, service *Service, content, id string) int {
	t.Helper()
	body, err := json.Marshal(map[string]string{"content": content, "id": id})
	if err != nil {
		t.Error(err)
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/hid/paste", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	service.Paste(c)
	return responseCode(t, recorder)
}

func responseCode(t *testing.T, recorder *httptest.ResponseRecorder) int {
	t.Helper()
	var rsp proto.Response
	if err := json.Unmarshal(recorder.Body.Bytes(), &rsp); err != nil {
		t.Errorf("decode response: %v", err)
	}
	return rsp.Code
}

// pasteSink records what a paste sends through the input router.
type pasteSink struct {
	inputRouterSinkRecorder
	keyboard [][]byte
	releases []uint64
}

func (sink *pasteSink) RouteVirtualKeyboardSession(_ uint64, report []byte) error {
	sink.keyboard = append(sink.keyboard, bytes.Clone(report))
	return nil
}

func (sink *pasteSink) RouteVirtualKeyPress(ctx context.Context, session uint64, report []byte) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return sink.RouteVirtualKeyboardSession(session, report)
}

func (sink *pasteSink) ReleaseInputSession(session uint64, _ string) error {
	sink.releases = append(sink.releases, session)
	return nil
}

// waitForTyping waits until StopTyping can reach a paste.
func waitForTyping(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for queued := false; !queued; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the paste was not registered before its turn")
		}
		typing.Lock()
		queued = len(typing.jobs) == 1
		typing.Unlock()
	}
}

// waitForKeyboardLock waits until a paste is blocked on the keyboard mutex, which is
// after every check for a stop but the last.
func waitForKeyboardLock(t *testing.T) {
	t.Helper()
	stacks := make([]byte, 1<<20)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		for stack := range strings.SplitSeq(string(stacks[:runtime.Stack(stacks, true)]), "\n\n") {
			if strings.Contains(stack, "sync.(*Mutex).Lock") && strings.Contains(stack, "(*Hid).withKeyboardLock") && strings.Contains(stack, "(*Service).Paste") {
				return
			}
		}
	}
	t.Error("the paste did not wait for the keyboard")
}

func TestStopTypingEndsPasteAfterTheCurrentKey(t *testing.T) {
	keyUp := make([]byte, 8)
	shiftA := []byte{2, 0, 4, 0, 0, 0, 0, 0}
	for _, routed := range []bool{false, true} {
		for content, wantCode := range map[string]int{
			"Ab":  pasteStoppedCode,
			"A":   0, // all of it was typed
			"A\r": 0, // \r is skipped, so all of it was typed
		} {
			t.Run(fmt.Sprintf("%q routed=%v", content, routed), func(t *testing.T) {
				direct := &pasteEventRecorder{}
				sink := &pasteSink{}
				if routed {
					SetInputRouterSink(sink)
					t.Cleanup(func() { SetInputRouterSink(nil) })
				}
				stop := sync.OnceFunc(func() { requestStop(t, "") })
				service := &Service{
					hid:        &Hid{g0: hidEndpoint{file: &pasteEventFile{recorder: direct}}},
					pasteSleep: func(time.Duration) { stop() },
				}

				if code := pasteCode(t, service, content, ""); code != wantCode {
					t.Fatalf("paste code = %d, want %d", code, wantCode)
				}
				reports := sink.keyboard
				for _, event := range direct.snapshot() {
					reports = append(reports, event.report)
				}
				if !slices.EqualFunc(reports, [][]byte{shiftA, keyUp}, bytes.Equal) {
					t.Fatalf("reports = %v, want A down and up", reports)
				}
				if routed && !slices.Equal(sink.releases, []uint64{InternalInputSessionPaste}) {
					t.Fatalf("released sessions = %v, want the paste session", sink.releases)
				}
			})
		}
	}
}

func TestStopTypingEndsQueuedPaste(t *testing.T) {
	sink := &pasteSink{}
	SetInputRouterSink(sink)
	t.Cleanup(func() { SetInputRouterSink(nil) })
	service := &Service{hid: &Hid{}, pasteSleep: func(time.Duration) {}}

	service.pasteMutex.Lock()
	code := make(chan int, 1)
	go func() { code <- pasteCode(t, service, "a", "") }()
	waitForTyping(t)
	requestStop(t, "")

	// It returns while the other paste still has the lock.
	select {
	case got := <-code:
		if got != pasteStoppedCode {
			t.Fatalf("queued paste code = %d, want %d", got, pasteStoppedCode)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stopped paste did not return")
	}
	service.pasteMutex.Unlock()
	if len(sink.keyboard) != 0 || len(sink.releases) != 0 {
		t.Fatalf("queued paste touched the keyboard: reports %v, releases %v", sink.keyboard, sink.releases)
	}
	if got := pasteCode(t, service, "a", ""); got != 0 {
		t.Fatalf("paste after a stop code = %d, want 0", got)
	}
}

func TestStopTypingWithAnIDLeavesOtherTextAlone(t *testing.T) {
	agent, doneAgent := TypingContext(context.Background(), "")
	defer doneAgent()
	other, doneOther := TypingContext(context.Background(), "other")
	defer doneOther()

	service := &Service{
		hid:        &Hid{g0: hidEndpoint{file: &pasteEventFile{recorder: &pasteEventRecorder{}}}},
		pasteSleep: func(time.Duration) { requestStop(t, "?id=mine") },
	}
	if code := pasteCode(t, service, "ab", "mine"); code != pasteStoppedCode {
		t.Fatalf("paste code = %d, want %d", code, pasteStoppedCode)
	}
	if agent.Err() != nil || other.Err() != nil {
		t.Fatal("stopping one paste stopped other text")
	}

	requestStop(t, "")
	if agent.Err() == nil || other.Err() == nil {
		t.Fatal("a stop without an id did not stop all text")
	}
}

func TestStopTypingBeforeItsPasteArrives(t *testing.T) {
	recorder := &pasteEventRecorder{}
	service := &Service{
		hid:        &Hid{g0: hidEndpoint{file: &pasteEventFile{recorder: recorder}}},
		pasteSleep: func(time.Duration) {},
	}
	requestStop(t, "?id=early")
	if code := pasteCode(t, service, "a", "other"); code != 0 {
		t.Fatalf("other paste code = %d, want 0", code)
	}
	typed := len(recorder.snapshot())
	if code := pasteCode(t, service, "a", "early"); code != pasteStoppedCode {
		t.Fatalf("paste code = %d, want %d", code, pasteStoppedCode)
	}
	if len(recorder.snapshot()) != typed {
		t.Fatal("the stopped paste typed a key")
	}

	expired := time.Now().Add(-2 * earlyStopLifetime)
	typing.Lock()
	typing.earlyStops["expired"] = expired
	typing.earlyStops["unused"] = expired
	typing.Unlock()
	if code := pasteCode(t, service, "a", "expired"); code != 0 {
		t.Fatalf("paste code after an expired stop = %d, want 0", code)
	}
	requestStop(t, "?id=new")
	typing.Lock()
	defer typing.Unlock()
	defer clear(typing.earlyStops)
	if len(typing.earlyStops) != 1 {
		t.Fatalf("early stops = %v, want only the new one", typing.earlyStops)
	}
}

func TestStopTypingReachesAKeyThatWaitsForTheKeyboard(t *testing.T) {
	recorder := &pasteEventRecorder{}
	service := &Service{
		hid:        &Hid{g0: hidEndpoint{file: &pasteEventFile{recorder: recorder}}},
		pasteSleep: func(time.Duration) {},
	}
	code := make(chan int, 1)
	service.hid.withKeyboardLock(func() {
		go func() { code <- pasteCode(t, service, "a", "") }()
		waitForKeyboardLock(t)
		requestStop(t, "")
	})
	if got := <-code; got != pasteStoppedCode || len(recorder.snapshot()) != 0 {
		t.Fatalf("paste code = %d, events = %v, want %d and no keys", got, recorder.snapshot(), pasteStoppedCode)
	}
}

func TestPasteRejectsAnIDThatCannotBeStopped(t *testing.T) {
	for _, id := range []string{strings.Repeat("a", 65), "é"} {
		if code := pasteCode(t, &Service{}, "a", id); code != -1 {
			t.Errorf("id %q: paste code = %d, want -1", id, code)
		}
	}
}

func TestStopTypingReportsAStopItCannotRemember(t *testing.T) {
	typing.Lock()
	for n := range maxEarlyStops {
		typing.earlyStops[fmt.Sprint(n)] = time.Now()
	}
	typing.Unlock()
	t.Cleanup(func() {
		typing.Lock()
		defer typing.Unlock()
		clear(typing.earlyStops)
	})
	if stopTyping("new", false) {
		t.Fatal("a stop that was not remembered was accepted")
	}
	if !stopTyping("1", false) {
		t.Fatal("a stop that is already remembered was not accepted again")
	}
	typing.Lock()
	typing.earlyStops["0"] = time.Now().Add(-2 * earlyStopLifetime)
	typing.Unlock()
	if !stopTyping("new", false) {
		t.Fatal("no room after an early stop expired")
	}
}

func TestStopTypingRejectsABadID(t *testing.T) {
	ctx, done := TypingContext(context.Background(), "a")
	defer done()
	for _, query := range []string{"id=", "id", "id=%zz", "id=a&id=b", "id=a;b", "Id=a", "&", "id=%C3%A9", "id=a&x=1", "id=" + strings.Repeat("a", 65)} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/hid/typing/stop?"+query, nil)
		(&Service{}).StopTyping(c)
		if code := responseCode(t, recorder); code != -1 || ctx.Err() != nil {
			t.Fatalf("%s: code = %d, stopped = %v, want -1 and nothing stopped", query, code, ctx.Err() != nil)
		}
	}
}

func TestStopTypingRejectsAnIDInTheBody(t *testing.T) {
	ctx, done := TypingContext(context.Background(), "a")
	defer done()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/hid/typing/stop", strings.NewReader(`{"id":"b"}`))
	(&Service{}).StopTyping(c)
	if code := responseCode(t, recorder); code != -1 || ctx.Err() != nil {
		t.Fatalf("code = %d, stopped = %v, want -1 and nothing stopped", code, ctx.Err() != nil)
	}
}
