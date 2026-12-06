package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app/policy"
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

// Ingest stores updates from connectors and publishes them to the UI.
// Updates for unknown accounts or conversations are dropped: a connector
// reports a conversation before its messages. Storage errors are dropped
// too, because a connector has no way to act on them; the next update
// brings the UI up to date. A refused conversation and a message
// dropped for a still-unknown conversation are both logged, deduped by
// dropLog so a busy or broken chat cannot flood the log with either.
type Ingest struct {
	store      *store.Store
	notifier   Notifier
	dispatcher Dispatcher
	outgoing   OutgoingMedia
	cache      MediaCache
	logger     Logger
	events     *events
	ui         *uiState
	retries    *retrier
	limiter    AttachmentLimiter

	mu            sync.Mutex
	pendingRead   *time.Timer
	pendingConv   domain.Conversation
	pendingUnread int

	// messageUpdates coalesces a message.updated event per message id
	// (see scheduleMessageUpdate) and messageQueue carries every
	// message.added and message.removed event, in order (see
	// queueAdded and queueRemoved); both spend from the same shared
	// rateBudget, so a burst spread over many large messages, however
	// it is made of added, updated or removed events, cannot flood the
	// UI's JSON.parse (see docs/decisions.md). conversationUpdates
	// coalesces a conversation.updated event, and a trailing
	// unread.changed if the total moved, per conversation id - for
	// SenderName's own fan-out, Conversation settling on a real change
	// and a flood of single-message Deleted calls in one conversation
	// alike; it carries no byte budget, since a conversation's own
	// summary is small. Its state is the unread total as it stood
	// right before whichever change is being scheduled, so a flush
	// publishes unread.changed only if that moved by the time it runs.
	messageUpdates      *coalescer[domain.Message]
	messageQueue        *messageQueue
	conversationUpdates *coalescer[int]

	// typing rate-limits a typing event per (conversation, sender): a
	// service can repeat or flood its own typing report far faster
	// than the UI needs to see it (see typing.go).
	typing *typingLimiter

	// notifyLimiter and soundLimiter bound how often a desktop
	// notification and its sound actually show, however often a
	// connector calls Incoming (see notifylimit.go).
	notifyLimiter *notificationLimiter
	soundLimiter  *soundLimiter

	// eventBudget is the rateBudget messageUpdates and messageQueue
	// both spend from; Run alone ticks it, through runEventBudget.
	eventBudget *rateBudget

	// shutdown is the helper's root context's Done channel, set once by
	// Run. A flush already in flight when the helper shuts down watches
	// it to cancel its own MarkRead call promptly, rather than running
	// to the end of markReadTimeout regardless; nil until Run has
	// started, which flushMarkRead treats as "nothing to watch for".
	shutdown <-chan struct{}

	// flushes tracks flushMarkRead calls in progress, so Run can wait
	// for them to actually finish before returning, rather than only
	// asking them to stop.
	flushes sync.WaitGroup

	// drops dedupes the "dropped conversation" and "dropped message"
	// log lines below, so a busy or broken chat logs each kind of drop
	// at most once per dropLogInterval rather than once per update.
	drops *dropLog
}

// Run ties the debounced read-receipt flush and the shared byte
// budget's refill loop to the helper's root context, so nothing it
// started keeps running past shutdown. Call it once, from its own
// goroutine, for the life of the helper.
func (in *Ingest) Run(ctx context.Context) {
	in.mu.Lock()
	in.shutdown = ctx.Done()
	in.mu.Unlock()

	budget := in.runEventBudget(ctx, in.eventBudget)

	<-ctx.Done()

	in.mu.Lock()
	if in.pendingRead != nil {
		in.pendingRead.Stop()
		in.pendingRead = nil
	}
	in.mu.Unlock()

	in.messageUpdates.stop()
	in.messageQueue.stop()
	in.conversationUpdates.stop()
	in.typing.stop()

	in.flushes.Wait()
	in.messageUpdates.wait()
	in.messageQueue.wait()
	in.conversationUpdates.wait()
	in.typing.wait()
	budget.Wait()
}

var (
	_ connector.Sink                      = (*Ingest)(nil)
	_ connector.SenderNamer               = (*Ingest)(nil)
	_ connector.PollUpdater               = (*Ingest)(nil)
	_ connector.RemoteIDUpgrader          = (*Ingest)(nil)
	_ connector.DisappearingTimerReporter = (*Ingest)(nil)
	_ connector.BlockReporter             = (*Ingest)(nil)
)

