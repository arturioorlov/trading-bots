package eventlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoggerFilterAndEscaping(t *testing.T) {
	var output bytes.Buffer
	logger := New("test component", WARN, &output)
	if err := logger.Write(INFO, "filtered"); err != nil || output.Len() != 0 {
		t.Fatalf("filtered call wrote %q and returned %v", output.String(), err)
	}

	const message = "one \"quote\" and a \\ path\nsecond\tline"
	if err := logger.Write(WARN, "%s", message); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(output.String(), "\n"); got != 1 {
		t.Fatalf("got %d physical lines, want 1", got)
	}

	var entry logEntry
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Message != message || entry.Level != "warn" || entry.Source != "test component" {
		t.Errorf("unexpected entry: %+v", entry)
	}
	if _, err := time.Parse(time.RFC3339, entry.Time); err != nil {
		t.Errorf("invalid timestamp %q: %v", entry.Time, err)
	}
}

type failingWriter struct {
	calls int
	err   error
}

func (w *failingWriter) Write([]byte) (int, error) {
	w.calls++
	return 0, w.err
}

func TestLoggerWriteError(t *testing.T) {
	sink := &failingWriter{err: errors.New("sink unavailable")}
	logger := New("test component", WARN, sink)
	if err := logger.Write(DEBUG, "filtered"); err != nil {
		t.Errorf("filtered message returned %v", err)
	}
	if err := logger.Write(Level(100), "invalid"); err == nil {
		t.Error("invalid level unexpectedly succeeded")
	}
	if sink.calls != 0 {
		t.Fatalf("filtered or invalid levels attempted %d writes", sink.calls)
	}
	if err := logger.Write(ERROR, "retained"); !errors.Is(err, sink.err) {
		t.Errorf("got %v, want sink error", err)
	}
	if sink.calls != 1 {
		t.Errorf("got %d sink calls, want 1", sink.calls)
	}
}

func TestLoggerConcurrentWrites(t *testing.T) {
	const count = 32
	var output bytes.Buffer
	logger := New("test component", INFO, &output)
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			if err := logger.Write(INFO, "event %d", i); err != nil {
				t.Errorf("write %d: %v", i, err)
			}
		}(i)
	}
	workers.Wait()

	lines := bytes.Split(bytes.TrimSuffix(output.Bytes(), []byte("\n")), []byte("\n"))
	if len(lines) != count {
		t.Fatalf("got %d lines, want %d", len(lines), count)
	}
	seen := make(map[string]bool, count)
	for _, line := range lines {
		var entry logEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("invalid journal line %q: %v", line, err)
		}
		seen[entry.Message] = true
	}
	for i := 0; i < count; i++ {
		if !seen[fmt.Sprintf("event %d", i)] {
			t.Errorf("missing event %d", i)
		}
	}
}

func TestParseLevelDefaultsToInfo(t *testing.T) {
	for label, want := range map[string]Level{
		"debug": DEBUG, "info": INFO, "warn": WARN, "error": ERROR, "": INFO, "other": INFO,
	} {
		if got := ParseLevel(label); got != want {
			t.Errorf("ParseLevel(%q) = %d, want %d", label, got, want)
		}
	}
}
