package logger

import (
	"encoding/json"
	"fmt"
	"os"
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

type Logger struct {
	mu     sync.Mutex
	name   string
	level  Level
}

type logEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Bot     string `json:"bot"`
	Message string `json:"msg"`
}

func New(name string, level Level) *Logger {
	return &Logger{name: name, level: level}
}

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

func (l *Logger) log(level Level, levelStr string, format string, args ...interface{}) {
	if level < l.level {
		return
	}
	msg := fmt.Sprintf(format, args...)
	entry := logEntry{
		Time:    time.Now().UTC().Format(time.RFC3339),
		Level:   levelStr,
		Bot:     l.name,
		Message: msg,
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	data, _ := json.Marshal(entry)
	fmt.Fprintln(os.Stdout, string(data))
}

func (l *Logger) Debug(format string, args ...interface{}) { l.log(DEBUG, "DEBUG", format, args...) }
func (l *Logger) Info(format string, args ...interface{})  { l.log(INFO, "INFO", format, args...) }
func (l *Logger) Warn(format string, args ...interface{})  { l.log(WARN, "WARN", format, args...) }
func (l *Logger) Error(format string, args ...interface{}) { l.log(ERROR, "ERROR", format, args...) }
func (l *Logger) Fatal(format string, args ...interface{}) {
	l.log(FATAL, "FATAL", format, args...)
	os.Exit(1)
}
