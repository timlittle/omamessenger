package app

// typing.go rate-limits typing events per (conversation, sender): a
// service can repeat or flood a typing report far faster than a human
// retypes (WhatsApp's own ChatPresence, Signal's TypingMessage,
// Telegram's UpdateUserTyping), and that cost is paid by this account
// alone, not by the sender, so it must be bounded no matter how often
// the service calls Ingest.Typing (see docs/decisions.md).

import (
	"context"
	"strings"
	"sync"
	"time"
)

// typingKey builds the key Ingest.Typing schedules under: a
// conversation can have several senders typing at once, so each gets
// its own rate limit.
func typingKey(conversationID, name string) string {
	return conversationID + "\x00" + name
}

// splitTypingKey reverses typingKey, for the publish callback that
// rebuilds the Typing event's fields from the key alone.
func splitTypingKey(key string) (conversationID, name string) {
	conversationID, name, _ = strings.Cut(key, "\x00")
	return conversationID, name
}

// typingWindow bounds how often a key may publish: at most once per
// window, carrying the latest state by the time it fires.
const typingWindow = 500 * time.Millisecond

// maxTrackedTypingKeys bounds typingLimiter's own memory: a sender's
// own display name is one half of its key (see Ingest.Typing) and is
// sender-controlled, so the number of distinct keys cannot be left
// unbounded. The oldest key is evicted to make room for a new one.
const maxTrackedTypingKeys = 1024

// typingState is one key's rate-limit state: when it last actually
// published, and the state still waiting out the window, if any.
type typingState struct {
	lastActive bool
	sentAt     time.Time

	pending       bool
	pendingActive bool
	pendingCtx    context.Context
	timer         *time.Timer
}

// typingLimiter publishes at most one event per key per window,
// dropping a repeat identical to what it last actually sent and
// otherwise carrying the latest state through to the window's end
// (trailing edge). It is its own small type rather than a coalescer
// instance because, unlike coalescer, an unchanged repeat must be
// dropped even outside any window, and its keys are bounded by
// eviction rather than left to grow forever (see remember).
type typingLimiter struct {
	window  time.Duration
	publish func(ctx context.Context, key string, active bool)

	mu     sync.Mutex
	states map[string]*typingState
	order  []string
	wg     sync.WaitGroup
}

// newTypingLimiter returns a typingLimiter that calls publish at most
// once per window for each key.
func newTypingLimiter(window time.Duration, publish func(ctx context.Context, key string, active bool)) *typingLimiter {
	return &typingLimiter{window: window, publish: publish, states: map[string]*typingState{}}
}

// schedule reports active for key: a repeat of the state key last
// actually sent, within the window, is dropped; a real change outside
// the window publishes at once; anything else waits for the window's
// remaining time, taking the latest state by then. ctx is stored via
// context.WithoutCancel so a caller that has moved on cannot cancel a
// still-pending publish.
func (t *typingLimiter) schedule(ctx context.Context, key string, active bool) {
	t.mu.Lock()

	st, ok := t.states[key]
	if !ok {
		st = &typingState{}
		t.remember(key, st)
	}

	if st.pending {
		st.pendingActive = active
		st.pendingCtx = context.WithoutCancel(ctx)
		t.mu.Unlock()
		return
	}

	elapsed := time.Since(st.sentAt)
	if !st.sentAt.IsZero() && elapsed < t.window {
		if active == st.lastActive {
			t.mu.Unlock()
			return // identical repeat within the window: drop
		}

		st.pending = true
		st.pendingActive = active
		st.pendingCtx = context.WithoutCancel(ctx)
		remaining := t.window - elapsed
		st.timer = time.AfterFunc(remaining, func() { t.flush(key) })
		t.mu.Unlock()
		return
	}

	st.lastActive = active
	st.sentAt = time.Now()
	t.mu.Unlock()

	t.publish(ctx, key, active)
}

// flush runs once key's trailing window has elapsed. A state that
// settled back to what was already sent, by the time the window ran
// out, publishes nothing - only a real change at the end of the
// window costs an event.
func (t *typingLimiter) flush(key string) {
	t.wg.Add(1)
	defer t.wg.Done()

	t.mu.Lock()
	st, ok := t.states[key]
	if !ok || !st.pending {
		t.mu.Unlock()
		return
	}

	st.pending = false
	st.timer = nil
	active, ctx := st.pendingActive, st.pendingCtx

	if active == st.lastActive {
		t.mu.Unlock()
		return
	}

	st.lastActive = active
	st.sentAt = time.Now()
	t.mu.Unlock()

	t.publish(ctx, key, active)
}

// remember adds key's fresh state to the map, evicting the oldest
// tracked key first once the bound is reached. Call with mu held.
func (t *typingLimiter) remember(key string, st *typingState) {
	if len(t.states) >= maxTrackedTypingKeys {
		oldest, rest := t.order[0], t.order[1:]
		if old := t.states[oldest]; old != nil && old.timer != nil {
			old.timer.Stop()
		}
		delete(t.states, oldest)
		t.order = rest
	}

	t.states[key] = st
	t.order = append(t.order, key)
}

// stop drops every pending timer without publishing it, for shutdown.
func (t *typingLimiter) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()

	for _, st := range t.states {
		if st.timer != nil {
			st.timer.Stop()
			st.timer = nil
		}
		st.pending = false
	}
}

// wait blocks until every flush already in flight has finished.
func (t *typingLimiter) wait() {
	t.wg.Wait()
}
