package app

// An internal test: messageQueue's stop-then-enqueue ordering is only
// reachable from outside through a racy shutdown, which a black-box
// test cannot set up deterministically.

import (
	"context"
	"testing"
	"time"
)

// TestMessageQueue_PublishesNothingAfterStop checks an event enqueued
// once shutdown has stopped the queue is dropped, not published: a
// connector still seeding history while the helper exits must not
// start a publish that the shutdown is no longer waiting for.
func TestMessageQueue_PublishesNothingAfterStop(t *testing.T) {
	t.Parallel()

	q := newMessageQueue(newRateBudget(1<<20, 1<<20, time.Second))
	q.stop()

	published := false
	q.enqueue(t.Context(), "m1", 10, func(context.Context) { published = true })
	q.wait()

	if published {
		t.Error("enqueue() after stop() published the event")
	}
	if q.contains("m1") {
		t.Error("enqueue() after stop() kept the event queued")
	}
}
