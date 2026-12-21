package auth

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionBinding(t *testing.T) {
	if CSRF("secret", "a") == CSRF("secret", "b") || CSRF("a", "id") == CSRF("b", "id") {
		t.Fatal("csrf not bound to login")
	}
	for _, v := range []string{"", strings.Repeat(" ", 18), "12345678901", strings.Repeat("字", 25)} {
		if _, e := Hash(v); e == nil {
			t.Fatal("weak or oversize password accepted")
		}
	}
}
func TestConcurrentRateLimit(t *testing.T) {
	var l Limiter
	var wg sync.WaitGroup
	var allowed atomic.Int32
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Take("s", 18, time.Minute) {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 18 || !l.Take("other", 1, time.Minute) {
		t.Fatalf("allowed %d", allowed.Load())
	}
}
