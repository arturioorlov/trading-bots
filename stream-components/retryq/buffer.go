// Package retryq holds a bounded backlog and drains it into a nonblocking channel.
package retryq

import "sync"

type Buffer struct {
	bufferMu  sync.Mutex
	buffer    []string
	bufferMax int
	events    chan string
}

// New panics for nonpositive capacities. Both queues have independent bounds.
func New(maxPending, maxReady int) *Buffer {
	if maxPending < 1 || maxReady < 1 {
		panic("capacities must be positive")
	}
	return &Buffer{bufferMax: maxPending, events: make(chan string, maxReady)}
}

func (t *Buffer) Ready() <-chan string { return t.events }

// Push drops the oldest pending value when the backlog is full.
func (t *Buffer) Push(text string) {
	t.bufferMu.Lock()
	defer t.bufferMu.Unlock()
	if len(t.buffer) >= t.bufferMax {
		t.buffer[0] = ""
		t.buffer = t.buffer[1:]
	}
	t.buffer = append(t.buffer, text)
}

// Flush preserves any suffix that does not fit in Ready. Call it again after draining.
func (t *Buffer) Flush() {
	t.bufferMu.Lock()
	defer t.bufferMu.Unlock()
	if len(t.buffer) == 0 {
		return
	}
	pending := t.buffer
	t.buffer = nil
	for i, m := range pending {
		select {
		case t.events <- m:
		default:
			t.buffer = append(t.buffer, pending[i:]...)
			return
		}
	}
}
