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

// maxMessageUpdateWait bounds how long repeated resets of
// coalesceWindow can hold a message.updated event back: a sender
// reacting (or a service repeating a receipt) faster than every
// window is still told about at least this often, so the UI never
// stops fetching a row it believes is still mid-update.
const maxMessageUpdateWait = time.Second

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
// order it was queued. id is the message it concerns, so contains can
// tell messageUpdates whether that message's own added event has
// published yet.
type messageQueueItem struct {
	id      string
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

	mu      sync.Mutex
	items   []*messageQueueItem
	stopped bool
	wg      sync.WaitGroup
}

// newMessageQueue returns an empty messageQueue spending from budget.
func newMessageQueue(budget *rateBudget) *messageQueue {
	return &messageQueue{budget: budget}
}

// messageBudget bundles the shared rate budget, FIFO queue and
// conversation-update coalescer Ingest and the expiry sweeper both
// publish events through: both can change many stored messages, in
// many conversations, at once with no user action behind it, so
// neither may flood the UI on its own (see docs/decisions.md).
type messageBudget struct {
	rate                *rateBudget
	queue               *messageQueue
	conversationUpdates *coalescer[int]
}

// newMessageBudget returns a fresh messageBudget, starting full, with
// its conversationUpdates coalescer publishing through events.
func newMessageBudget(events *events) *messageBudget {
	rate := newRateBudget(updateByteBudget, messageEventBurst, budgetRefillInterval)
	conversationUpdates := newCoalescer(coalesceWindow, func(ctx context.Context, id string, unreadBefore int) {
		events.conversationChanged(ctx, id, unreadBefore)
	})

	return &messageBudget{rate: rate, queue: newMessageQueue(rate), conversationUpdates: conversationUpdates}
}

// enqueue appends one event for id to the queue's tail, carrying size
// as its cost against budget, and tries to drain right away: an event
// that fits the budget on arrival - the common case for ordinary-sized
// traffic - publishes before enqueue returns rather than waiting for
// the next refill tick. ctx is stored via context.WithoutCancel so a
// caller that has moved on cannot cancel a still-queued publish.
func (q *messageQueue) enqueue(ctx context.Context, id string, size int, publish func(ctx context.Context)) {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	q.items = append(q.items, &messageQueueItem{id: id, ctx: context.WithoutCancel(ctx), size: size, publish: publish})
	q.mu.Unlock()

	q.drain()
}

// contains reports whether id still has an event waiting in the
// queue: messageUpdates checks this before publishing an update for a
// message whose own message.added might still be queued here, so an
// update can never reach the UI before the message it belongs to does
// (see docs/decisions.md).
func (q *messageQueue) contains(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	for _, item := range q.items {
		if item.id == id {
			return true
		}
	}

	return false
}

// drain publishes items oldest first while the budget allows, stopping
// at the first one it cannot yet afford: that item keeps its place at
// the head, so a later, smaller item can never overtake it. Called by
// enqueue and after every budget refill.
func (q *messageQueue) drain() {
	for {
		q.mu.Lock()

		if q.stopped || len(q.items) == 0 {
			q.mu.Unlock()
			return
		}

		item := q.items[0]
		if !q.budget.take(item.size) {
			q.mu.Unlock()
			return
		}

		q.items = q.items[1:]
		// Add before unlocking, so stop and wait can never miss a
		// publish that started after them.
		q.wg.Add(1)
		q.mu.Unlock()

		item.publish(item.ctx)
		q.wg.Done()
	}
}

// stop drops every item still queued without publishing it, and any
// enqueued afterwards, for shutdown: the UI connection is going away
// too, so there is nothing left to deliver it to.
func (q *messageQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.stopped = true
	q.items = nil
}

// wait blocks until every publish already in flight has finished.
func (q *messageQueue) wait() {
	q.wg.Wait()
}

// coalescedUpdate is one key's coalesced event. timer is nil once its
// debounce window has elapsed, and deadline is nil once its maximum
// wait has (see coalescer.maxWait), either meaning only a budget or a
// block, if any, still holds it back. flushed is set the first time
// either timer fires, so the other firing later - or an identical
// race between the two - can never run flush's own logic twice for
// the same generation of a key.
type coalescedUpdate[T any] struct {
	timer    *time.Timer
	deadline *time.Timer
	flushed  bool
	ctx      context.Context
	state    T
}

