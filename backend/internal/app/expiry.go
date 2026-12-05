package app

// expiry.go removes a disappearing message locally when its timer runs
// out. The service is never asked: the sender's timer handles its end.

import (
	"context"
	"time"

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

// newExpirySweeper prepares the sweeper, publishing its removals and
// conversation updates through mb's shared queue and coalescer, the
// same ones Ingest uses (see New). Call run once, from its own
// goroutine, to start it.
func newExpirySweeper(d Deps, events *events, mb *messageBudget) *expirySweeper {
	return &expirySweeper{store: d.Store, events: events, outgoing: d.Outgoing, cache: d.Cache, logger: d.Logger, queue: mb.queue, conversationUpdates: mb.conversationUpdates, changed: newWakeable()}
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

// expirySweepBatch bounds how many due messages one pass of sweepDue
// removes before asking the store for the next batch, so a huge
// backlog of expired messages, however it got that way, is swept in
// bounded steps rather than one unbounded query and decode of every
// pending row's media at once (see docs/decisions.md).
const expirySweepBatch = 500

// sweepDue removes every message due now, then reports when the next
// one, if any, falls due so run knows how long to wait. It asks the
// store only for the ids due right now, in batches of at most
// expirySweepBatch, never the whole pending list: a sender fully
// controls a message's own disappearing period, so thousands of rows
// can be pending, most of them due far in the future. Every distinct
// conversation touched schedules at most one coalesced conversation
// update for this sweep (see conversationUpdates), rather than one per
// expired message: the sender's own timers can bring thousands due
// together, in one conversation, in the same sweep.
func (e *expirySweeper) sweepDue(ctx context.Context) (next time.Time, ok bool, err error) {
	before := e.events.unreadTotal(ctx)
	touched := map[string]bool{}

	for {
		ids, err := e.store.DueExpiryIDs(ctx, time.Now().UnixMilli(), expirySweepBatch)
		if err != nil {
			return time.Time{}, false, err
		}
		if len(ids) == 0 {
			break
		}

		for _, conv := range e.sweepBatch(ctx, ids) {
			touched[conv] = true
		}
		if len(ids) < expirySweepBatch {
			break // fewer than a full batch means nothing more is due right now
		}
	}

	for conv := range touched {
		e.conversationUpdates.schedule(ctx, conv, before)
	}

	return e.store.NextExpiry(ctx)
}

// sweepBatch removes the due messages named by ids and publishes each
// removal, the same as a user's own delete, dropping its outgoing or
// downloaded media too if it still has any. It reports which
// conversations it touched, for sweepDue to schedule once each rather
// than once per message.
func (e *expirySweeper) sweepBatch(ctx context.Context, ids []string) []string {
	deleted, err := e.store.DeleteMessagesByID(ctx, ids)
	if err != nil {
		e.logger.Printf("expiry: remove %d messages failed: %v", len(ids), err)
		return nil
	}

	touched := make([]string, 0, len(deleted))
	for _, d := range deleted {
		data := MessageRemoved{ConversationID: d.ConversationID, MessageID: d.ID}
		e.queue.enqueue(ctx, data.MessageID, messageRemovedSize(data), func(ctx context.Context) {
			e.events.publish(ctx, EventMessageRemoved, data)
		})
		removeAttachment(ctx, e.outgoing, e.logger, d)
		removeIncomingMedia(ctx, e.cache, e.logger, d)
		touched = append(touched, d.ConversationID)
	}

	return touched
}
