package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestIncoming_ReportsReadToTheServiceWhenFocused reproduces messages
// piling up unread in a conversation the user is actively chatting in:
// marking it read locally is not enough, because the service's own
// unread count, synced back later through Unread, would otherwise still
// be non-zero and resurrect the badge. A burst of messages while focused
// must still produce only one MarkRead call to the service.
func TestIncoming_ReportsReadToTheServiceWhenFocused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "first"))
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-2", "second"))

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("unread = %d, want 0", got.Unread)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.dispatcher.read; !slices.Equal(got, []string{chat.ID}) {
			t.Errorf("read receipts = %v, want one report for %s", got, chat.ID)
		}
	})
}

// TestIncoming_ReportsHowManyWereUnreadToTheService confirms the
// conversation handed to the service's debounced MarkRead carries the
// number of messages this burst actually left unread for it to report,
// not a stale count from before any of them arrived: a service such as
// WhatsApp's connector needs that number to know how many of the
// conversation's newest messages to send a read receipt for.
func TestIncoming_ReportsHowManyWereUnreadToTheService(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "first"))
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-2", "second"))

		time.Sleep(time.Second)
		synctest.Wait()

		if len(f.dispatcher.readConv) != 1 || f.dispatcher.readConv[0].Unread != 2 {
			t.Fatalf("dispatcher saw %+v, want one call with Unread 2", f.dispatcher.readConv)
		}
	})
}

// TestIncoming_SkipsTheDebouncedReadReceiptWithReadReceiptsOff checks
// incognito read receipts on the debounced path, not just the direct
// Commands.MarkRead one: with the setting off, a burst of messages while
// focused still clears the local unread count but never reaches the
// dispatcher, even after the debounce window passes.
func TestIncoming_SkipsTheDebouncedReadReceiptWithReadReceiptsOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		f.commands.ApplySettings(app.Settings{ReadReceipts: false})
		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "first"))
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-2", "second"))

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("unread = %d, want 0 even with read receipts off", got.Unread)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if len(f.dispatcher.read) != 0 {
			t.Errorf("read receipts = %v, want none reaching the service", f.dispatcher.read)
		}
	})
}

// TestIncoming_NeverReportsReadWhenNotLookingAtIt checks the service is
// never told a conversation was read while the user is not looking at
// it, even after the debounce window a focused read would use has passed.
func TestIncoming_NeverReportsReadWhenNotLookingAtIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "first"))

		time.Sleep(time.Second)
		synctest.Wait()

		if len(f.dispatcher.read) != 0 {
			t.Errorf("read receipts = %v, want none", f.dispatcher.read)
		}
	})
}

// TestSetFocus_MarksABacklogReadWhenRegainingFocus reproduces a chat
// that already has unread messages from before the window had focus -
// the user alt-tabbed away, or the helper crashed and restarted -
// getting focused again. Incoming only catches a message that arrives
// after this moment; without this, whatever piled up earlier stays
// flagged unread until the user closes and reopens the conversation,
// even though they are looking right at it now.
func TestSetFocus_MarksABacklogReadWhenRegainingFocus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "while away"))
		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 1 {
			t.Fatalf("unread before focus = %d, want 1", got.Unread)
		}

		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("unread right after regaining focus = %d, want 0", got.Unread)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.dispatcher.read; !slices.Equal(got, []string{chat.ID}) {
			t.Errorf("read receipts = %v, want one report for %s", got, chat.ID)
		}
	})
}

// TestSetFocus_DoesNothingForAnAlreadyReadConversation checks SetFocus
// never nags the service with a read receipt for a conversation that had
// nothing unread, so a window merely regaining focus, or a chat merely
// being opened, does not spam a connector that has nothing to catch up on.
func TestSetFocus_DoesNothingForAnAlreadyReadConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if len(f.dispatcher.read) != 0 {
			t.Errorf("read receipts = %v, want none for an already-read conversation", f.dispatcher.read)
		}
	})
}

// TestUnread_ReMarksReadForTheOpenConversation reproduces the badge
// reappearing on a conversation the user is still looking at: Telegram's
// own count can report non-zero for it, for example because our read
// report is still in flight. That must not be shown, and the service
// should be told again rather than left out of step.
func TestUnread_ReMarksReadForTheOpenConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx := t.Context()
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		f.ingest.Unread(ctx, "wa", chat.RemoteID, 3)

		if got, _ := f.store.Conversation(ctx, chat.ID); got.Unread != 0 {
			t.Errorf("unread = %d, want 0", got.Unread)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if got := f.dispatcher.read; !slices.Equal(got, []string{chat.ID}) {
			t.Errorf("read receipts = %v, want one report for %s", got, chat.ID)
		}
	})
}

// TestIngestRun_CancellingTheRootContextCancelsAPendingFlush reproduces
// a debounced flush still in flight - talking to a slow service - right
// as the helper shuts down. Before Run existed, flushMarkRead ran on its
// own context.Background(), so a flush already dispatched to the
// service kept running for up to markReadTimeout regardless of
// shutdown, and nothing waited for it to finish either. With Run
// started, cancelling the root context must cancel that call's own
// context at once, and Run must not return until the call it cancelled
// has actually finished.
func TestIngestRun_CancellingTheRootContextCancelsAPendingFlush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)

		if err := f.commands.SetFocus(ctx, chat.ID, true); err != nil {
			t.Fatal(err)
		}

		entered := make(chan struct{})
		result := make(chan error, 1)
		f.dispatcher.onMarkRead = func(markCtx context.Context, _ domain.Conversation) error {
			close(entered)
			<-markCtx.Done()
			err := markCtx.Err()
			result <- err

			return err
		}

		runDone := make(chan struct{})
		go func() {
			f.ingest.Run(ctx)
			close(runDone)
		}()
		synctest.Wait()

		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "hello"))

		time.Sleep(time.Second) // past the debounce: flushMarkRead starts and calls MarkRead
		synctest.Wait()
		<-entered // MarkRead is now blocked inside the fake, holding its own ctx

		cancel() // the helper's root context is cancelled, as on shutdown
		synctest.Wait()

		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("the flush's own ctx error after cancelling the root context = %v, want context.Canceled", err)
			}
		default:
			t.Fatal("cancelling the root context did not cancel the pending flush's own context")
		}

		select {
		case <-runDone:
		default:
			t.Fatal("Run returned before the flush it cancelled had actually finished")
		}
	})
}

// TestIngestRun_StopsAPendingCoalescedUpdateOnShutdown confirms a
// reaction still waiting out coalesceWindow when the helper's root
// context is cancelled never publishes afterwards: Run must stop that
// timer the same way it stops a pending read-receipt flush.
func TestIngestRun_StopsAPendingCoalescedUpdateOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		chat := f.conversation(t, "chat", "Alex", domain.KindDirect)
		f.ingest.Incoming(ctx, "wa", chat.RemoteID, incoming("in-1", "hello"))
		f.published.take()

		runDone := make(chan struct{})
		go func() {
			f.ingest.Run(ctx)
			close(runDone)
		}()
		synctest.Wait()

		f.ingest.Reacted(ctx, "wa", chat.RemoteID, "in-1", []domain.Reaction{{Emoji: "👍", Count: 1}})
		cancel()
		synctest.Wait()

		select {
		case <-runDone:
		default:
			t.Fatal("Run did not return after the root context was cancelled")
		}

		time.Sleep(time.Second) // past coalesceWindow, had the timer not been stopped
		synctest.Wait()

		if got := f.published.take(); len(got) != 0 {
			t.Errorf("events = %v, want none: shutdown must stop a still-pending coalesced update", got)
		}
	})
}