// AccountStatus records and publishes an account's connection state. A
// transition to connected also wakes the retry scheduler, so a message
// that failed while the account was offline is retried at once rather
// than waiting for its own backoff.
func (in *Ingest) AccountStatus(ctx context.Context, accountID, status, detail string) {
	account, err := in.store.SetAccountStatus(ctx, accountID, status, detail)
	if err != nil {
		return
	}

	in.events.publish(ctx, EventAccountUpdated, viewAccount(in.limiter, account))

	if status == domain.AccountConnected {
		in.retries.accountReconnected(accountID)
	}
}

// Contact records a contact. Name is sender-controlled - a service's
// own contact sync, not something this account typed - so it gets the
// same cap SanitizeIncoming gives a message's own SenderName (see
// domain.CapDisplayName).
func (in *Ingest) Contact(ctx context.Context, c domain.Contact) {
	c.Name = domain.CapDisplayName(c.Name)

	err := in.store.UpsertContact(ctx, c)
	if err != nil && errors.Is(err, store.ErrInvalidContact) {
		in.logDroppedContact(c.AccountID)
	}
	// Any other storage error is dropped too; see the Ingest comment above.
}

// logDroppedContact logs that a contact with an oversized remote id was
// dropped, named only by the account it belongs to (see privacy.md):
// never the remote id itself, which can be a phone number.
func (in *Ingest) logDroppedContact(accountID string) {
	if in.logger == nil || !in.drops.allow("contact:"+accountID) {
		return
	}

	in.logger.Printf("ingest: dropped contact (account=%s, reason=invalid)", accountID)
}

// Conversation records a conversation, publishing it only when its
// title, kind or member count actually changed (see
// store.EnsureConversation): the whatsapp and telegram connectors call
// this on every incoming message, known or not, so a busy or flooded
// chat must cost nothing once its conversation settles. Title is
// sender-controlled for a group (whoever last changed the group's own
// name), so it gets the same cap SanitizeIncoming gives a message's
// own SenderName. A real change is published through
// scheduleConversationUpdate, the same per-conversation coalescer
// SenderName's own fan-out uses, rather than at once: a title that
// keeps flapping must be paced the same way a reaction or vote is.
func (in *Ingest) Conversation(ctx context.Context, c domain.Conversation) {
	c.Title = domain.CapDisplayName(c.Title)

	conv, _, changed, err := in.store.EnsureConversation(ctx, c)
	if err != nil {
		if errors.Is(err, store.ErrInvalidConversation) {
			in.logDroppedConversation(c.Service)
		}
		return
	}

	if !changed {
		return
	}

	in.scheduleConversationUpdate(ctx, conv.ID)
}

// logDroppedConversation logs that a conversation the store refused
// was dropped, named only by its service (see privacy.md): its own
// remote id or title could be a phone number or a group's chosen name.
func (in *Ingest) logDroppedConversation(service string) {
	if in.logger == nil || !in.drops.allow("conversation:"+service) {
		return
	}

	in.logger.Printf("ingest: dropped conversation (service=%s, reason=invalid)", service)
}

// logDroppedUnknownConversation logs that a message for a conversation
// Ingest has not seen yet was dropped, named only by the account it
// belongs to (see privacy.md): the conversation's own remote id can be
// a phone number for a direct chat.
func (in *Ingest) logDroppedUnknownConversation(accountID string) {
	if in.logger == nil || !in.drops.allow("conversation unknown:"+accountID) {
		return
	}

	in.logger.Printf("ingest: dropped message (account=%s, reason=conversation unknown)", accountID)
}

// logDroppedDisappearingTimer logs that a disappearing-timer report
// outside domain.ValidDisappearingTimer's range was dropped, named
// only by the account it belongs to (see privacy.md): never the
// period itself, which a hostile report could have picked to encode
// something else.
func (in *Ingest) logDroppedDisappearingTimer(accountID string) {
	if in.logger == nil || !in.drops.allow("disappearing timer:"+accountID) {
		return
	}

	in.logger.Printf("ingest: dropped disappearing timer (account=%s, reason=out of range)", accountID)
}

