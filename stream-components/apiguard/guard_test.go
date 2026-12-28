package apiguard

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestAPIHealthFailureThresholdAndRecovery(t *testing.T) {
	health := NewAPIHealth(2)
	if !health.IsHealthy() || health.ErrorRate() != 0 {
		t.Fatal("new client should be healthy with no recorded errors")
	}

	health.RecordError()
	if !health.IsHealthy() || health.ConsecutiveErrors() != 1 {
		t.Fatal("one error should stay below the failure threshold")
	}
	health.RecordSuccess()
	health.RecordError()
	if health.IsDown() || health.ConsecutiveErrors() != 1 {
		t.Fatal("a success should break the failure streak")
	}
	health.RecordError()
	if !health.IsDown() || health.IsHealthy() || health.ConsecutiveErrors() != 2 {
		t.Fatal("two consecutive errors should mark the client down")
	}
	health.RecordSuccess()
	if !health.IsHealthy() || health.IsDown() || health.ConsecutiveErrors() != 0 {
		t.Fatal("success should restore health and clear the failure streak")
	}
	if got := health.ErrorRate(); got != 3.0/5.0 {
		t.Errorf("lifetime error rate = %g, want %g", got, 3.0/5.0)
	}
}

func TestAPIHealthConcurrentFailures(t *testing.T) {
	const count = 32
	health := NewAPIHealth(count)
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			health.RecordError()
			_ = health.IsHealthy()
			_ = health.ErrorRate()
		}()
	}
	workers.Wait()
	if got := health.ConsecutiveErrors(); got != count || !health.IsDown() || health.ErrorRate() != 1 {
		t.Fatalf("got %d consecutive errors, down=%t, rate=%g", got, health.IsDown(), health.ErrorRate())
	}
}

func TestRateLimiterBackoffGrowsCapsAndRestarts(t *testing.T) {
	limiter := NewRateLimiter(1, 1)
	checkBackoff := func(want time.Duration) {
		t.Helper()
		before := time.Now()
		limiter.RecordHTTP429()
		after := time.Now()
		until := limiter.backoffUntil
		if until.Before(before.Add(want)) || until.After(after.Add(want)) {
			t.Fatalf("backoff = %v to %v, want %v", until.Sub(after), until.Sub(before), want)
		}
		if limiter.tokens != 0 {
			t.Errorf("backoff left %g tokens available, want 0", limiter.tokens)
		}
	}

	for _, seconds := range []int{1, 2, 4, 8, 16, 32, 64, 64} {
		checkBackoff(time.Duration(seconds) * time.Second)
	}
	limiter.RecordSuccess()
	checkBackoff(time.Second)
}

type observedContext struct {
	context.Context
	checks chan struct{}
}

func (c observedContext) Done() <-chan struct{} {
	select {
	case c.checks <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func TestRateLimiterCancelsWhileWaiting(t *testing.T) {
	for _, state := range []string{"backoff", "empty bucket"} {
		t.Run(state, func(t *testing.T) {
			limiter := NewRateLimiter(1e-6, 1)
			if state == "backoff" {
				limiter.RecordHTTP429()
			} else if err := limiter.Wait(context.Background()); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			checks := make(chan struct{}, 2)
			result := make(chan error, 1)
			go func() { result <- limiter.Wait(observedContext{ctx, checks}) }()

			timeout := time.NewTimer(2 * time.Second)
			defer timeout.Stop()
			// The second check is made after the limiter enters its waiting path.
			for i := 0; i < 2; i++ {
				select {
				case <-checks:
				case <-timeout.C:
					t.Fatal("limiter did not reach its cancellable wait")
				}
			}
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("Wait returned %v, want context.Canceled", err)
				}
			case <-timeout.C:
				t.Fatal("Wait did not return after cancellation")
			}
		})
	}
}

func TestRateLimiterConcurrentBurst(t *testing.T) {
	const count = 32
	limiter := NewRateLimiter(1e-6, count)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := limiter.Wait(ctx); err != nil {
				t.Errorf("request in burst failed: %v", err)
			}
		}()
	}
	workers.Wait()
	if got := limiter.tokens; got < 0 || got >= 1 {
		t.Errorf("tokens after admitting one burst = %g, want less than 1", got)
	}
}
