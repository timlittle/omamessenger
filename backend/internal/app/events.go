package app

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

// Event names sent to the UI.
const (
	EventAccountUpdated      = "account.updated"
	EventConversationUpdated = "conversation.updated"
	EventMessageAdded        = "message.added"
	EventMessageUpdated      = "message.updated"
	EventMessageRemoved      = "message.removed"
	EventUnreadChanged       = "unread.changed"
	EventTyping              = "typing"
	EventAccountRemoved      = "account.removed"
	EventAuthStep            = "auth.step"
	EventNotificationClicked = "notification.clicked"
	EventScheduledAdded      = "scheduledMessage.added"
	EventScheduledUpdated    = "scheduledMessage.updated"
	EventScheduledRemoved    = "scheduledMessage.removed"
	EventNotificationSound   = "notification.sound"
	EventAccountNotice       = "account.notice"
)

// ScheduledRemoved is the data of a scheduledMessage.removed event, naming the
// scheduled message (now gone) and its conversation.
type ScheduledRemoved struct {
	ConversationID string `json:"conversationId"`
	ScheduledID    string `json:"scheduledId"`
}

// UnreadChanged is the data of an unread.changed event. ByService is the
// unread total for each service that has any, so the bar tooltip can
// show WhatsApp and Telegram apart; it is empty, and omitted, once
// nothing anywhere is unread.
type UnreadChanged struct {
	Total     int            `json:"total"`
	ByService map[string]int `json:"byService,omitempty"`
}

// MessageRemoved is the data of a message.removed event.
type MessageRemoved struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
}

// Typing is the data of a typing event.
type Typing struct {
	ConversationID string `json:"conversationId"`
	Name           string `json:"name"`
	Active         bool   `json:"active"`
}

// AccountRemoved is the data of an account.removed event.
type AccountRemoved struct {
	AccountID string `json:"accountId"`
}

// AccountView is a domain.Account enriched with its connector's current
// attachment limit, used by account.updated and accounts.list alike.
type AccountView struct {
	domain.Account
	AttachmentLimit int64 `json:"attachmentLimit"`
}

// viewAccount wraps account with limiter's current attachment limit for it.
func viewAccount(limiter AttachmentLimiter, account domain.Account) AccountView {
	return AccountView{Account: account, AttachmentLimit: attachmentLimitFor(limiter, account.ID, domain.MediaFile)}
}

// NotificationSound is the data of a notification.sound event: a hint to the
// UI to decide whether to play a sound, sent only when a notification is
// already shown. It carries no sender name, text or file path.
type NotificationSound struct {
	ConversationID string `json:"conversationId"`
	Service        string `json:"service"`
	HasCustomSound bool   `json:"hasCustomSound"`
}

// AccountNotice is the data of an account.notice event: a safe, one-time
// heads-up shown in a toast about something the account's service cannot
// do right now (see docs/decisions.md).
type AccountNotice struct {
	AccountID string `json:"accountId"`
	Message   string `json:"message"`
}

// AuthStep is the data of an auth.step event: what an account's sign-in
// needs from the user next.
type AuthStep struct {
	AccountID    string `json:"accountId"`
	Kind         string `json:"kind"`
	QR           string `json:"qr,omitempty"`
	Hint         string `json:"hint,omitempty"`
	PasswordHint string `json:"passwordHint,omitempty"`
}

// NotificationClicked is the data of a notification.clicked event: the
// conversation a desktop notification carried, which clicking it should
// open.
type NotificationClicked struct {
	ConversationID string `json:"conversationId"`
}

// events publishes UI events, including the derived ones: a conversation's
// new summary and the unread total when it changes.
type events struct {
	store *store.Store
	out   Publisher

	// armed, once New wires it up, nudges the expiry sweeper to
	// recompute when it should next fire. Only noticeExpiryArmed calls
	// it, from the specific operations that can arm or change a
	// message's own expiry: waking on every unrelated event here would
	// cost the sweeper's own MIN query far more often than it ever
	// needs (see docs/decisions.md).
	armed func()
}

// publish sends one event.
func (e *events) publish(ctx context.Context, event string, data any) {
	e.out.Publish(ctx, event, data)
}

// noticeExpiryArmed wakes the expiry sweeper after a message's
// disappearing timer was newly armed, or a conversation's own period
// changed, so it can recompute when it should next fire instead of
// waiting for whatever it already was.
func (e *events) noticeExpiryArmed() {
	if e.armed != nil {
		e.armed()
	}
}

// unreadTotal returns the unread total, or 0 when it cannot be read; the
// next successful change corrects the badge.
func (e *events) unreadTotal(ctx context.Context) int {
	total, err := e.store.UnreadTotal(ctx)
	if err != nil {
		return 0
	}

	return total
}

// unreadChanged builds an unread.changed event's data for total, filling
// in the per-service breakdown or leaving it nil when it cannot be read;
// the next successful change corrects it.
func (e *events) unreadChanged(ctx context.Context, total int) UnreadChanged {
	byService, err := e.store.UnreadByService(ctx)
	if err != nil {
		return UnreadChanged{Total: total}
	}

	return UnreadChanged{Total: total, ByService: byService}
}

// conversationChanged publishes the conversation's current summary, then
// the unread total if it differs from before.
func (e *events) conversationChanged(ctx context.Context, id string, unreadBefore int) {
	conv, err := e.store.Conversation(ctx, id)
	if err != nil {
		return
	}

	e.publish(ctx, EventConversationUpdated, conv)

	if after := e.unreadTotal(ctx); after != unreadBefore {
		e.publish(ctx, EventUnreadChanged, e.unreadChanged(ctx, after))
	}
}

// publishConversation re-reads a conversation after a change to it and
// publishes its current summary, returning that summary so a caller that
// needs it, such as to hand it to a connector, does not have to read it
// again itself.
func (e *events) publishConversation(ctx context.Context, id string) (domain.Conversation, error) {
	conv, err := e.store.Conversation(ctx, id)
	if err != nil {
		return domain.Conversation{}, err
	}

	e.publish(ctx, EventConversationUpdated, conv)

	return conv, nil
}
