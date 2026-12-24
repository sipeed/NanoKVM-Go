package ai

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"NanoKVM-Server/proto"
)

func TestClickMousePosition(t *testing.T) {
	previousPortal, previousProfile := loadPortalConfig, loadInputProfileConfig
	t.Cleanup(func() { loadPortalConfig, loadInputProfileConfig = previousPortal, previousProfile })
	loadPortalConfig = func() (*proto.PortalConfig, bool, error) { return nil, false, nil }
	loadInputProfileConfig = func() (*proto.InputProfileConfig, bool, error) { return nil, false, nil }

	// Absolute reports: report ID, buttons, x and y (little-endian, 0x7fff is 1.0), wheel.
	at := func(button, x, y byte) [][]byte {
		return [][]byte{{1, button, 0, x, 0, y, 0}, {1, 0, 0, x, 0, y, 0}}
	}
	// Relative reports: buttons, x, y, wheel.
	inPlace := [][]byte{{1, 0, 0, 0}, {0, 0, 0, 0}}
	tests := []struct {
		name    string
		args    map[string]any
		want    [][]byte
		wantErr string // the call fails with this and sends nothing
	}{
		{"position", map[string]any{"button": "left", "x": 0.25, "y": 0.5}, at(1, 0x20, 0x40), ""},
		{"top left corner", map[string]any{"button": "left", "x": 0, "y": 0}, at(1, 0, 0), ""},
		{"left edge", map[string]any{"button": "left", "x": 0, "y": 0.5}, at(1, 0, 0x40), ""},
		{"bottom right corner", map[string]any{"button": "left", "mode": "absolute", "x": 1, "y": 1}, [][]byte{{1, 1, 0xff, 0x7f, 0xff, 0x7f, 0}, {1, 0, 0xff, 0x7f, 0xff, 0x7f, 0}}, ""},
		{"right button", map[string]any{"button": "right", "x": 0.25, "y": 0.5}, at(2, 0x20, 0x40), ""},
		{"relative mode wins", map[string]any{"button": "left", "mode": "relative", "x": 0.25, "y": 0.5}, inPlace, ""},
		{"no position", map[string]any{"button": "left"}, inPlace, ""},
		{"null position", map[string]any{"button": "left", "x": nil, "y": nil}, inPlace, ""},
		{"only x", map[string]any{"button": "left", "x": 0.25}, nil, "both x and y"},
		{"only y", map[string]any{"button": "left", "y": 0.5}, nil, "both x and y"},
		{"absolute mode without a position", map[string]any{"button": "left", "mode": "absolute"}, nil, "both x and y"},
		{"pixels", map[string]any{"button": "left", "x": 640, "y": 360}, nil, "normalized"},
		{"middle button at a position", map[string]any{"button": "middle", "x": 0.25, "y": 0.5}, nil, "left and right"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := &remoteRouteOutput{}
			server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
			mcp.AddTool(server, &mcp.Tool{Name: "click_mouse"}, clickMouseHandler(newRemoteWithHID(output), newToolRateLimiter(0)))
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			serverTransport, clientTransport := mcp.NewInMemoryTransports()
			if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
				t.Fatal(err)
			}
			client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()

			result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "click_mouse", Arguments: tt.args})
			if err != nil {
				t.Fatal(err)
			}
			text := result.Content[0].(*mcp.TextContent).Text
			if result.IsError != (tt.wantErr != "") || !strings.Contains(text, tt.wantErr) {
				t.Fatalf("IsError = %v, content %q, want error %q", result.IsError, text, tt.wantErr)
			}
			if len(output.writes) != len(tt.want) {
				t.Fatalf("reports = %v, want %v", output.writes, tt.want)
			}
			for i, want := range tt.want {
				if !bytes.Equal(output.writes[i], want) {
					t.Fatalf("report %d = %v, want %v", i, output.writes[i], want)
				}
			}
		})
	}
}