// coalescer debounces a per-key event (trailing edge). budget and size
// are set only when total publishing cost must also be capped across
// every key (messageUpdates, not conversationUpdates - see
// docs/decisions.md for why). maxWait and blocked are set only for
// messageUpdates too (see newBudgetedCoalescer): maxWait bounds how
// long repeated resets can hold a key back, and blocked lets it defer
// to messageQueue's own ordering guarantee (see docs/decisions.md).
// ready holds keys past their window but still waiting on budget or a
// block, oldest first; a cancelled or stopped key left in ready is
// simply skipped when drain reaches it.
type coalescer[T any] struct {
	window  time.Duration
	publish func(ctx context.Context, key string, state T)
	budget  *rateBudget
	size    func(T) int
	maxWait time.Duration
	blocked func(key string) bool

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

// budgetedCoalescerConfig bundles newBudgetedCoalescer's settings
// beyond window and publish, to keep its own argument count within
// the project's limit. maxWait forces a flush attempt at least that
// long after a key's first pending change, even if resets keep
// extending its window; blocked, when it reports true for key, holds
// it back the same way an unaffordable budget does - messageUpdates
// uses this to wait for its own message's added event (see
// messageQueue.contains) so an update can never reach the UI first.
type budgetedCoalescerConfig[T any] struct {
	maxWait time.Duration
	budget  *rateBudget
	blocked func(key string) bool
	size    func(T) int
}

// newBudgetedCoalescer is newCoalescer plus a shared rateBudget: a key
// that cannot afford to publish once its window elapses waits in a
// FIFO queue instead, retried as the budget refills (see
// Ingest.runEventBudget).
func newBudgetedCoalescer[T any](window time.Duration, cfg budgetedCoalescerConfig[T], publish func(ctx context.Context, key string, state T)) *coalescer[T] {
	c := newCoalescer(window, publish)
	c.budget = cfg.budget
	c.size = cfg.size
	c.maxWait = cfg.maxWait
	c.blocked = cfg.blocked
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
	p.timer = time.AfterFunc(c.window, func() { c.flush(key, p) })
	if c.maxWait > 0 {
		p.deadline = time.AfterFunc(c.maxWait, func() { c.flush(key, p) })
	}
	c.pending[key] = p
}

// flush runs once key's window has elapsed, or its maxWait deadline
// has, whichever comes first; p is the exact generation schedule
// armed it, so a stale timer belonging to a key already published and
// re-scheduled since can never flush the wrong one. With a budget or
// a block, it tries to spend the update's size, or clear the block,
// failing which it joins ready rather than publishing or being
// dropped. wg is counted here, not in schedule, so a timer stop can
// never race its own firing goroutine.
func (c *coalescer[T]) flush(key string, p *coalescedUpdate[T]) {
	c.wg.Add(1)
	defer c.wg.Done()

	c.mu.Lock()
	cur, ok := c.pending[key]
	if !ok || cur != p || p.flushed {
		c.mu.Unlock()
		return
	}
	p.flushed = true
	stopPendingTimers(p)

	if c.blocked != nil && c.blocked(key) {
		c.ready = append(c.ready, key)
		c.mu.Unlock()
		return
	}

	if c.budget == nil || c.budget.take(c.size(p.state)) {
		delete(c.pending, key)
		c.mu.Unlock()
		c.publish(p.ctx, key, p.state)
		return
	}

	c.ready = append(c.ready, key)
	c.mu.Unlock()
}

// stopPendingTimers stops both of p's timers, if still running, so a
// generation already flushed can never fire again for the same key.
func stopPendingTimers[T any](p *coalescedUpdate[T]) {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.deadline != nil {
		p.deadline.Stop()
		p.deadline = nil
	}
}

// drain publishes ready's keys, oldest first, while the budget allows
// and none is still blocked (see coalescer.blocked): one that cannot
// yet proceed keeps its place, so nothing overtakes it. Called by
// Ingest.runEventBudget after every refill.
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

		if c.blocked != nil && c.blocked(key) {
			c.mu.Unlock()
			return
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

	stopPendingTimers(p)
	delete(c.pending, key)
}

// stop drops every pending or budget-queued event without publishing
// it, for shutdown.
func (c *coalescer[T]) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key, p := range c.pending {
		stopPendingTimers(p)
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
// are each holding back. Which one drains first alternates every
// tick, so a sustained stream of added or removed events can never
// claim the whole budget forever and starve message.updated
// indefinitely: messageUpdates' own blocked check (see
// coalescer.blocked) is what actually keeps ordering correct - an
// update for a message whose own added event is still queued stays
// queued itself regardless of which one goes first - so alternating
// costs nothing but a little latency on the loser's own turn (see
// docs/decisions.md). Run joins the returned WaitGroup before
// returning.
func (in *Ingest) runEventBudget(ctx context.Context, budget *rateBudget) *sync.WaitGroup {
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(budgetRefillInterval)
		defer ticker.Stop()

		updatesFirst := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				budget.tick()
				if updatesFirst {
					in.messageUpdates.drain()
					in.messageQueue.drain()
				} else {
					in.messageQueue.drain()
					in.messageUpdates.drain()
				}
				updatesFirst = !updatesFirst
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

// scheduleConversationUpdate coalesces a conversation.updated event,
// and a trailing unread.changed if the total ends up different by the
// time it flushes, for conversationID: SenderName calls this once per
// conversation a sender's corrected name touches, and Conversation
// once per real change, rather than publishing each one uncoalesced.
// Neither ever moves the unread total itself, so the current total is
// a safe baseline; Deleted schedules the same coalescer directly with
// the total from before its own delete, since that one does move it.
// flush re-reads the conversation from the store, so a conversation
// deleted while its own update was still pending simply finds nothing
// to publish (see events.conversationChanged) - no explicit
// cancellation is needed the way a message update needs it, since
// that one carries the message's state itself rather than re-reading
// it at flush time.
func (in *Ingest) scheduleConversationUpdate(ctx context.Context, conversationID string) {
	in.conversationUpdates.schedule(ctx, conversationID, in.events.unreadTotal(ctx))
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
	in.messageQueue.enqueue(ctx, m.ID, messageUpdateSize(m), func(ctx context.Context) {
		in.events.publish(ctx, EventMessageAdded, m)
	})
	in.messageQueue.enqueue(ctx, "", conversationEventSize(conv), func(ctx context.Context) {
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
	in.messageQueue.enqueue(ctx, data.MessageID, messageRemovedSize(data), func(ctx context.Context) {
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
