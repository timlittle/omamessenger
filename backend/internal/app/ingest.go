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

// errEditUnauthorized marks an edit whose sender does not match the
// message's stored sender; Edited drops it the same way as one for a
// message that was never stored.
var errEditUnauthorized = errors.New("ingest: edit sender mismatch")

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
	// (see scheduleMessageUpdate) and caps total bytes per second
	// across every id (updateByteBudget), so a burst spread over many
	// large messages cannot flood the UI's JSON.parse. conversationUpdates
	// coalesces a conversation.updated event per conversation id, for
	// SenderName's own fan-out; it carries no such budget, since a
	// conversation's own summary is small (see docs/decisions.md).
	messageUpdates      *coalescer[domain.Message]
	conversationUpdates *coalescer[struct{}]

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

// Run ties the debounced read-receipt flush and messageUpdates' own
// budget-refill loop to the helper's root context, so nothing it
// started keeps running past shutdown. Call it once, from its own
// goroutine, for the life of the helper.
func (in *Ingest) Run(ctx context.Context) {
	in.mu.Lock()
	in.shutdown = ctx.Done()
	in.mu.Unlock()

	budget := in.runMessageUpdateBudget(ctx)

	<-ctx.Done()

	in.mu.Lock()
	if in.pendingRead != nil {
		in.pendingRead.Stop()
		in.pendingRead = nil
	}
	in.mu.Unlock()

	in.messageUpdates.stop()
	in.conversationUpdates.stop()

	in.flushes.Wait()
	in.messageUpdates.wait()
	in.conversationUpdates.wait()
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

// Conversation records a conversation and publishes it. Title is
// sender-controlled for a group (whoever last changed the group's own
// name), so it gets the same cap SanitizeIncoming gives a message's
// own SenderName.
func (in *Ingest) Conversation(ctx context.Context, c domain.Conversation) {
	c.Title = domain.CapDisplayName(c.Title)

	conv, _, err := in.store.EnsureConversation(ctx, c)
	if err != nil {
		if errors.Is(err, store.ErrInvalidConversation) {
			in.logDroppedConversation(c.Service)
		}
		return
	}

	in.events.publish(ctx, EventConversationUpdated, conv)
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
		in.scheduleMarkRead(conv, 1)
	}

	in.events.publish(ctx, EventMessageAdded, m)
	in.events.conversationChanged(ctx, conv.ID, before)

	if policy.ShouldNotify(arrival) {
		in.notifier.Notify(policy.Notification(arrival))
		in.events.publish(ctx, EventNotificationSound, NotificationSound{
			ConversationID: conv.ID, Service: conv.Service, HasCustomSound: conv.NotificationSound == "custom",
		})
	}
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

	in.events.publish(ctx, EventMessageAdded, m)
	in.events.conversationChanged(ctx, conv.ID, before)
}

// Edited updates a stored message's text, media and reactions after the
// service reports it changed. It never notifies; the open conversation
// refreshes the message in place. A stored poll is never changed by an
// edit, only by a vote or tally update: a connector that assigns an
// option's id by its position (Signal) would otherwise let an edit
// relabel or reorder the options under a voter without changing the
// id their next vote is sent for.
func (in *Ingest) Edited(ctx context.Context, accountID, conversationRemoteID string, m domain.Message) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	if !domain.ValidMessageIDs(m) {
		in.logDroppedOversizedID()
		return
	}

	// See save's own comment: an edit's new text, formatting, mentions,
	// reactions and media are just as sender-controlled as a newly
	// arrived message's, so they get the same caps.
	m = domain.SanitizeIncoming(m)

	existing, ok, err := in.existingForEdit(ctx, conv.ID, m)
	if err != nil {
		return
	}
	if ok {
		m.Media = lockedPollMedia(existing.Media, m.Media)
	}

	updated, found, err := in.store.EditMessage(ctx, conv.ID, m.RemoteID, store.MessageEdit{
		Text: m.Text, Media: m.Media, Reactions: m.Reactions, Mentions: m.Mentions, MentionsMe: m.MentionsMe,
		Formatting: m.Formatting,
	})
	if err != nil || !found {
		return
	}

	in.events.publish(ctx, EventMessageUpdated, updated)
}

