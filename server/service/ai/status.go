package ai

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"NanoKVM-Server/service/hid"
)

// readReceiverValue reads one value of the HDMI receiver driver, "" if it is not
// available. kvm_vin/source/lt7911_monitor.cpp reads the same status values.
var readReceiverValue = func(name string) string {
	data, err := os.ReadFile(filepath.Join("/proc/lt7911_info", name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

type StatusResult struct {
	Video   VideoInputStatus `json:"video"`
	Pointer PointerStatus    `json:"pointer"`
}

type VideoInputStatus struct {
	Signal string `json:"signal" jsonschema:"ok, none (cable unplugged, or host off or asleep), changing (new resolution or size not settled; try again), error (the receiver cannot read the resolution), or unknown (no known status available)"`
	Width  int    `json:"width,omitempty" jsonschema:"incoming signal width in pixels, before any Portal crop"`
	Height int    `json:"height,omitempty" jsonschema:"incoming signal height in pixels, before any Portal crop"`
}

type PointerStatus struct {
	Mode  string `json:"mode" jsonschema:"absolute, digitizer-stylus, touch-screen, or unknown; absolute mouse tools need absolute"`
	State string `json:"state" jsonschema:"ready, switching (keyboard and mouse are blocked; try again in a few seconds), failed (keyboard and mouse are blocked after a failed switch; the user must reset HID or switch the mode again), or unknown"`
}

func currentStatus() StatusResult {
	return StatusResult{
		Video:   readVideoInputStatus(),
		Pointer: newPointerStatus(hid.GetPointerModeStatus()),
	}
}

func readVideoInputStatus() VideoInputStatus {
	switch readReceiverValue("status") {
	case "stable":
		width, widthErr := strconv.Atoi(readReceiverValue("width"))
		height, heightErr := strconv.Atoi(readReceiverValue("height"))
		// The values are separate files, so the signal can change between the reads.
		if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 || readReceiverValue("status") != "stable" {
			return VideoInputStatus{Signal: "changing"}
		}
		return VideoInputStatus{Signal: "ok", Width: width, Height: height}
	case "disappear":
		return VideoInputStatus{Signal: "none"}
	case "new res":
		return VideoInputStatus{Signal: "changing"}
	case "unknown res", "error res":
		return VideoInputStatus{Signal: "error"}
	default:
		return VideoInputStatus{Signal: "unknown"}
	}
}

func newPointerStatus(status hid.PointerModeStatus) PointerStatus {
	result := PointerStatus{Mode: string(status.Mode), State: "ready"}
	switch status.Mode {
	case hid.PointerModeAbsolute, hid.PointerModeDigitizerStylus, hid.PointerModeTouchScreen:
	default:
		result = PointerStatus{Mode: string(hid.PointerModeUnknown), State: "unknown"}
	}
	switch {
	case status.Switching:
		result.State = "switching"
	case status.Degraded:
		result.State = "failed"
	}
	return result
}
