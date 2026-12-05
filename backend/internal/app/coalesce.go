package app

// coalesce.go coalesces an event per key, so a burst of updates for the
// same key - a reaction or poll vote repeating far faster than the UI
// needs to see it, or one sender's name change fanning out across every
// conversation whose newest message is theirs - publishes at most one
// event per key per window, carrying the latest state, instead of one
// per update (see docs/decisions.md).

import (
	"context"
	"sync"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// coalesceWindow bounds how often a coalesced event is sent for the
// same key.
const coalesceWindow = 250 * time.Millisecond

// updateByteBudget caps messageUpdates' total publish bytes per
// second across every message id, since coalesceWindow alone only
// bounds one id at a time (see docs/decisions.md).
const updateByteBudget = 1 << 20 // 1 MiB/s

// budgetRefillInterval is how often a budgeted coalescer's rateBudget
// tops up and retries what is waiting on it.
const budgetRefillInterval = 50 * time.Millisecond

// rateBudget is a token bucket capping total bytes per second spent
// across every key, not just one key at a time.
type rateBudget struct {
	mu     sync.Mutex
	tokens int
	cap    int
	refill int
}

// newRateBudget returns a rateBudget starting full, so an initial
// burst up to bytesPerSecond publishes at once.
func newRateBudget(bytesPerSecond int, interval time.Duration) *rateBudget {
	return &rateBudget{
		tokens: bytesPerSecond,
		cap:    bytesPerSecond,
		refill: int(float64(bytesPerSecond) * interval.Seconds()),
	}
}

// take spends n tokens if available, reporting whether it did.
func (b *rateBudget) take(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.tokens < n {
		return false
	}

	b.tokens -= n
	return true
}

// tick refills by one interval's worth, capped at the starting size.
func (b *rateBudget) tick() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.tokens += b.refill
	if b.tokens > b.cap {
		b.tokens = b.cap
	}
}

// coalescedUpdate is one key's coalesced event. timer is nil once its
// debounce window has elapsed, meaning only a budget, if any, still
// holds it back.
type coalescedUpdate[T any] struct {
	timer *time.Timer
	ctx   context.Context
	state T
}

// coalescer debounces a per-key event (trailing edge). budget and size
// are set only when total publishing cost must also be capped across
// every key (messageUpdates, not conversationUpdates - see
// docs/decisions.md for why). ready holds keys past their window but
// still waiting on budget, oldest first; a cancelled or stopped key
// left in ready is simply skipped when drain reaches it.
type coalescer[T any] struct {
	window  time.Duration
	publish func(ctx context.Context, key string, state T)
	budget  *rateBudget
	size    func(T) int

	mu      sync.Mutex
	pending map[string]*coalescedUpdate[T]
	ready   []string
	wg      sync.WaitGroup
}

// newCoalescer returns a coalescer that calls publish at most once per
// window for each key scheduled, with no total budget across keys.
func newCoalescer[T any](window time.Duration, publish func(ctx context.Context, key string, state T)) *coalescer[T] {
	return &coalescer[T]{window: window, publish: publish}
}

// newBudgetedCoalescer is newCoalescer plus a shared rateBudget: a key
// that cannot afford to publish once its window elapses waits in a
// FIFO queue instead, retried as the budget refills (see runBudget).
func newBudgetedCoalescer[T any](window time.Duration, budget *rateBudget, size func(T) int, publish func(ctx context.Context, key string, state T)) *coalescer[T] {
	c := newCoalescer(window, publish)
	c.budget = budget
	c.size = size
	return c
}

// schedule coalesces an event for key, carrying state: a call for a
// key already pending, mid-window or waiting on budget, just replaces
// the state this will publish. ctx is stored via context.WithoutCancel
// so a caller that has moved on cannot cancel a still-pending publish.
func (c *coalescer[T]) schedule(ctx context.Context, key string, state T) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if p, ok := c.pending[key]; ok {
		p.state = state
		if p.timer != nil {
			p.timer.Reset(c.window)
		}
		return
	}

	if c.pending == nil {
		c.pending = map[string]*coalescedUpdate[T]{}
	}

	p := &coalescedUpdate[T]{ctx: context.WithoutCancel(ctx), state: state}
	p.timer = time.AfterFunc(c.window, func() { c.flush(key) })
	c.pending[key] = p
}

