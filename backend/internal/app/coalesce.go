package app

// coalesce.go coalesces an event per key, so a burst of updates for the
// same key - a reaction or poll vote repeating far faster than the UI
// needs to see it, or one sender's name change fanning out across every
// conversation whose newest message is theirs - publishes at most one
// event per key per window, carrying the latest state, instead of one
// per update (see docs/decisions.md). It also defines messageQueue, the
// ordered FIFO that message.added and message.removed (and the
// conversation.updated published alongside an added) flow through,
// sharing messageUpdates' own byte budget so a reconnect backlog or a
// history load cannot flood the UI either (see docs/decisions.md).

import (
	"context"
	"sync"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// coalesceWindow bounds how often a coalesced event is sent for the
// same key.
const coalesceWindow = 250 * time.Millisecond

// updateByteBudget caps messageUpdates' and messageQueue's combined
// publish bytes per second, since coalesceWindow alone only bounds one
// id at a time (see docs/decisions.md).
const updateByteBudget = 1 << 20 // 1 MiB/s

// messageEventBurst is the shared budget's starting size: larger than
// its own per-second refill rate, so ordinary traffic (small messages,
// or the first second of a reconnect) is never visibly delayed waiting
// for tokens that simply have not been earned yet.
const messageEventBurst = 2 << 20 // 2 MiB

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

// newRateBudget returns a rateBudget starting full at burst, so an
// initial burst up to that many bytes publishes at once; it then
// refills at bytesPerSecond.
func newRateBudget(bytesPerSecond, burst int, interval time.Duration) *rateBudget {
	return &rateBudget{
		tokens: burst,
		cap:    burst,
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

// messageQueueItem is one event waiting in a messageQueue, in the
// order it was queued.
type messageQueueItem struct {
	ctx     context.Context
	size    int
	publish func(ctx context.Context)
}

// messageQueue is a strict FIFO of events sharing one rateBudget: an
// item at the head that cannot afford to publish holds every item
// behind it, so nothing can ever jump ahead of it. Unlike coalescer,
// it never collapses or drops an item - message.added and
// message.removed must each reach the UI exactly once (see
// docs/decisions.md) - so it carries no per-key state at all, just
// insertion order.
type messageQueue struct {
	budget *rateBudget

	mu    sync.Mutex
	items []*messageQueueItem
	wg    sync.WaitGroup
}

// newMessageQueue returns an empty messageQueue spending from budget.
func newMessageQueue(budget *rateBudget) *messageQueue {
	return &messageQueue{budget: budget}
}

// messageBudget bundles the shared rate budget and FIFO queue Ingest
// and the expiry sweeper both publish message events through: both can
// change many stored messages at once with no user action behind it,
// so neither may flood the UI on its own (see docs/decisions.md).
type messageBudget struct {
	rate  *rateBudget
	queue *messageQueue
}

// newMessageBudget returns a fresh messageBudget, starting full.
func newMessageBudget() *messageBudget {
	rate := newRateBudget(updateByteBudget, messageEventBurst, budgetRefillInterval)
	return &messageBudget{rate: rate, queue: newMessageQueue(rate)}
}

// enqueue appends one event to the queue's tail, carrying size as its
// cost against budget, and tries to drain right away: an event that
// fits the budget on arrival - the common case for ordinary-sized
// traffic - publishes before enqueue returns rather than waiting for
// the next refill tick. ctx is stored via context.WithoutCancel so a
// caller that has moved on cannot cancel a still-queued publish.
func (q *messageQueue) enqueue(ctx context.Context, size int, publish func(ctx context.Context)) {
	q.mu.Lock()
	q.items = append(q.items, &messageQueueItem{ctx: context.WithoutCancel(ctx), size: size, publish: publish})
	q.mu.Unlock()

	q.drain()
}

// drain publishes items oldest first while the budget allows, stopping
// at the first one it cannot yet afford: that item keeps its place at
// the head, so a later, smaller item can never overtake it. Called by
// enqueue and after every budget refill.
func (q *messageQueue) drain() {
	for {
		q.mu.Lock()

		if len(q.items) == 0 {
			q.mu.Unlock()
			return
		}

		item := q.items[0]
		if !q.budget.take(item.size) {
			q.mu.Unlock()
			return
		}

		q.items = q.items[1:]
		q.mu.Unlock()

		q.wg.Add(1)
		item.publish(item.ctx)
		q.wg.Done()
	}
}

// stop drops every item still queued without publishing it, for
// shutdown: the UI connection is going away too, so there is nothing
// left to deliver it to.
func (q *messageQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.items = nil
}

// wait blocks until every publish already in flight has finished.
func (q *messageQueue) wait() {
	q.wg.Wait()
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
// FIFO queue instead, retried as the budget refills (see
// Ingest.runEventBudget).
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
// it. Called by Ingest.runEventBudget after every refill.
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
// runEventBudget's goroutine directly.
func (c *coalescer[T]) wait() {
	c.wg.Wait()
}

// runEventBudget refills the shared byte budget on a ticker, for the
// life of ctx, and retries whatever messageQueue and messageUpdates
// are each holding back. messageQueue drains first every tick: an
// added event is always queued no later than its own message's
// update (scheduleMessageUpdate is only ever called for a message
// already saved, which means its added event was already enqueued),
// so giving it first claim on a tight budget keeps it published at or
// before that update whenever both are waiting (see
// docs/decisions.md). Run joins the returned WaitGroup before
// returning.
func (in *Ingest) runEventBudget(ctx context.Context, budget *rateBudget) *sync.WaitGroup {
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(budgetRefillInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				budget.tick()
				in.messageQueue.drain()
				in.messageUpdates.drain()
			}
		}
	})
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

// queueAdded enqueues a message.added event for m, then the
// conversation.updated (and unread.changed, if it moved) that goes
// with it, both against the shared byte budget: Incoming and History
// call this in place of publishing either directly, so a backlog of
// large messages paces through the same budget messageUpdates already
// shares, rather than reaching the UI all at once (see
// docs/decisions.md). Queuing the pair as two items, in this order,
// keeps the conversation's own summary behind the message that
// changed it without having to re-read the conversation until the
// summary's own turn comes up.
func (in *Ingest) queueAdded(ctx context.Context, conv domain.Conversation, m domain.Message, unreadBefore int) {
	in.messageQueue.enqueue(ctx, messageUpdateSize(m), func(ctx context.Context) {
		in.events.publish(ctx, EventMessageAdded, m)
	})
	in.messageQueue.enqueue(ctx, conversationEventSize(conv), func(ctx context.Context) {
		in.events.conversationChanged(ctx, conv.ID, unreadBefore)
	})
}

// conversationEventSize estimates the shared budget's cost for the
// conversation.updated queueAdded sends: a conversation's own summary
// carries no message body, so this is only ever a rough, small
// estimate off the conversation as last read, not the freshly changed
// summary queueAdded's own closure re-reads and actually publishes.
func conversationEventSize(conv domain.Conversation) int {
	n, err := domain.EncodedSize(conv)
	if err != nil {
		return domain.MaxMessageEventBytes
	}

	return n
}

// queueRemoved enqueues a message.removed event against the shared
// budget, behind any added event for the same message still waiting
// in it, so a removal can never overtake - and so get told to the UI
// before - the add it is removing (see docs/decisions.md). Deleted
// calls this in place of publishing directly.
func (in *Ingest) queueRemoved(ctx context.Context, data MessageRemoved) {
	in.messageQueue.enqueue(ctx, messageRemovedSize(data), func(ctx context.Context) {
		in.events.publish(ctx, EventMessageRemoved, data)
	})
}

// messageRemovedSize is queueRemoved's size function: a MessageRemoved
// carries only two ids, so EncodedSize only errors if that ever stops
// holding plain JSON-safe values.
func messageRemovedSize(data MessageRemoved) int {
	n, err := domain.EncodedSize(data)
	if err != nil {
		return domain.MaxMessageEventBytes
	}

	return n
}
