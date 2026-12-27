package syslog

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func testMessage(text string) Message {
	return Message{
		Facility: 3,
		Severity: 6,
		Time:     time.Date(2026, 12, 26, 23, 1, 2, 123456789, time.FixedZone("CET", 3600)),
		Hostname: "kvm-1",
		AppName:  "NanoKVM-Server",
		ProcID:   "42",
		Text:     text,
	}
}

func TestFormat(t *testing.T) {
	got := string(testMessage("hello world").format(ProtocolTCP))
	want := "<30>1 2026-12-26T22:01:02.123456Z kvm-1 NanoKVM-Server 42 - - hello world"

	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestFormatUsesDashForMissingFields(t *testing.T) {
	got := string(Message{Severity: 3, Time: time.Unix(0, 0), Text: "x"}.format(ProtocolTCP))
	want := "<3>1 1970-01-01T00:00:00.000000Z - - - - - x"

	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatSanitizesHeaderFields(t *testing.T) {
	message := testMessage("x")
	message.Hostname = "host name\nü"
	message.AppName = strings.Repeat("a", 100)
	message.ProcID = strings.Repeat("1", 200)
	message.Facility = 99
	message.Severity = -1

	fields := strings.Split(string(message.format(ProtocolTCP)), " ")
	if fields[0] != "<30>1" {
		t.Errorf("out of range facility and severity must fall back: %q", fields[0])
	}
	if fields[2] != "host_name__" {
		t.Errorf("hostname = %q", fields[2])
	}
	if len(fields[3]) != 48 {
		t.Errorf("app-name length = %d", len(fields[3]))
	}
	if len(fields[4]) != 128 {
		t.Errorf("procid length = %d", len(fields[4]))
	}
}

func TestFormatLineBreaks(t *testing.T) {
	message := testMessage("one\r\ntwo\nthree\rfour\n")

	if got := string(message.format(ProtocolUDP)); !strings.HasSuffix(got, " one two three four") {
		t.Errorf("udp: %q", got)
	}
	for _, protocol := range []string{ProtocolTCP, ProtocolTLS} {
		if got := string(message.format(protocol)); !strings.HasSuffix(got, " one\r\ntwo\nthree\rfour") {
			t.Errorf("%s: %q", protocol, got)
		}
	}
}

func TestFormatCleansText(t *testing.T) {
	got := string(testMessage("a\x00b\xffc").format(ProtocolTCP))

	if !strings.HasSuffix(got, " ab\uFFFDc") {
		t.Fatalf("got %q", got)
	}
}

func TestFormatTruncatesOnRuneBoundary(t *testing.T) {
	for protocol, limit := range map[string]int{ProtocolUDP: 2048, ProtocolTCP: 8192, ProtocolTLS: 8192} {
		got := testMessage(strings.Repeat("€", 5000)).format(protocol)

		if len(got) > limit || len(got) < limit-utf8.UTFMax {
			t.Errorf("%s: length %d, limit %d", protocol, len(got), limit)
		}
		if !utf8.Valid(got) {
			t.Errorf("%s: cut inside a rune", protocol)
		}
	}
}

func TestFrame(t *testing.T) {
	payload := []byte("<30>1 x")

	if got := string(frame(ProtocolUDP, payload)); got != "<30>1 x" {
		t.Errorf("udp: %q", got)
	}
	for _, protocol := range []string{ProtocolTCP, ProtocolTLS} {
		if got := string(frame(protocol, payload)); got != "7 <30>1 x" {
			t.Errorf("%s: %q", protocol, got)
		}
	}
}