// existingForEdit looks up the message m edits and checks m's sender
// against it, as defence in depth behind each connector's own check.
// ok is false both when the edit is unauthorized and when the message
// is not stored; EditMessage's own "not found" path drops the latter
// safely right after, so the caller treats the two alike.
func (in *Ingest) existingForEdit(ctx context.Context, conversationID string, m domain.Message) (existing domain.Message, ok bool, _ error) {
	existing, err := in.store.MessageByRemote(ctx, conversationID, m.RemoteID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Message{}, false, nil
	}
	if err != nil {
		return domain.Message{}, false, err
	}

	if existing.SenderID != m.SenderID {
		if in.logger != nil {
			in.logger.Printf("ingest: dropped edit (reason=sender mismatch)")
		}

		return domain.Message{}, false, errEditUnauthorized
	}

	return existing, true, nil
}

// lockedPollMedia keeps a stored poll exactly as it stands across an
// edit: edited carries whatever media the edit reports, but a poll's
// options and their ids never change once sent, so a relabelled or
// reordered poll in the edit is replaced by the one already stored.
// Any other kind of media in the edit passes through unchanged.
func lockedPollMedia(existing, edited *domain.Media) *domain.Media {
	if existing == nil || existing.Kind != domain.MediaPoll {
		return edited
	}

	return existing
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

// Deleted removes stored messages and publishes a removal for each one,
// plus the conversations they left changed and the unread total if it
// moved. It never notifies.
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
		in.events.publish(ctx, EventMessageRemoved, MessageRemoved{ConversationID: m.ConversationID, MessageID: m.ID})
	}

	for _, conv := range distinctConversations(deleted) {
		in.events.conversationChanged(ctx, conv, before)
		before = in.events.unreadTotal(ctx)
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
// rather than left to resurrect the badge.
func (in *Ingest) Unread(ctx context.Context, accountID, conversationRemoteID string, count int) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	if count > 0 && in.looking(conv.ID) {
		before := in.events.unreadTotal(ctx)
		if changed, err := in.store.MarkRead(ctx, conv.ID); err == nil && changed {
			in.events.conversationChanged(ctx, conv.ID, before)
		}
		in.scheduleMarkRead(conv, count)
		return
	}

	before := in.events.unreadTotal(ctx)
	if changed, err := in.store.SetUnread(ctx, conv.ID, count); err != nil || !changed {
		return
	}

	in.events.conversationChanged(ctx, conv.ID, before)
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
// domain.ValidDisappearingTimer).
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

	if _, err := in.events.publishConversation(ctx, conv.ID); err != nil {
		return
	}
}

// OutgoingStatus records the service's id for a sent message and
// publishes its delivery progress. Late or out-of-order receipts are
// ignored. Once delivery is confirmed (sent, delivered or read), the
// message will never be retried, so its outgoing attachment, if any, is
// dropped (see retireOutgoingAttachment).
func (in *Ingest) OutgoingStatus(ctx context.Context, localMessageID, remoteID, status string) {
	if remoteID != "" {
		_ = in.store.SetMessageRemoteID(ctx, localMessageID, remoteID) // see the Ingest comment on dropped errors
	}

	m, changed, err := in.store.UpdateMessageStatus(ctx, localMessageID, status)
	if err != nil || !changed {
		return
	}

	in.events.publish(ctx, EventMessageUpdated, m)
	in.retireOutgoingAttachment(ctx, m)
}

// Typing publishes a typing indicator for a known conversation. name
// is sender-controlled (a group member's own display name), so it
// gets the same cap SanitizeIncoming gives a message's own SenderName.
func (in *Ingest) Typing(ctx context.Context, accountID, conversationRemoteID, name string, active bool) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	in.events.publish(ctx, EventTyping, Typing{
		ConversationID: conv.ID, Name: domain.CapDisplayName(name), Active: active,
	})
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
// oldRemoteID is not known.
func (in *Ingest) ConversationRemoteIDChanged(ctx context.Context, accountID, oldRemoteID, newRemoteID string) {
	conv, err := in.store.UpgradeConversationRemoteID(ctx, accountID, oldRemoteID, newRemoteID)
	if err != nil {
		if errors.Is(err, store.ErrInvalidConversation) {
			in.logDroppedRemoteIDUpgrade(accountID)
		}
		return
	}

	in.events.publish(ctx, EventConversationUpdated, conv)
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

	return conv, m, before, err == nil && inserted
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
	if err != nil || !changed {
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
