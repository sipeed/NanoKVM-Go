package ai

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"NanoKVM-Server/service/hid"
)

// stubReceiver replaces the receiver driver. The first status read returns
// status, later ones return laterStatus.
func stubReceiver(t *testing.T, status, laterStatus, width, height string) {
	t.Helper()
	previous := readReceiverValue
	t.Cleanup(func() { readReceiverValue = previous })
	readReceiverValue = func(name string) string {
		if name == "status" {
			defer func() { status = laterStatus }()
			return status
		}
		return map[string]string{"width": width, "height": height}[name]
	}
}

func TestReadVideoInputStatus(t *testing.T) {
	tests := []struct {
		name, status, laterStatus, width string
		want                             VideoInputStatus
	}{
		{"live signal", "stable", "stable", "1920", VideoInputStatus{Signal: "ok", Width: 1920, Height: 1080}},
		{"signal lost between the reads", "stable", "disappear", "1920", VideoInputStatus{Signal: "changing"}},
		{"no size yet", "stable", "stable", "0", VideoInputStatus{Signal: "changing"}},
		{"unreadable size", "stable", "stable", "", VideoInputStatus{Signal: "changing"}},
		{"size out of range", "stable", "stable", "99999999999999999999", VideoInputStatus{Signal: "changing"}},
		{"no signal hides the old size", "disappear", "disappear", "1920", VideoInputStatus{Signal: "none"}},
		{"new resolution", "new res", "new res", "1920", VideoInputStatus{Signal: "changing"}},
		{"unknown resolution", "unknown res", "unknown res", "1920", VideoInputStatus{Signal: "error"}},
		{"receiver error", "error res", "error res", "1920", VideoInputStatus{Signal: "error"}},
		{"unrecognized status", "something new", "something new", "1920", VideoInputStatus{Signal: "unknown"}},
		{"no receiver", "", "", "", VideoInputStatus{Signal: "unknown"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubReceiver(t, tt.status, tt.laterStatus, tt.width, "1080")
			if got := readVideoInputStatus(); got != tt.want {
				t.Fatalf("status = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNewPointerStatus(t *testing.T) {
	tests := []struct {
		status hid.PointerModeStatus
		want   PointerStatus
	}{
		{hid.PointerModeStatus{Mode: hid.PointerModeAbsolute}, PointerStatus{"absolute", "ready"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeDigitizerStylus}, PointerStatus{"digitizer-stylus", "ready"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeAbsolute, Switching: true, Degraded: true}, PointerStatus{"absolute", "switching"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeTouchScreen}, PointerStatus{"touch-screen", "ready"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeAbsolute, Switching: true}, PointerStatus{"absolute", "switching"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeAbsolute, Degraded: true}, PointerStatus{"absolute", "failed"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeUnknown}, PointerStatus{"unknown", "unknown"}},
		{hid.PointerModeStatus{Mode: hid.PointerModeUnknown, Degraded: true}, PointerStatus{"unknown", "failed"}},
		{hid.PointerModeStatus{}, PointerStatus{"unknown", "unknown"}},
	}
	for _, tt := range tests {
		if got := newPointerStatus(tt.status); got != tt.want {
			t.Errorf("newPointerStatus(%+v) = %+v, want %+v", tt.status, got, tt.want)
		}
	}
}

func TestGetStatusOverMCP(t *testing.T) {
	stubReceiver(t, "stable", "stable", "1920", "1080")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	registerTools(server, nil, newToolRateLimiter(time.Hour))
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	tools, err := client.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "get_status" })
	if index < 0 {
		t.Fatal("get_status is not listed")
	}
	hints := tools.Tools[index].Annotations
	if hints == nil || !hints.ReadOnlyHint || hints.OpenWorldHint == nil || *hints.OpenWorldHint {
		t.Errorf("get_status hints = %+v, want read-only and local", hints)
	}

	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "get_status"})
	if err != nil || result.IsError {
		t.Fatalf("get_status: %v, %+v", err, result)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var got StatusResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := StatusResult{
		Video:   VideoInputStatus{Signal: "ok", Width: 1920, Height: 1080},
		Pointer: newPointerStatus(hid.GetPointerModeStatus()),
	}
	if got != want {
		t.Fatalf("get_status = %s, want %+v", data, want)
	}

	if result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "get_status"}); err != nil || !result.IsError {
		t.Fatalf("second call was not rate limited: %v, %+v", err, result)
	}
}
