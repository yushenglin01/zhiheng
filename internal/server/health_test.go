package server

import (
	"testing"
	"time"
)

func TestModelProbePool(t *testing.T) {
	a := &App{}
	x := a.healthFor("test")
	now := time.Now()
	x.observed(serviceCheck{Service: "test", State: "down", CheckedAt: now})
	x.observed(serviceCheck{Service: "test", State: "ok", CheckedAt: now.Add(-time.Minute)})
	if v, _ := x.snapshot(); v.State != "down" {
		t.Fatal(v)
	}
	x.observed(serviceCheck{Service: "test", State: "cooldown", CheckedAt: now.Add(time.Second)})
	if v, _ := x.snapshot(); v.State != "cooldown" || v.Cooldown <= 0 {
		t.Fatal(v)
	}
	x.observed(serviceCheck{Service: "test", State: "ok", CheckedAt: now.Add(2 * time.Second)})
	if v, _ := x.snapshot(); v.State != "ok" || v.Cooldown > 0 {
		t.Fatal(v)
	}
	if _, ok := a.healthFor("another").snapshot(); ok {
		t.Fatal("health crossed services")
	}
}
