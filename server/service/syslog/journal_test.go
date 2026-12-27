package syslog

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseJournalEntry(t *testing.T) {
	line := `{"__REALTIME_TIMESTAMP":"1798322400123456","PRIORITY":"4","SYSLOG_FACILITY":"10",` +
		`"SYSLOG_IDENTIFIER":"sshd","_COMM":"sshd-session","_PID":"812","_HOSTNAME":"kvm-1","MESSAGE":"Failed password"}`

	message, ok := parseJournalEntry([]byte(line), 1)
	if !ok {
		t.Fatal("entry rejected")
	}
	want := Message{
		Facility: 10,
		Severity: 4,
		Time:     time.UnixMicro(1798322400123456),
		Hostname: "kvm-1",
		AppName:  "sshd",
		ProcID:   "812",
		Text:     "Failed password",
	}
	if message != want {
		t.Fatalf("got  %+v\nwant %+v", message, want)
	}
}

func TestParseJournalEntryDefaults(t *testing.T) {
	kernel, ok := parseJournalEntry([]byte(`{"_TRANSPORT":"kernel","MESSAGE":"EXT4-fs error"}`), 1)
	if !ok || kernel.Facility != 0 || kernel.Severity != 6 {
		t.Fatalf("kernel entry: %v %+v", ok, kernel)
	}

	other, ok := parseJournalEntry([]byte(`{"_COMM":"wifi.sh","MESSAGE":"scan"}`), 1)
	if !ok || other.Facility != 3 || other.AppName != "wifi.sh" {
		t.Fatalf("daemon entry: %v %+v", ok, other)
	}
}

func TestParseJournalEntryValueShapes(t *testing.T) {
	binary, ok := parseJournalEntry([]byte(`{"MESSAGE":[104,105,10,120]}`), 1)
	if !ok || binary.Text != "hi\nx" {
		t.Fatalf("binary message: %v %q", ok, binary.Text)
	}

	repeated, ok := parseJournalEntry([]byte(`{"MESSAGE":"m","SYSLOG_IDENTIFIER":["first","second"]}`), 1)
	if !ok || repeated.AppName != "first" {
		t.Fatalf("repeated field: %v %q", ok, repeated.AppName)
	}
}

func TestParseJournalEntrySkips(t *testing.T) {
	for _, line := range []string{
		`not json`,
		`{}`,
		`{"MESSAGE":null}`,
		`{"MESSAGE":""}`,
		`{"MESSAGE":"own","_PID":"77"}`,
	} {
		if _, ok := parseJournalEntry([]byte(line), 77); ok {
			t.Errorf("entry accepted: %s", line)
		}
	}
}

func TestReadJournalSkipsOversizedLines(t *testing.T) {
	input := `{"MESSAGE":"one"}` + "\n" +
		`{"MESSAGE":"` + strings.Repeat("x", maxJournalLine) + `"}` + "\n" +
		`{"MESSAGE":"two"}` + "\n" +
		`{"MESSAGE":"half a li`

	var texts []string
	oversized := 0
	readJournal(strings.NewReader(input), 1, func(message Message) {
		texts = append(texts, message.Text)
	}, func() { oversized++ })

	if strings.Join(texts, ",") != "one,two" || oversized != 1 {
		t.Fatalf("texts = %v, oversized = %d", texts, oversized)
	}
}

func TestFollowJournalRestartsWithoutBacklog(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var backlogs []int
	var texts []string

	open := func(_ context.Context, backlog int) (io.ReadCloser, error) {
		mu.Lock()
		defer mu.Unlock()
		backlogs = append(backlogs, backlog)
		if len(backlogs) == 3 {
			cancel()
		}
		return io.NopCloser(strings.NewReader(`{"MESSAGE":"m"}` + "\n")), nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		followJournal(ctx, open, journalBacklog, time.Millisecond, func(message Message) {
			mu.Lock()
			defer mu.Unlock()
			texts = append(texts, message.Text)
		}, func() {})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("followJournal did not stop")
	}

	mu.Lock()
	defer mu.Unlock()
	if backlogs[0] != journalBacklog || backlogs[1] != 0 || backlogs[2] != 0 {
		t.Fatalf("backlogs = %v", backlogs)
	}
	if len(texts) < 2 {
		t.Fatalf("texts = %v", texts)
	}
}

func TestJournalArguments(t *testing.T) {
	arguments := strings.Join(journalArguments(200), " ")

	for _, want := range []string{"--follow", "--output=json", "--all", "--boot", "--lines=200", "--output-fields="} {
		if !strings.Contains(arguments, want) {
			t.Errorf("missing %s in %s", want, arguments)
		}
	}
}
