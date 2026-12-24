package inputrouter

import (
	"bufio"
	"bytes"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"NanoKVM-Server/service/hid"
)

func TestTraceEventIncludesStructuredSemanticState(t *testing.T) {
	keyboard := Event{Kind: KindKeyboardState, Keyboard: &KeyboardState{Report: [8]byte{2, 0, 4, 5}}}
	keyboardRecord := traceEvent(keyboard, 1)
	if keyboardRecord.Semantic == nil || keyboardRecord.Semantic.Modifiers != 2 || !bytes.Equal(keyboardRecord.Semantic.Keys, []byte{4, 5}) {
		t.Fatalf("keyboard semantic trace = %+v", keyboardRecord.Semantic)
	}
}

func TestTraceHubStreamsWithoutRetainingRecords(t *testing.T) {
	hub := NewTraceHub(0)
	records, unsubscribe := hub.Subscribe(2)
	hub.Publish(TraceRecord{Stage: "dispatched"})

	select {
	case record := <-records:
		if record.Sequence != 1 || record.Stage != "dispatched" {
			t.Fatalf("streamed record = %+v", record)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for streamed trace")
	}
	if snapshot := hub.Snapshot(10); len(snapshot) != 0 {
		t.Fatalf("zero-capacity snapshot = %+v", snapshot)
	}
	if hub.StreamSubscribers() != 1 {
		t.Fatalf("stream subscribers = %d, want 1", hub.StreamSubscribers())
	}
	unsubscribe()
	if hub.StreamSubscribers() != 0 {
		t.Fatalf("stream subscribers after unsubscribe = %d, want 0", hub.StreamSubscribers())
	}
	hub.Publish(TraceRecord{Stage: "discarded"})
}

func TestTraceHubAcceptsReplacementDebugClient(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "input-debug.sock")
	hub := NewManagedTraceHub(8, socketPath)
	t.Cleanup(hub.Close)

	first := connectDebugClient(t, socketPath)
	waitForDebugConnections(t, hub, 1)
	hub.Publish(TraceRecord{Stage: "first"})
	readDebugRecord(t, first, "first")
	_ = first.Close()

	second := connectDebugClient(t, socketPath)
	waitForDebugConnections(t, hub, 2)
	hub.Publish(TraceRecord{Stage: "second"})
	readDebugRecord(t, second, "second")
	_ = second.Close()
	hub.Close()

	if hub.DeliveredDebugRecords() != 2 || hub.DroppedDebugRecords() != 0 {
		t.Fatalf(
			"debug counters delivered=%d dropped=%d unavailable=%d",
			hub.DeliveredDebugRecords(),
			hub.DroppedDebugRecords(),
			hub.UnavailableDebugRecords(),
		)
	}
}

func waitForDebugConnections(t *testing.T, hub *TraceHub, want uint64) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for hub.DebugConnections() < want {
		if time.Now().After(deadline) {
			t.Fatalf("debug connections = %d, want %d", hub.DebugConnections(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func connectDebugClient(t *testing.T, path string) *net.UnixConn {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		connection, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
		if err == nil {
			return connection
		}
		if time.Now().After(deadline) {
			t.Fatalf("connect debug socket: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func readDebugRecord(t *testing.T, connection *net.UnixConn, want string) {
	t.Helper()
	if err := connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set debug socket deadline: %v", err)
	}
	data, err := bufio.NewReader(connection).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read debug record: %v", err)
	}
	needle := []byte(`"stage":"` + want + `"`)
	if !bytes.Contains(data, needle) {
		t.Fatalf("debug record = %q, want stage %q", data, want)
	}
}

func TestTracesDoNotRevealPastedKeys(t *testing.T) {
	const typing = uint64(1)
	const paste = hid.InternalInputSessionPaste
	pasted := []byte{0x02, 0, 0x1d, 0, 0, 0, 0, 0}
	typed := []byte{0, 0, 0x05, 0, 0, 0, 0, 0}
	invalid := []byte{0x02, 1, 0x1d, 0, 0, 0, 0, 0}

	output := &fakeOutput{}
	traces := NewTraceHub(0)
	stream, cancel := traces.Subscribe(16)
	router := New(output, traces)

	for _, err := range []error{
		router.RouteVirtualKeyboardSession(paste, pasted),
		router.RouteVirtualKeyboardSession(typing, typed),
		// Releasing the other keyboard restores the key that paste still holds.
		router.ReleaseInputSession(typing, "typing done"),
		router.ReleaseInputSession(paste, "paste complete"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := router.RouteVirtualKeyboardSession(paste, invalid); err == nil {
		t.Fatal("invalid keyboard report was accepted")
	}
	if !bytes.Equal(output.writes[0], pasted) || !bytes.Equal(output.writes[2], pasted) {
		t.Fatalf("pasted keys were not sent unchanged: %x", output.writes)
	}

	cancel()
	const masked = "****************"
	for _, want := range []struct {
		session       uint64
		stage, report string
	}{
		{paste, "internal-adapted", ""},
		{paste, "dispatched", masked},
		{typing, "internal-adapted", ""},
		{typing, "dispatched", "0000050000000000"},
		{typing, "restore", masked},
		{paste, "release", masked},
		{paste, "internal-adapted", ""},
		{paste, "decode", ""},
	} {
		got := <-stream
		if got.SessionID != want.session || got.Stage != want.stage || got.Report != want.report {
			t.Errorf("trace = %+v, want %+v", got, want)
		}
		if want.session != paste && want.report != masked {
			continue
		}
		if strings.Trim(got.Capture, "*") != "" || got.Semantic != nil || got.Meaning != "paste content redacted" {
			t.Errorf("%s trace reveals the pasted key: %+v", got.Stage, got)
		}
	}
}
