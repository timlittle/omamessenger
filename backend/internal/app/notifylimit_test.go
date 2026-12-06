// notifylimit_test.go is an internal test rather than a black-box one:
// it drives notificationLimiter and soundLimiter directly, with
// synctest's fake clock, since Ingest's own public API has no way to
// assert the exact number of notifications a timed burst produces
// without a real multi-second sleep.
package app

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestNotificationLimiter_CollapsesABurstPerConversation checks that a
// flood of arrivals in one conversation, inside perConversationWindow,
// shows only the first; the next one past the window shows again.
func TestNotificationLimiter_CollapsesABurstPerConversation(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		l := newNotificationLimiter()

		if got := l.allow("chat-1"); got != allowNormal {
			t.Fatalf("first allow() = %v, want allowNormal", got)
		}
		for range 999 {
			if got := l.allow("chat-1"); got != allowNone {
				t.Fatalf("allow() inside the window = %v, want allowNone", got)
			}
		}

		time.Sleep(perConversationWindow)
		synctest.Wait()

		if got := l.allow("chat-1"); got != allowNormal {
			t.Errorf("allow() after the window = %v, want allowNormal", got)
		}
	})
}

// TestNotificationLimiter_DifferentConversationsEachNotifyPromptly
// checks that several conversations' own first arrivals are never
// held back by another conversation's window.
func TestNotificationLimiter_DifferentConversationsEachNotifyPromptly(t *testing.T) {
	t.Parallel()

	l := newNotificationLimiter()
	for _, id := range []string{"chat-1", "chat-2", "chat-3"} {
		if got := l.allow(id); got != allowNormal {
			t.Errorf("allow(%q) = %v, want allowNormal", id, got)
		}
	}
}

// TestNotificationLimiter_GlobalBudgetSummarizesTheOverflow checks
// that once globalBudget distinct conversations have each notified
// inside globalWindow, the next one gets a single summary rather than
// its own notification, and every one after that in the same window
// is held back entirely rather than repeating the summary.
func TestNotificationLimiter_GlobalBudgetSummarizesTheOverflow(t *testing.T) {
	t.Parallel()

	l := newNotificationLimiter()
	for i := range globalBudget {
		id := string(rune('a' + i))
		if got := l.allow(id); got != allowNormal {
			t.Fatalf("allow(%q) = %v, want allowNormal", id, got)
		}
	}

	if got := l.allow("overflow-1"); got != allowSummary {
		t.Errorf("allow(overflow-1) = %v, want allowSummary", got)
	}
	if got := l.allow("overflow-2"); got != allowNone {
		t.Errorf("allow(overflow-2) = %v, want allowNone, not a second summary", got)
	}
}

// TestNotificationLimiter_GlobalBudgetResetsNextWindow checks that the
// global budget and its summary both reset once globalWindow passes,
// so a new burst is judged on its own.
func TestNotificationLimiter_GlobalBudgetResetsNextWindow(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		l := newNotificationLimiter()
		for i := range globalBudget {
			l.allow(string(rune('a' + i)))
		}
		l.allow("overflow") // consumes the one summary for this window

		time.Sleep(globalWindow)
		synctest.Wait()

		if got := l.allow("fresh"); got != allowNormal {
			t.Errorf("allow() in a new window = %v, want allowNormal", got)
		}
	})
}

// TestSoundLimiter_CollapsesABurst checks that a flood of arrivals
// inside soundWindow plays the sound once, and that the next one past
// the window plays it again.
func TestSoundLimiter_CollapsesABurst(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		l := &soundLimiter{}

		if !l.allow() {
			t.Fatal("first allow() = false, want true")
		}
		for range 999 {
			if l.allow() {
				t.Fatal("allow() inside the window = true, want false")
			}
		}

		time.Sleep(soundWindow)
		synctest.Wait()

		if !l.allow() {
			t.Error("allow() after the window = false, want true")
		}
	})
}
