package syslog

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	facilityKernel = 0
	facilityDaemon = 3

	severityCritical = 2
	severityError    = 3
	severityWarning  = 4
	severityInfo     = 6
	severityDebug    = 7

	// Size limits of a whole message. 2048 bytes is what every RFC 5426
	// receiver should accept in a datagram.
	maxDatagram = 2048
	maxStream   = 8192

	timestampLayout = "2006-01-02T15:04:05.000000Z07:00"
)

// Message is one log line with the fields RFC 5424 needs.
type Message struct {
	Facility int
	Severity int
	Time     time.Time
	Hostname string
	AppName  string
	ProcID   string
	Text     string
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// format renders the message as RFC 5424, sized and cleaned for the protocol.
func (m Message) format(protocol string) []byte {
	facility, severity := m.Facility, m.Severity
	if facility < 0 || facility > 23 {
		facility = facilityDaemon
	}
	if severity < 0 || severity > 7 {
		severity = severityInfo
	}

	text := strings.ReplaceAll(strings.ToValidUTF8(m.Text, "\uFFFD"), "\x00", "")
	text = strings.TrimRight(text, "\r\n")
	limit := maxStream
	if protocol == ProtocolUDP {
		// Receivers may split a datagram at line breaks (VictoriaLogs does).
		text = lineBreaks.Replace(text)
		limit = maxDatagram
	}

	var out strings.Builder
	out.WriteByte('<')
	out.WriteString(strconv.Itoa(facility*8 + severity))
	out.WriteString(">1 ")
	out.WriteString(m.Time.UTC().Format(timestampLayout))
	for _, field := range []string{
		headerField(m.Hostname, 255),
		headerField(m.AppName, 48),
		headerField(m.ProcID, 128),
		"-", // MSGID
		"-", // STRUCTURED-DATA
	} {
		out.WriteByte(' ')
		out.WriteString(field)
	}
	out.WriteByte(' ')
	out.WriteString(truncate(text, limit-out.Len()))

	return []byte(out.String())
}

// headerField reduces a value to printable ASCII without spaces.
func headerField(value string, maxLength int) string {
	if value == "" {
		return "-"
	}
	value = strings.Map(func(r rune) rune {
		if r < 33 || r > 126 {
			return '_'
		}
		return r
	}, value)
	if len(value) > maxLength {
		value = value[:maxLength]
	}
	return value
}

// truncate cuts valid UTF-8 to at most length bytes without splitting a rune.
func truncate(text string, length int) string {
	if len(text) <= length {
		return text
	}
	for length > 0 && !utf8.RuneStart(text[length]) {
		length--
	}
	return text[:length]
}

// frame adds the octet count stream transports need (RFC 6587, RFC 5425).
func frame(protocol string, payload []byte) []byte {
	if protocol == ProtocolUDP {
		return payload
	}
	framed := strconv.AppendInt(nil, int64(len(payload)), 10)
	framed = append(framed, ' ')
	return append(framed, payload...)
}
