package app

// notifylimit.go rate-limits desktop notifications and their sound, so
// a flood of incoming messages - a backfill after being offline, or a
// hostile burst from one sender - can never open an unbounded number
// of D-Bus calls or sounds in a few seconds. The cost is paid by this
// account alone, not by whoever sent the messages (see docs/decisions.md).

import (
	"sync"
	"time"
)

// perConversationWindow is the shortest gap between two notifications
// for the same conversation: a burst inside it is held back, since
// the conversation's own unread count and message list already show
// what arrived.
const perConversationWindow = 5 * time.Second

// globalWindow and globalBudget bound notifications across every
// conversation together: once globalBudget have shown inside
// globalWindow, the next arrival gets one summary instead of its own
// notification, and the rest of the window is held back entirely.
const (
	globalWindow = time.Minute
	globalBudget = 10
)

// allowResult is what notificationLimiter decided for one arriving
// message.
type allowResult int

// The three outcomes allow can return: the message's own notification,
// a summary standing in for every one still inside the burst, or
// nothing at all.
const (
	allowNormal allowResult = iota
	allowSummary
	allowNone
)

// notificationLimiter decides whether an arriving message's
// notification should actually show: at most one per conversation per
// perConversationWindow, and at most globalBudget notifications (plus
// one summary) across every conversation per globalWindow.
type notificationLimiter struct {
	mu sync.Mutex

	lastPerConversation map[string]time.Time
	windowStart         time.Time
	windowCount         int
	summarized          bool // the one summary for the current global window has been shown
}

// newNotificationLimiter returns a notificationLimiter with no
// history, so every conversation's first notification shows.
func newNotificationLimiter() *notificationLimiter {
	return &notificationLimiter{lastPerConversation: map[string]time.Time{}}
}

// allow records conversationID's arriving notification and reports
// what to show for it.
func (l *notificationLimiter) allow(conversationID string) allowResult {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	if now.Sub(l.windowStart) >= globalWindow {
		l.windowStart = now
		l.windowCount = 0
		l.summarized = false
	}

	if last, ok := l.lastPerConversation[conversationID]; ok && now.Sub(last) < perConversationWindow {
		return allowNone
	}
	l.lastPerConversation[conversationID] = now

	if l.windowCount < globalBudget {
		l.windowCount++
		return allowNormal
	}
	if l.summarized {
		return allowNone
	}
	l.summarized = true

	return allowSummary
}

// soundWindow is the shortest gap between two notification sounds,
// across every conversation: a burst inside it plays the sound once.
const soundWindow = time.Second

// soundLimiter allows a notification sound to play at most once per
// soundWindow.
type soundLimiter struct {
	mu   sync.Mutex
	last time.Time
}

// allow reports whether a notification sound may play now, recording
// that decision so the next call within soundWindow is held back.
func (l *soundLimiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	if !l.last.IsZero() && now.Sub(l.last) < soundWindow {
		return false
	}
	l.last = now

	return true
}
