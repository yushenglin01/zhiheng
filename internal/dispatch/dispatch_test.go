package dispatch

import (
	"testing"
	"time"
)

func TestDeliveryPolicy(t *testing.T) {
	for _, c := range []int{0, 429, 408, 503} {
		for i := 1; i < 5; i++ {
			if s, d := Outcome(c, i); s != "queued" || d <= time.Second {
				t.Errorf("no retry for %d #%d", c, i)
			}
		}
		if s, _ := Outcome(c, 5); s != "failed" {
			t.Errorf("retried %d", c)
		}
	}
	for _, c := range []int{301, 302, 307, 401, 403, 422} {
		if s, _ := Outcome(c, 1); s != "failed" {
			t.Errorf("accepted %d", c)
		}
	}
	for _, c := range []int{200, 204, 299} {
		if s, _ := Outcome(c, 1); s != "delivered" {
			t.Errorf("denied %d", c)
		}
	}
}
