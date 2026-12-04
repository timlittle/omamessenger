package app

// coalesce.go coalesces message.updated events per message id, so a
// reaction toggle or a poll vote - either able to repeat far faster
// than the UI needs to see it, on a message that can already near the
// UI's own size caps - publishes at most one event per id per window,
// carrying the latest state, instead of one per toggle (see
// docs/decisions.md).

import (
	"context"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// coalesceWindow bounds how often a message.updated event is sent for
// the same message id.
const coalesceWindow = 250 * time.Millisecond

// pendingMessageUpdate is one message's coalesced message.updated
// event, waiting out coalesceWindow with msg holding whatever the most
// recent call to scheduleMessageUpdate reported.
type pendingMessageUpdate struct {
	timer *time.Timer
	msg   domain.Message
}

// scheduleMessageUpdate coalesces a message.updated event for msg: a
// reaction or poll update that arrives again for the same message id
// before coalesceWindow has passed just replaces the state this will
// publish and restarts the wait (trailing edge), rather than sending a
// fresh event for every call. Call it in place of events.publish once
// a caller has confirmed msg's own stored state actually changed. The
// event is published up to coalesceWindow after this call returns, by
// which point ctx's own request may be done, so flushMessageUpdate
// gets context.WithoutCancel(ctx): the same ctx's values, carried
// through the one call chain this package's context.md rule asks for
// (never stored in a struct, only passed and captured by the pending
// timer's closure), but never cancelled early by a caller that has
// long since moved on.
func (in *Ingest) scheduleMessageUpdate(ctx context.Context, msg domain.Message) {
	in.mu.Lock()
	defer in.mu.Unlock()

	if p, ok := in.pendingUpdates[msg.ID]; ok {
		p.msg = msg
		p.timer.Reset(coalesceWindow)
		return
	}

	if in.pendingUpdates == nil {
		in.pendingUpdates = map[string]*pendingMessageUpdate{}
	}

	flushCtx := context.WithoutCancel(ctx)
	p := &pendingMessageUpdate{msg: msg}
	p.timer = time.AfterFunc(coalesceWindow, func() { in.flushMessageUpdate(flushCtx, msg.ID) })
	in.pendingUpdates[msg.ID] = p
}

// flushMessageUpdate publishes id's coalesced update once
// coalesceWindow has passed, with whatever state was most recently
// scheduled for it. It does nothing if cancelMessageUpdate already
// removed the pending entry - the message was deleted while this
// update was still waiting.
func (in *Ingest) flushMessageUpdate(ctx context.Context, id string) {
	in.flushes.Add(1)
	defer in.flushes.Done()

	in.mu.Lock()
	p, ok := in.pendingUpdates[id]
	if ok {
		delete(in.pendingUpdates, id)
	}
	in.mu.Unlock()

	if !ok {
		return
	}

	in.events.publish(ctx, EventMessageUpdated, p.msg)
}

// cancelMessageUpdate drops id's coalesced update, if any, without
// publishing it: Deleted calls this before publishing a removal, so a
// pending reaction or poll update can never reach the UI for a message
// it has already been told is gone.
func (in *Ingest) cancelMessageUpdate(id string) {
	in.mu.Lock()
	defer in.mu.Unlock()

	p, ok := in.pendingUpdates[id]
	if !ok {
		return
	}

	p.timer.Stop()
	delete(in.pendingUpdates, id)
}

// stopPendingMessageUpdates stops every still-pending coalesced update's
// timer without publishing it, for Run to call while already holding
// in.mu during shutdown: a message.updated still waiting out its window
// when the helper stops must never fire afterwards.
func (in *Ingest) stopPendingMessageUpdates() {
	for id, p := range in.pendingUpdates {
		p.timer.Stop()
		delete(in.pendingUpdates, id)
	}
}
