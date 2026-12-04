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

// coalescedUpdate is one key's coalesced event, waiting out a
// coalescer's window with state holding whatever the most recent call
// to schedule reported.
type coalescedUpdate[T any] struct {
	timer *time.Timer
	state T
}

// coalescer debounces a per-key event: a schedule call for a key
// already pending just replaces the state it will publish and
// restarts the wait (trailing edge), rather than firing a fresh event
// for every call. publish is given the latest state recorded for a
// key, window after the last schedule call for it.
type coalescer[T any] struct {
	window  time.Duration
	publish func(ctx context.Context, key string, state T)

	mu      sync.Mutex
	pending map[string]*coalescedUpdate[T]
	wg      sync.WaitGroup
}

// newCoalescer returns a coalescer that calls publish at most once per
// window for each key scheduled.
func newCoalescer[T any](window time.Duration, publish func(ctx context.Context, key string, state T)) *coalescer[T] {
	return &coalescer[T]{window: window, publish: publish}
}

// schedule coalesces an event for key, carrying state: a call for a
// key still waiting out window just replaces the state this will
// publish and restarts the wait, rather than sending a fresh event for
// every call. The event is published up to window after this call
// returns, by which point ctx's own request may be done, so flush gets
// context.WithoutCancel(ctx): the same ctx's values, carried through
// the one call chain context.md's rule asks for (never stored in a
// struct, only passed and captured by the pending timer's closure),
// but never cancelled early by a caller that has long since moved on.
func (c *coalescer[T]) schedule(ctx context.Context, key string, state T) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if p, ok := c.pending[key]; ok {
		p.state = state
		p.timer.Reset(c.window)
		return
	}

	if c.pending == nil {
		c.pending = map[string]*coalescedUpdate[T]{}
	}

	flushCtx := context.WithoutCancel(ctx)
	p := &coalescedUpdate[T]{state: state}
	p.timer = time.AfterFunc(c.window, func() { c.flush(flushCtx, key) })
	c.pending[key] = p
}

// flush publishes key's coalesced event once window has passed, with
// whatever state was most recently scheduled for it. It does nothing
// if cancel or stop already removed the pending entry - its own
// subject was deleted, or the helper is shutting down, while this
// update was still waiting. wg is counted from here, once the timer
// has actually fired, not from schedule: a timer stop can race its own
// firing goroutine, and counting any earlier would let the two double
// up the same decrement.
func (c *coalescer[T]) flush(ctx context.Context, key string) {
	c.wg.Add(1)
	defer c.wg.Done()

	c.mu.Lock()
	p, ok := c.pending[key]
	if ok {
		delete(c.pending, key)
	}
	c.mu.Unlock()

	if !ok {
		return
	}

	c.publish(ctx, key, p.state)
}

// cancel drops key's coalesced event, if any, without publishing it: a
// caller that is about to tell the UI the key's own subject is gone
// calls this first, so a pending update can never reach the UI
// afterwards and resurrect it.
func (c *coalescer[T]) cancel(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	p, ok := c.pending[key]
	if !ok {
		return
	}

	p.timer.Stop()
	delete(c.pending, key)
}

// stop stops every still-pending event's timer without publishing it,
// for shutdown: an event still waiting out its window when the helper
// stops must never fire afterwards.
func (c *coalescer[T]) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key, p := range c.pending {
		p.timer.Stop()
		delete(c.pending, key)
	}
}

// wait blocks until every flush already in flight - its timer fired
// and its goroutine is running - has finished, for shutdown to wait
// for before returning.
func (c *coalescer[T]) wait() {
	c.wg.Wait()
}

// scheduleMessageUpdate coalesces a message.updated event for msg: a
// reaction or poll update that arrives again for the same message id
// before coalesceWindow has passed just replaces the state this will
// publish, rather than sending a fresh event for every call. Call it
// in place of events.publish once a caller has confirmed msg's own
// stored state actually changed.
func (in *Ingest) scheduleMessageUpdate(ctx context.Context, msg domain.Message) {
	in.messageUpdates.schedule(ctx, msg.ID, msg)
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