// Incoming records a live message, counting it towards the conversation's
// unread total. If the user is looking at its conversation it is read at
// once, locally and, debounced, with the service, so a message read
// while chatting never leaves the service's own count non-zero to
// resurrect the badge later; otherwise it may notify.
func (in *Ingest) Incoming(ctx context.Context, accountID, conversationRemoteID string, m domain.Message) {
	conv, m, before, ok := in.save(ctx, accountID, conversationRemoteID, m, true)
	if !ok {
		return
	}

	arrival := in.arrival(conv, m)
	if policy.MarkReadOnArrival(arrival) {
		_, _ = in.store.MarkRead(ctx, conv.ID) // see the Ingest comment on dropped errors
		in.events.noticeExpiryArmed()          // MarkRead may have armed a read-triggered expiry
		in.scheduleMarkRead(conv, 1)
	}

	in.queueAdded(ctx, conv, m, before)

	if policy.ShouldNotify(arrival) {
		in.notify(ctx, conv, arrival)
	}
}

// notify shows a desktop notification for arrival, and publishes its
// sound, after notifyLimiter and soundLimiter have each had a say: a
// burst of qualifying messages must never open more D-Bus calls or
// sounds than those bound (see notifylimit.go).
func (in *Ingest) notify(ctx context.Context, conv domain.Conversation, arrival policy.Input) {
	switch in.notifyLimiter.allow(conv.ID) {
	case allowSummary:
		in.notifier.Notify("OmaMessenger", "More new messages", conv.ID)
	case allowNormal:
		in.notifier.Notify(policy.Notification(arrival))
	default:
		return
	}

	if !in.soundLimiter.allow() {
		return
	}
	in.events.publish(ctx, EventNotificationSound, NotificationSound{
		ConversationID: conv.ID, Service: conv.Service, HasCustomSound: conv.NotificationSound == "custom",
	})
}

// History records an earlier message: the first open of a conversation
// whose history was not yet paged locally, or scrolling further back in
// one already open. It never notifies, is never read on arrival, and
// never counts towards the unread total, which the service's own count
// (synced separately through Unread) already covers; otherwise a chat
// opened for the first time would have every backfilled message bump it,
// racing whatever marked it read at the same time.
func (in *Ingest) History(ctx context.Context, accountID, conversationRemoteID string, m domain.Message) {
	conv, m, before, ok := in.save(ctx, accountID, conversationRemoteID, m, false)
	if !ok {
		return
	}

	in.queueAdded(ctx, conv, m, before)
}

// logDroppedOversizedID logs that a message with an oversized remote or
// sender id was dropped, never the id itself (see privacy.md).
func (in *Ingest) logDroppedOversizedID() {
	if in.logger != nil {
		in.logger.Printf("ingest: dropped message (reason=oversized remote or sender id)")
	}
}

// Reacted updates a stored message's reaction chips after the service
// reports they changed on their own, without a full edit. It never
// notifies; the open conversation refreshes the message in place. A
// sender fully controls reactions the same way they control a
// message's own text, so the tally gets the same cap
// domain.SanitizeIncoming gives one arriving as part of a message (see
// its own comment there), and SetReactions only ever updates a message
// already known to the store, so a reaction to a fabricated id is
// silently dropped rather than stored under one that does not exist.
// A report that leaves the stored tally unchanged publishes nothing;
// one that does change it is coalesced (see scheduleMessageUpdate),
// since a toggle can repeat far faster than the UI needs to see it.
func (in *Ingest) Reacted(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, reactions []domain.Reaction) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	updated, found, changed, err := in.store.SetReactions(ctx, conv.ID, messageRemoteID, domain.CapReactions(reactions))
	if err != nil || !found || !changed {
		return
	}

	in.scheduleMessageUpdate(ctx, updated)
}

// Deleted removes stored messages, publishing a removal for each one at
// once through the paced messageQueue, plus the conversations they left
// changed and the unread total if it moved, coalesced per conversation
// id the same way SenderName's own fan-out is (see
// scheduleConversationUpdate): whatsapp and signal report a delete one
// message at a time, so a flood of them in one conversation must not
// cost one uncoalesced conversation.updated and unread.changed pair per
// message. It never notifies.
func (in *Ingest) Deleted(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string) {
	before := in.events.unreadTotal(ctx)

	deleted, err := in.store.DeleteMessages(ctx, accountID, conversationRemoteIDs, remoteIDs)
	if err != nil || len(deleted) == 0 {
		return
	}

	for _, m := range deleted {
		// A reaction or poll update already coalescing for this id must
		// never reach the UI after its own removal has: that would
		// resurrect a message the UI just dropped.
		in.cancelMessageUpdate(m.ID)
		in.queueRemoved(ctx, MessageRemoved{ConversationID: m.ConversationID, MessageID: m.ID})
	}

	for _, conv := range distinctConversations(deleted) {
		in.conversationUpdates.schedule(ctx, conv, before)
	}
}

