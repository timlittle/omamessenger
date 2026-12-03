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

// markReadDebounce delays telling a conversation's service it was read
// while the user keeps chatting, so a burst of arriving messages produces
// one MarkRead call instead of one per message.
const markReadDebounce = 500 * time.Millisecond

// markReadTimeout bounds the debounced MarkRead call, so a connector that
// never answers cannot leave the timer's goroutine running forever.
const markReadTimeout = 10 * time.Second

// coalesceWindow bounds how often a message.updated event is sent for
// the same message id. A reaction toggle or a poll vote can repeat
// many times a second on a message near the UI's own size caps,
// publishing it in full every time; coalescing to at most one event
// per id per window, carrying the latest state, protects the shell
// from a flood of near-duplicate multi-hundred-kilobyte parses (see
// docs/decisions.md).
const coalesceWindow = 250 * time.Millisecond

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

	// pendingUpdates holds a coalesced message.updated event per message
	// id, keyed by id, waiting out coalesceWindow before it is actually
	// published (see scheduleMessageUpdate).
	pendingUpdates map[string]*pendingMessageUpdate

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

// Run ties the debounced read-receipt flush to the helper's root
// context: once ctx is done, it stops any flush still only pending (not
// yet fired) and waits for one already in progress to finish, so
// nothing it started keeps running past shutdown. Call it once, from
// its own goroutine, for the life of the helper.
func (in *Ingest) Run(ctx context.Context) {
	in.mu.Lock()
	in.shutdown = ctx.Done()
	in.mu.Unlock()

	<-ctx.Done()

	in.mu.Lock()
	if in.pendingRead != nil {
		in.pendingRead.Stop()
		in.pendingRead = nil
	}
	for id, p := range in.pendingUpdates {
		p.timer.Stop()
		delete(in.pendingUpdates, id)
	}
	in.mu.Unlock()

	in.flushes.Wait()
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
	_ = in.store.UpsertContact(ctx, c) // see the Ingest comment on dropped errors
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
// refreshes the message in place.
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

	if !in.authorizedEdit(ctx, conv.ID, m) {
		return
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

// authorizedEdit reports whether m's sender matches the message's
// stored sender, as defence in depth behind each connector's own check.
// A message not found here is authorized regardless: EditMessage's own
// "not found" path drops it safely right after.
func (in *Ingest) authorizedEdit(ctx context.Context, conversationID string, m domain.Message) bool {
	existing, err := in.store.MessageByRemote(ctx, conversationID, m.RemoteID)
	if err != nil {
		return true
	}

	if existing.SenderID == m.SenderID {
		return true
	}

	if in.logger != nil {
		in.logger.Printf("ingest: dropped edit (reason=sender mismatch)")
	}

	return false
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

	in.scheduleMessageUpdate(updated)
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
// same cap SanitizeIncoming gives a message's own SenderName.
func (in *Ingest) SenderName(ctx context.Context, accountID, senderRemoteID, name string) {
	changed, err := in.store.RefreshSenderName(ctx, accountID, senderRemoteID, domain.CapDisplayName(name))
	if err != nil {
		return
	}

	for _, id := range changed {
		if _, err := in.events.publishConversation(ctx, id); err != nil {
			continue
		}
	}
}

// ConversationRemoteIDChanged upgrades a conversation from oldRemoteID
// to a connector's better-resolved newRemoteID, merging into an
// existing newRemoteID conversation if there is one. Does nothing when
// oldRemoteID is not known.
func (in *Ingest) ConversationRemoteIDChanged(ctx context.Context, accountID, oldRemoteID, newRemoteID string) {
	conv, err := in.store.UpgradeConversationRemoteID(ctx, accountID, oldRemoteID, newRemoteID)
	if err != nil {
		return
	}

	in.events.publish(ctx, EventConversationUpdated, conv)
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
// a caller has confirmed msg's own stored state actually changed.
func (in *Ingest) scheduleMessageUpdate(msg domain.Message) {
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

	p := &pendingMessageUpdate{msg: msg}
	p.timer = time.AfterFunc(coalesceWindow, func() { in.flushMessageUpdate(msg.ID) })
	in.pendingUpdates[msg.ID] = p
}

// flushMessageUpdate publishes id's coalesced update once
// coalesceWindow has passed, with whatever state was most recently
// scheduled for it. It does nothing if cancelMessageUpdate already
// removed the pending entry - the message was deleted while this
// update was still waiting - and runs on its own background context,
// the same reasoning as flushMarkRead: nothing in whichever call
// scheduled it survives the wait.
func (in *Ingest) flushMessageUpdate(id string) {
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

	in.events.publish(context.Background(), EventMessageUpdated, p.msg)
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
