package logger

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type Level string

const (
	DEBUG Level = "DEBUG"
	INFO  Level = "INFO"
	WARN  Level = "WARN"
	ERROR Level = "ERROR"
)

type entry struct {
	Time    string      `json:"time"`
	Level   Level       `json:"level"`
	Msg     string      `json:"msg"`
	Data    interface{} `json:"data,omitempty"`
}

func log(level Level, msg string, data interface{}) {
	e := entry{
		Time:  time.Now().UTC().Format(time.RFC3339),
		Level: level,
		Msg:   msg,
		Data:  data,
	}
	b, err := json.Marshal(e)
	if err != nil {
		fmt.Fprintf(os.Stderr, `{"level":"ERROR","msg":"log marshal failed: %s"}`+"\n", err)
		return
	}
	fmt.Println(string(b))
}

func Debug(msg string, data ...interface{}) {
	var d interface{}
	if len(data) > 0 {
		d = data[0]
	}
	log(DEBUG, msg, d)
}

func Info(msg string, data ...interface{}) {
	var d interface{}
	if len(data) > 0 {
		d = data[0]
	}
	log(INFO, msg, d)
}

func Warn(msg string, data ...interface{}) {
	var d interface{}
	if len(data) > 0 {
		d = data[0]
	}
	log(WARN, msg, d)
}

func Error(msg string, data ...interface{}) {
	var d interface{}
	if len(data) > 0 {
		d = data[0]
	}
	log(ERROR, msg, d)
}