// distinctConversations lists the conversation ids messages belonged to,
// each once, in first-seen order.
func distinctConversations(messages []domain.Message) []string {
	seen := map[string]bool{}
	ids := make([]string, 0, len(messages))
	for _, m := range messages {
		if seen[m.ConversationID] {
			continue
		}

		seen[m.ConversationID] = true
		ids = append(ids, m.ConversationID)
	}

	return ids
}

// Unread takes the service's unread count for a conversation, publishing
// it only when it changed. A non-zero count for the conversation the user
// is looking at right now is never shown: it means the service has not
// caught up with a read reported while its debounce was still pending, or
// a sync race, so it is marked read again, locally and with the service,
// rather than left to resurrect the badge. A service can report this
// count on every poll, so the publish is coalesced per conversation id
// (see scheduleConversationUpdate) the same as every other update a
// remote party can repeat faster than the UI needs to see it: unlike
// scheduleConversationUpdate's own helper, the baseline passed to the
// coalescer is the total from right before this call's own change, not
// one read fresh when the coalescer later flushes.
func (in *Ingest) Unread(ctx context.Context, accountID, conversationRemoteID string, count int) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	if count > 0 && in.looking(conv.ID) {
		before := in.events.unreadTotal(ctx)
		if changed, err := in.store.MarkRead(ctx, conv.ID); err == nil {
			in.events.noticeExpiryArmed() // MarkRead may have armed a read-triggered expiry
			if changed {
				in.conversationUpdates.schedule(ctx, conv.ID, before)
			}
		}
		in.scheduleMarkRead(conv, count)
		return
	}

	before := in.events.unreadTotal(ctx)
	if changed, err := in.store.SetUnread(ctx, conv.ID, count); err != nil || !changed {
		return
	}

	in.conversationUpdates.schedule(ctx, conv.ID, before)
}

// Organized records a conversation's pinned and archived state, from a
// dialog sync, publishing it only when it changed.
func (in *Ingest) Organized(ctx context.Context, accountID, conversationRemoteID string, pinned, archived bool) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	changed, err := in.store.SetOrganized(ctx, conv.ID, pinned, archived)
	if err != nil || !changed {
		return
	}

	if _, err := in.events.publishConversation(ctx, conv.ID); err != nil {
		return
	}
}

// DisappearingTimer records a chat's disappearing-message period,
// publishing it only when it changed, so a later Send can read it off
// the stored conversation. A period no real service's own timer
// options go anywhere near - negative, or absurdly large - is a
// corrupt or hostile report and is dropped rather than stored (see
// domain.ValidDisappearingTimer). A sender can still toggle a valid
// period back and forth faster than any "did it change" gate can
// catch, so the publish is coalesced per conversation id, the same as
// Conversation's own real changes (see scheduleConversationUpdate).
func (in *Ingest) DisappearingTimer(ctx context.Context, accountID, conversationRemoteID string, seconds int64) {
	if !domain.ValidDisappearingTimer(seconds) {
		in.logDroppedDisappearingTimer(accountID)
		return
	}

	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	changed, err := in.store.SetDisappearingTimer(ctx, conv.ID, seconds)
	if err != nil || !changed {
		return
	}

	in.events.noticeExpiryArmed() // a new period applies to whatever is sent next
	in.scheduleConversationUpdate(ctx, conv.ID)
}

