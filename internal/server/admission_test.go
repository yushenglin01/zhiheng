package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"zhiheng/internal/core"
)

func TestAdmissionBoundsWaitersAndHonorsCancellation(t *testing.T) {
	app := &App{querySlots: make(chan struct{}, 1), queryQueue: make(chan struct{}, 1)}
	if err := app.acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiter := make(chan error, 1)
	go func() { waiter <- app.acquire(ctx) }()
	waitUntilQueued := func() {
		t.Helper()
		until := time.Now().Add(time.Second)
		for len(app.queryQueue) != 1 {
			if time.Now().After(until) {
				t.Fatal("request was never queued")
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitUntilQueued()
	if code, _ := core.Public(app.acquire(t.Context())); code != 429 {
		t.Fatal("queue overflow must fail")
	}
	cancel()
	if !errors.Is(<-waiter, context.Canceled) || len(app.queryQueue) > 0 {
		t.Fatal("canceled request remained queued")
	}
	go func() { waiter <- app.acquire(t.Context()) }()
	waitUntilQueued()
	app.releaseSlot()
	if err := <-waiter; err != nil {
		t.Fatal(err)
	}
	app.releaseSlot()
	if len(app.querySlots)+len(app.queryQueue) != 0 {
		t.Fatal("slot leak")
	}
}
