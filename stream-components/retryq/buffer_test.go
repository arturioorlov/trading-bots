package retryq

import (
	"fmt"
	"sync"
	"testing"
)

func TestBufferOverflowAndPartialFlush(t *testing.T) {
	queue := New(3, 2)
	for _, message := range []string{"dropped", "first", "second", "third"} {
		queue.Push(message)
	}
	queue.Flush()
	queue.Flush() // A full Ready channel must leave the pending suffix intact.
	assertReady(t, queue.Ready(), "first", "second")
	queue.Push("fourth")
	queue.Flush()
	assertReady(t, queue.Ready(), "third", "fourth")
	queue.Flush()
	assertReady(t, queue.Ready())
}

func assertReady(t *testing.T, ready <-chan string, want ...string) {
	t.Helper()
	for _, item := range want {
		select {
		case got := <-ready:
			if got != item {
				t.Fatalf("got %q, want %q", got, item)
			}
		default:
			t.Fatalf("ready queue is empty, want %q", item)
		}
	}
	select {
	case extra := <-ready:
		t.Fatalf("unexpected ready value %q", extra)
	default:
	}
}

func TestBufferConcurrentPushAndFlush(t *testing.T) {
	const count = 32
	queue := New(count, count)
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			queue.Push(fmt.Sprintf("event %d", i))
			queue.Flush()
		}(i)
	}
	workers.Wait()

	seen := make(map[string]bool, count)
	for i := 0; i < count; i++ {
		select {
		case item := <-queue.Ready():
			if seen[item] {
				t.Errorf("duplicate ready value %q", item)
			}
			seen[item] = true
		default:
			t.Fatalf("got %d ready values, want %d", i, count)
		}
	}
	for i := 0; i < count; i++ {
		if item := fmt.Sprintf("event %d", i); !seen[item] {
			t.Errorf("missing ready value %q", item)
		}
	}
	assertReady(t, queue.Ready())
}
