package syslog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	// Entries of the current boot sent when forwarding starts, so that boot
	// messages reach the receiver. There is no cursor file, so a restart of the
	// server can send them again.
	journalBacklog = 200
	// Longer JSON lines (core dumps and the like) are skipped.
	maxJournalLine = 256 * 1024
	// Pause before journalctl is started again.
	journalRetry = 5 * time.Second
)

// openJournalFunc starts a stream of journal entries, one JSON object per line.
// The stream must end when ctx ends.
type openJournalFunc func(ctx context.Context, backlog int) (io.ReadCloser, error)

func journalArguments(backlog int) []string {
	return []string{
		"--follow",
		"--output=json",
		"--all",
		"--boot",
		"--lines=" + strconv.Itoa(backlog),
		"--output-fields=MESSAGE,PRIORITY,SYSLOG_FACILITY,SYSLOG_IDENTIFIER,_COMM,_PID,_HOSTNAME,_TRANSPORT",
	}
}

type journalProcess struct {
	io.ReadCloser
	cmd *exec.Cmd
}

// Close ends journalctl; Wait also closes the pipe.
func (p journalProcess) Close() error {
	_ = p.cmd.Process.Kill()
	return p.cmd.Wait()
}

func openJournalctl(ctx context.Context, backlog int) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, "journalctl", journalArguments(backlog)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return journalProcess{ReadCloser: stdout, cmd: cmd}, nil
}

// followJournal reads the journal until ctx ends and restarts the stream if it
// stops. Only the first stream asks for the backlog.
func followJournal(ctx context.Context, open openJournalFunc, backlog int, retry time.Duration, emit func(Message), skipped func()) {
	ownPID := os.Getpid()
	warned := false

	for ctx.Err() == nil {
		stream, err := open(ctx, backlog)
		if err == nil {
			backlog = 0
			readJournal(stream, ownPID, emit, skipped)
			err = stream.Close()
		}
		if ctx.Err() == nil && !warned {
			warned = true
			log.Warnf("syslog forwarding: journal stream ended, retrying: %v", err)
		}

		select {
		case <-ctx.Done():
		case <-time.After(retry):
		}
	}
}

// readJournal emits the entries of one stream. A last line without its line
// break is incomplete and ignored.
func readJournal(stream io.Reader, ownPID int, emit func(Message), skipped func()) {
	reader := bufio.NewReaderSize(stream, 16*1024)
	var line []byte
	oversized := false

	for {
		part, err := reader.ReadSlice('\n')
		if !oversized {
			if len(line)+len(part) > maxJournalLine {
				oversized = true
				line = line[:0]
			} else {
				line = append(line, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return
		}

		if oversized {
			skipped()
		} else if message, ok := parseJournalEntry(line, ownPID); ok {
			emit(message)
		}
		line, oversized = line[:0], false
	}
}

// journalValue accepts the shapes journalctl uses for a field: a string, an
// array of bytes (not printable) or an array of strings (field set twice).
type journalValue string

func (v *journalValue) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		*v = journalValue(text)
		return nil
	}
	var numbers []uint16
	if json.Unmarshal(data, &numbers) == nil {
		raw := make([]byte, len(numbers))
		for i, number := range numbers {
			raw[i] = byte(number)
		}
		*v = journalValue(raw)
		return nil
	}
	var values []string
	if json.Unmarshal(data, &values) == nil && len(values) > 0 {
		*v = journalValue(values[0])
	}
	return nil
}

type journalEntry struct {
	Timestamp  journalValue `json:"__REALTIME_TIMESTAMP"`
	Message    journalValue `json:"MESSAGE"`
	Priority   journalValue `json:"PRIORITY"`
	Facility   journalValue `json:"SYSLOG_FACILITY"`
	Identifier journalValue `json:"SYSLOG_IDENTIFIER"`
	Command    journalValue `json:"_COMM"`
	PID        journalValue `json:"_PID"`
	Hostname   journalValue `json:"_HOSTNAME"`
	Transport  journalValue `json:"_TRANSPORT"`
}

// parseJournalEntry converts one JSON line. Entries without a message and the
// server's own entries (the logrus hook delivers those) are rejected.
func parseJournalEntry(line []byte, ownPID int) (Message, bool) {
	var entry journalEntry
	if json.Unmarshal(line, &entry) != nil || entry.Message == "" || string(entry.PID) == strconv.Itoa(ownPID) {
		return Message{}, false
	}

	message := Message{
		Facility: facilityDaemon,
		Severity: severityInfo,
		Time:     time.Now(),
		Hostname: string(entry.Hostname),
		AppName:  string(entry.Identifier),
		ProcID:   string(entry.PID),
		Text:     string(entry.Message),
	}
	if entry.Transport == "kernel" {
		message.Facility = facilityKernel
	}
	if facility, err := strconv.Atoi(string(entry.Facility)); err == nil {
		message.Facility = facility
	}
	if severity, err := strconv.Atoi(string(entry.Priority)); err == nil {
		message.Severity = severity
	}
	if micros, err := strconv.ParseInt(string(entry.Timestamp), 10, 64); err == nil {
		message.Time = time.UnixMicro(micros)
	}
	if message.AppName == "" {
		message.AppName = string(entry.Command)
	}
	return message, true
}
