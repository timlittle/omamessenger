package app

// expiry.go removes a disappearing message locally when its timer runs
// out. The service is never asked: the sender's timer handles its end.

import (
	"context"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

// expirySweeper removes every message whose disappearing timer has run
// out, as soon as it does.
type expirySweeper struct {
	store    *store.Store
	events   *events
	outgoing OutgoingMedia
	cache    MediaCache
	logger   Logger

	// queue carries every message.removed event this sweeper publishes,
	// against the same shared byte budget Ingest's own added and
	// removed events spend from: a restart with a large backlog of
	// expired messages, or many disappearing timers landing at once,
	// must pace through it too, not flood the UI all at once (see
	// docs/decisions.md).
	queue *messageQueue

	// conversationUpdates coalesces a conversation.updated event, and a
	// trailing unread.changed if the total moved, per conversation id:
	// the sender picks every message's expiry, so thousands can fall
	// due in the same conversation in one sweep, or after a restart,
	// and must cost at most one coalesced update each, the same as
	// Ingest.Deleted's own flood of single-message deletes (see
	// docs/decisions.md).
	conversationUpdates *coalescer[int]

	// changed wakes run's wait loop immediately, instead of leaving it
	// to its already-armed timer, whenever a message's expiry is newly
	// armed sooner than whatever it was already waiting for.
	changed wakeable
}

// newExpirySweeper prepares the sweeper, publishing its removals
// through mb's shared queue and its conversation updates through
// conversationUpdates, the same ones Ingest uses (see New). Call run
// once, from its own goroutine, to start it.
func newExpirySweeper(d Deps, events *events, mb *messageBudget, conversationUpdates *coalescer[int]) *expirySweeper {
	return &expirySweeper{store: d.Store, events: events, outgoing: d.Outgoing, cache: d.Cache, logger: d.Logger, queue: mb.queue, conversationUpdates: conversationUpdates, changed: newWakeable()}
}

// noticeArmed wakes the sweeper to recompute when it should next fire,
// after a message's expiry is armed or re-read from a restart.
func (e *expirySweeper) noticeArmed() {
	e.changed.wake()
}

// run removes every message that is due, then waits until the next one
// falls due, a change wakes it early, or ctx is cancelled. It returns
// once ctx is done, which is the only way it stops.
func (e *expirySweeper) run(ctx context.Context) {
	for {
		next, ok, err := e.sweepDue(ctx)
		if err != nil {
			return // the store is gone; the helper is shutting down
		}

		if !waitUntil(ctx, e.changed, next, ok) {
			return
		}
	}
}

// sweepDue removes every message due now, then reports when the next
// one, if any, falls due so run knows how long to wait. Every distinct
// conversation touched schedules at most one coalesced conversation
// update for this sweep (see conversationUpdates), rather than one per
// expired message: the sender's own timers can bring thousands due
// together, in one conversation, in the same sweep.
func (e *expirySweeper) sweepDue(ctx context.Context) (next time.Time, ok bool, err error) {
	pending, err := e.store.PendingExpiries(ctx)
	if err != nil {
		return time.Time{}, false, err
	}

	before := e.events.unreadTotal(ctx)
	touched := map[string]bool{}

	now := time.Now()
	for _, m := range pending {
		if time.UnixMilli(m.ExpiresAt).After(now) {
			break // PendingExpiries orders soonest due first
		}

		e.sweep(ctx, m)
		touched[m.ConversationID] = true
	}

	for conv := range touched {
		e.conversationUpdates.schedule(ctx, conv, before)
	}

	return e.nextDue(ctx)
}

// nextDue reports the soonest due time among every expiry still
// pending, after sweepDue's own removals.
func (e *expirySweeper) nextDue(ctx context.Context) (next time.Time, ok bool, err error) {
	pending, err := e.store.PendingExpiries(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	if len(pending) == 0 {
		return time.Time{}, false, nil
	}

	return time.UnixMilli(pending[0].ExpiresAt), true, nil
}

// sweep removes one due message and publishes its removal, the same
// as a user's own delete, dropping its outgoing attachment too if it
// still has one. Its conversation's new summary is scheduled by
// sweepDue, once per distinct conversation per sweep, not here.
func (e *expirySweeper) sweep(ctx context.Context, m domain.Message) {
	deleted, err := e.store.DeleteMessagesByID(ctx, []string{m.ID})
	if err != nil {
		e.logger.Printf("expiry: remove message %s failed: %v", m.ID, err)
		return
	}

	for _, d := range deleted {
		data := MessageRemoved{ConversationID: d.ConversationID, MessageID: d.ID}
		e.queue.enqueue(ctx, data.MessageID, messageRemovedSize(data), func(ctx context.Context) {
			e.events.publish(ctx, EventMessageRemoved, data)
		})
		removeAttachment(ctx, e.outgoing, e.logger, d)
		removeIncomingMedia(ctx, e.cache, e.logger, d)
	}
}
