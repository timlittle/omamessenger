package app

// markread.go debounces telling a conversation's service it was read:
// a burst of arriving messages, or a backlog cleared on regaining
// focus, produces one MarkRead call rather than one per message.

import (
	"context"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// markReadDebounce delays telling a conversation's service it was read
// while the user keeps chatting, so a burst of arriving messages produces
// one MarkRead call instead of one per message.
const markReadDebounce = 500 * time.Millisecond

// markReadTimeout bounds the debounced MarkRead call, so a connector that
// never answers cannot leave the timer's goroutine running forever.
const markReadTimeout = 10 * time.Second

// scheduleMarkRead reports conv as read to its service after
// markReadDebounce, extending the wait if another message arrives first
// so a burst produces one call rather than one per message. unread adds
// to the count flushMarkRead finally reports: conv's own Unread field is
// stale by the time this runs, already cleared locally by the MarkRead
// call that precedes it, so accumulating here is the only way the
// service ends up told how many messages the whole burst actually left
// it to send a read receipt for.
func (in *Ingest) scheduleMarkRead(conv domain.Conversation, unread int) {
	in.mu.Lock()
	defer in.mu.Unlock()

	in.pendingConv = conv
	in.pendingUnread += unread
	if in.pendingRead != nil {
		in.pendingRead.Reset(markReadDebounce)
		return
	}

	in.pendingRead = time.AfterFunc(markReadDebounce, in.flushMarkRead)
}

// flushMarkRead sends the debounced MarkRead call for the most recently
// scheduled conversation, on its own context: nothing in whichever call
// triggered the schedule survives the wait, so it starts from
// context.Background() rather than reusing a request's own context.
// Run's shutdown channel is watched alongside markReadTimeout, so a
// flush in flight when the helper shuts down cancels its call at once
// instead of running for up to markReadTimeout past shutdown. With read
// receipts off, the local clear this debounce followed already stands
// on its own, so the service is never told; see Settings.ReadReceipts.
func (in *Ingest) flushMarkRead() {
	in.flushes.Add(1)
	defer in.flushes.Done()

	in.mu.Lock()
	conv := in.pendingConv
	conv.Unread = in.pendingUnread
	in.pendingRead = nil
	in.pendingUnread = 0
	shutdown := in.shutdown
	in.mu.Unlock()

	settings, _, _ := in.ui.snapshot()
	if !settings.ReadReceipts {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), markReadTimeout)
	defer cancel()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-shutdown:
			cancel()
		case <-done:
		}
	}()

	_ = in.dispatcher.MarkRead(ctx, conv) // best effort; a later Unread sync corrects any miss
}