// flush runs once key's window has elapsed. With a budget, it tries
// to spend the update's size from it; on failure it joins ready
// rather than publishing or being dropped. wg is counted here, not in
// schedule, so a timer stop can never race its own firing goroutine.
func (c *coalescer[T]) flush(key string) {
	c.wg.Add(1)
	defer c.wg.Done()

	c.mu.Lock()
	p, ok := c.pending[key]
	if !ok {
		c.mu.Unlock()
		return
	}
	p.timer = nil

	if c.budget == nil || c.budget.take(c.size(p.state)) {
		delete(c.pending, key)
		c.mu.Unlock()
		c.publish(p.ctx, key, p.state)
		return
	}

	c.ready = append(c.ready, key)
	c.mu.Unlock()
}

// drain publishes ready's keys, oldest first, while the budget
// allows: one it cannot afford keeps its place, so nothing overtakes
// it. Called by runBudget after every refill.
func (c *coalescer[T]) drain() {
	for {
		c.mu.Lock()

		if len(c.ready) == 0 {
			c.mu.Unlock()
			return
		}

		key := c.ready[0]
		p, ok := c.pending[key]
		if !ok {
			c.ready = c.ready[1:]
			c.mu.Unlock()
			continue
		}

		if !c.budget.take(c.size(p.state)) {
			c.mu.Unlock()
			return
		}

		c.ready = c.ready[1:]
		delete(c.pending, key)
		c.mu.Unlock()

		c.publish(p.ctx, key, p.state)
	}
}

// runBudget refills budget on a ticker and retries ready after each
// refill, for the life of ctx; a no-op for a coalescer with no
// budget. Ingest.Run starts this for messageUpdates alone.
func (c *coalescer[T]) runBudget(ctx context.Context) {
	if c.budget == nil {
		return
	}

	ticker := time.NewTicker(budgetRefillInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.budget.tick()
			c.drain()
		}
	}
}

// cancel drops key's coalesced event, mid-window or budget-queued,
// without publishing it, so a deleted subject can never be resurrected.
func (c *coalescer[T]) cancel(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	p, ok := c.pending[key]
	if !ok {
		return
	}

	if p.timer != nil {
		p.timer.Stop()
	}
	delete(c.pending, key)
}

// stop drops every pending or budget-queued event without publishing
// it, for shutdown.
func (c *coalescer[T]) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key, p := range c.pending {
		if p.timer != nil {
			p.timer.Stop()
		}
		delete(c.pending, key)
	}
	c.ready = nil
}

// wait blocks until every flush already in flight has finished.
// drain's own publishes need no separate wait: Ingest.Run joins
// runBudget's goroutine directly.
func (c *coalescer[T]) wait() {
	c.wg.Wait()
}

// runMessageUpdateBudget starts messageUpdates' budget-refill loop for
// the life of ctx; Run joins the returned WaitGroup before returning.
func (in *Ingest) runMessageUpdateBudget(ctx context.Context) *sync.WaitGroup {
	var wg sync.WaitGroup
	wg.Go(func() { in.messageUpdates.runBudget(ctx) })
	return &wg
}

// scheduleMessageUpdate coalesces a message.updated event for msg: a
// reaction or poll update repeating for the same id just replaces the
// state this will publish. msg may also wait on updateByteBudget once
// other messages have spent it, but is never dropped. Call it in
// place of events.publish once a caller confirms msg's state changed.
func (in *Ingest) scheduleMessageUpdate(ctx context.Context, msg domain.Message) {
	in.messageUpdates.schedule(ctx, msg.ID, msg)
}

// messageUpdateSize is messageUpdates' size function. EncodedSize only
// errors if domain.Message stops holding plain JSON-safe values, so
// an error costs the full budget share rather than nothing.
func messageUpdateSize(msg domain.Message) int {
	n, err := domain.EncodedSize(msg)
	if err != nil {
		return domain.MaxMessageEventBytes
	}

	return n
}

// cancelMessageUpdate drops id's coalesced update, if any, without
// publishing it: Deleted calls this before publishing a removal, so a
// pending reaction or poll update can never reach the UI for a message
// it has already been told is gone.
func (in *Ingest) cancelMessageUpdate(id string) {
	in.messageUpdates.cancel(id)
}

// scheduleConversationUpdate coalesces a conversation.updated event
// for conversationID: SenderName calls this once per conversation a
// sender's corrected name touches, rather than publishing each one
// uncoalesced. flush re-reads the conversation from the store, so a
// conversation deleted while its own update was still pending simply
// finds nothing to publish (see events.publishConversation) - no
// explicit cancellation is needed the way a message update needs it,
// since that one carries the message's state itself rather than
// re-reading it at flush time.
func (in *Ingest) scheduleConversationUpdate(ctx context.Context, conversationID string) {
	in.conversationUpdates.schedule(ctx, conversationID, struct{}{})
}