// OutgoingStatus records the service's id for a sent message and
// publishes its delivery progress, coalesced (see scheduleMessageUpdate)
// since a service can repeat or race a receipt far faster than the UI
// needs to see it. Late or out-of-order receipts are ignored. Once
// delivery is confirmed (sent, delivered or read), the message will
// never be retried, so its outgoing attachment, if any, is dropped (see
// retireOutgoingAttachment).
func (in *Ingest) OutgoingStatus(ctx context.Context, localMessageID, remoteID, status string) {
	if remoteID != "" {
		_ = in.store.SetMessageRemoteID(ctx, localMessageID, remoteID) // see the Ingest comment on dropped errors
	}

	m, changed, err := in.store.UpdateMessageStatus(ctx, localMessageID, status)
	if err != nil || !changed {
		return
	}

	in.scheduleMessageUpdate(ctx, m)
	in.retireOutgoingAttachment(ctx, m)
}

// Typing publishes a typing indicator for a known conversation,
// through the shared typing rate limiter (see typing.go) keyed by the
// conversation and sender together, since one group can have several
// people typing at once. name is sender-controlled (a group member's
// own display name), so it gets the same cap SanitizeIncoming gives a
// message's own SenderName.
func (in *Ingest) Typing(ctx context.Context, accountID, conversationRemoteID, name string, active bool) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	in.typing.schedule(ctx, typingKey(conv.ID, domain.CapDisplayName(name)), active)
}

// SenderName corrects senderRemoteID's name on every message already
// stored under a different one, and re-publishes every conversation
// whose preview this changes, so a group whose preview still names its
// newest message's sender by a stale, generic label picks up a
// contact, push or business name that only resolved afterwards (see
// connector.SenderNamer). name is sender-controlled, so it gets the
// same cap SanitizeIncoming gives a message's own SenderName. One
// sender can be the newest message in many conversations at once, so
// each conversation.updated this produces is coalesced per
// conversation id (see scheduleConversationUpdate), rather than sent
// uncoalesced once per conversation for a single name change.
func (in *Ingest) SenderName(ctx context.Context, accountID, senderRemoteID, name string) {
	// "" is how a chat this connector could not resolve an id for is
	// keyed, and "self" is reserved for this account's own echoed
	// messages (see store.RefreshSenderName); neither is a real sender,
	// so renaming under either would relabel the user's own messages.
	if senderRemoteID == "" || senderRemoteID == "self" {
		return
	}

	changed, err := in.store.RefreshSenderName(ctx, accountID, senderRemoteID, domain.CapDisplayName(name))
	if err != nil {
		return
	}

	for _, id := range changed {
		in.scheduleConversationUpdate(ctx, id)
	}
}

// ConversationRemoteIDChanged upgrades a conversation from oldRemoteID
// to a connector's better-resolved newRemoteID, merging into an
// existing newRemoteID conversation if there is one. Does nothing when
// oldRemoteID is not known. A peer whose resolved id keeps changing -
// Telegram's access hash can rotate - can repeat this call faster than
// the UI needs to see it, so the publish is coalesced per conversation
// id, the same as every other update a remote party can repeat (see
// scheduleConversationUpdate).
func (in *Ingest) ConversationRemoteIDChanged(ctx context.Context, accountID, oldRemoteID, newRemoteID string) {
	conv, err := in.store.UpgradeConversationRemoteID(ctx, accountID, oldRemoteID, newRemoteID)
	if err != nil {
		if errors.Is(err, store.ErrInvalidConversation) {
			in.logDroppedRemoteIDUpgrade(accountID)
		}
		return
	}

	in.scheduleConversationUpdate(ctx, conv.ID)
}

// logDroppedRemoteIDUpgrade logs that a connector's resolved
// conversation remote id was too long to store, named only by the
// account it belongs to (see privacy.md): never the remote id itself.
func (in *Ingest) logDroppedRemoteIDUpgrade(accountID string) {
	if in.logger == nil || !in.drops.allow("remote id upgrade:"+accountID) {
		return
	}

	in.logger.Printf("ingest: dropped conversation remote id upgrade (account=%s, reason=invalid)", accountID)
}

// AuthStep publishes what an account's sign-in needs from the user.
func (in *Ingest) AuthStep(ctx context.Context, accountID string, step connector.AuthStep) {
	in.events.publish(ctx, EventAuthStep, AuthStep{AccountID: accountID, Kind: step.Kind, QR: step.QR, Hint: step.Hint, PasswordHint: step.PasswordHint})
}

