// Package eventlog writes one JSON event per line to a caller-provided sink.
package eventlog

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
)

type Level int

const (
	DEBUG Level = iota
	INFO
	WARN
	ERROR
	FATAL
)

// ParseLevel recognizes debug, warn and error. All other inputs default to INFO.
func ParseLevel(s string) Level {
	switch s {
	case "debug":
		return DEBUG
	case "warn":
		return WARN
	case "error":
		return ERROR
	default:
		return INFO
	}
}

type Logger struct {
	mu     sync.Mutex
	name   string
	level  Level
	output io.Writer
}

type logEntry struct {
	Time    string
	Level   string
	Source  string
	Message string
}

func New(name string, level Level, output io.Writer) *Logger {
	return &Logger{name: name, level: level, output: output}
}

// Write accepts a safe message template. It cannot redact sensitive arguments.
func (l *Logger) Write(level Level, format string, args ...interface{}) error {
	if level < DEBUG || level > FATAL {
		return fmt.Errorf("unknown log level %d", level)
	}
	if level < l.level {
		return nil
	}
	msg := fmt.Sprintf(format, args...)
	entry := logEntry{
		Time:    time.Now().UTC().Format(time.RFC3339),
		Level:   [...]string{"debug", "info", "warn", "error", "fatal"}[level],
		Source:  l.name,
		Message: msg,
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return json.NewEncoder(l.output).Encode(entry)
}