// save stores a message in a known conversation, counting it towards the
// unread total only when countUnread is set. ok is false when the
// conversation is unknown, storing fails or the message is a duplicate.
// before is the unread total before the message was stored.
func (in *Ingest) save(ctx context.Context, accountID, remoteID string, m domain.Message, countUnread bool) (_ domain.Conversation, _ domain.Message, before int, ok bool) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, remoteID)
	if err != nil {
		in.logDroppedUnknownConversation(accountID)
		return conv, m, 0, false
	}

	if !domain.ValidMessageIDs(m) {
		in.logDroppedOversizedID()
		return conv, m, 0, false
	}

	m.ConversationID = conv.ID
	if m.Created == 0 {
		m.Created = time.Now().UnixMilli()
	}
	// A sender fully controls Text, Formatting, Mentions, Reactions and
	// Media; any one of them left unbounded could otherwise make the UI
	// lay out an unbounded amount of rich text, mentions, reactions or
	// poll options in one bubble (see domain.SanitizeIncoming,
	// ui/lib/Markdown.js and docs/decisions.md).
	m = domain.SanitizeIncoming(m)

	before = in.events.unreadTotal(ctx)
	add := in.store.AddMessage
	if !countUnread {
		add = in.store.AddHistoryMessage
	}
	m, inserted, err := add(ctx, m)
	ok = err == nil && inserted
	if ok && m.ExpiresAt > 0 {
		in.events.noticeExpiryArmed()
	}

	return conv, m, before, ok
}

// looking reports whether the user is focused on conversationID with the
// window active right now.
func (in *Ingest) looking(conversationID string) bool {
	_, focused, windowActive := in.ui.snapshot()

	return policy.MarkReadOnArrival(policy.Input{WindowActive: windowActive, Focused: focused == conversationID})
}

// Looked reports that the user just became focused on conv, with the
// window active: SetFocus calls this for every such moment, whether the
// user switched into conv, the window regained focus with conv already
// open, or the helper itself just restarted while the UI still considers
// conv open. Incoming and Unread only ever clear a message that arrives
// or syncs after the user is already looking; this clears whatever
// piled up before that moment, the same way and through the same
// debounced report, coalescing with whatever either of them is about to
// report for conv rather than sending the service a second, separate
// one. It does nothing for a conversation that had no unread messages,
// so a window merely regaining focus never nags the service with a read
// receipt it has no reason to send.
func (in *Ingest) Looked(ctx context.Context, conv domain.Conversation) {
	if conv.Unread == 0 {
		return
	}

	before := in.events.unreadTotal(ctx)
	changed, err := in.store.MarkRead(ctx, conv.ID)
	if err != nil {
		return
	}
	in.events.noticeExpiryArmed() // MarkRead may have armed a read-triggered expiry
	if !changed {
		return
	}

	in.events.conversationChanged(ctx, conv.ID, before)
	in.scheduleMarkRead(conv, conv.Unread)
}

// missedAfter is how long before its arrival a message must have been
// sent to count as missed while offline rather than live. It allows for
// slow delivery and clock drift, so a live message is never silenced.
const missedAfter = 5 * time.Minute

// arrival describes a live message arriving under the current UI state.
func (in *Ingest) arrival(conv domain.Conversation, m domain.Message) policy.Input {
	settings, focused, windowActive := in.ui.snapshot()
	missed := time.Since(time.UnixMilli(m.Created)) > missedAfter

	return policy.Input{
		Notifications:  settings.Notifications,
		Detail:         settings.detail(),
		Muted:          conv.Muted,
		Focused:        focused == conv.ID,
		WindowActive:   windowActive,
		Missed:         missed,
		Kind:           conv.Kind,
		Sender:         m.SenderName,
		Title:          conv.Title,
		Text:           m.Text,
		ConversationID: conv.ID,
	}
}

// dropLogInterval bounds how often dropLog lets the same key's log line
// through, so a busy or broken chat that keeps hitting the same drop
// cannot flood the log with it.
const dropLogInterval = time.Minute

// dropLog dedupes a repeated "dropped" log line by key, so Ingest logs
// each distinct drop at most once per dropLogInterval.
type dropLog struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// newDropLog returns an empty dropLog.
func newDropLog() *dropLog {
	return &dropLog{last: map[string]time.Time{}}
}

// allow reports whether key may be logged now: true the first time, or
// once dropLogInterval has passed since the last time it was.
func (d *dropLog) allow(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	if last, ok := d.last[key]; ok && now.Sub(last) < dropLogInterval {
		return false
	}

	d.last[key] = now

	return true
}
