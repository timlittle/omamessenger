package whatsapp

// This file handles the events whatsmeow keeps delivering while
// connected: incoming and outgoing-from-elsewhere messages, reactions,
// edits, revokes, typing, and self-read receipts from the account's
// other devices. Outgoing delivery and read receipts for messages this
// connector itself sent are a different concern, left to lane B's own
// handler on the same events.Receipt case in events.go.

import (
	"context"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// handleMessage reports a live message: its content as an incoming or
// backfilled-from-another-device message, or, when it is actually one
// of WhatsApp's own protocol wrappers, the reaction, edit or revoke it
// carries instead.
func (c *Connector) handleMessage(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	switch {
	case isReaction(e.Message):
		c.handleReaction(ctx, sink, dev, media, e)
	case isRevoke(e.Message):
		c.handleRevoke(ctx, sink, dev, media, e)
	case isEdit(e.Message):
		c.handleEdit(ctx, sink, dev, media, e)
	case e.Message.GetPollUpdateMessage() != nil:
		c.handlePollVote(ctx, sink, dev, media, e)
	case isEphemeralSetting(e.Message):
		c.handleEphemeralSetting(ctx, sink, dev, media, e)
	case isHDDualUploadChild(e.Message):
		// WhatsApp's own apps show only the SD copy already reported
		// through its own message; see isHDDualUploadChild.
		logDropped(reasonHDDualUpload)
	case isContentless(e.Message):
		// WhatsApp's own protocol and system notices carry nothing a
		// person sent; see isContentless. Nothing is reported for one.
		logContentlessDrop(e.Info.Chat, e.Message)
	default:
		c.handleContent(ctx, sink, dev, media, e)
	}
}

// handleContent reports a message's own content. An incoming message's
// conversation is reported first, so a brand-new chat is never dropped;
// an outgoing one WhatsApp reports from another of this account's
// devices skips that only once this connector already knows the chat
// this run, since it then carries no reliable name for an already-known
// chat and would otherwise overwrite a good title with a generic one.
// The very first time this run sees a chat, it is still ensured
// regardless of direction: Ingest (backend/internal/app) silently
// refuses a message for a conversation it has never been told exists,
// so an outgoing-first chat (a reply typed on the phone to a business
// or similar, before any of their messages reached this run) would
// otherwise vanish with nowhere to be stored. Either way, its
// message_keys row (saved below) is what lets a later MarkRead for
// this conversation pick it out of the newest incoming messages, even
// after a restart (see markread.go). The account's own self-chat is
// the one exception that always ensures the chat regardless of
// knownChat too: every message in it is "from me", since there is no
// one else to send it. System JIDs history sync or a live event can
// still deliver, such as the status broadcast, carry nothing worth
// showing and are dropped outright (see isSystemJID). Such a message
// is history: it never notifies.
func (c *Connector) handleContent(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	if isSystemJID(e.Info.Chat) {
		logDropped("system jid")
		return
	}

	if field, ok := unknownContentKind(unwrap(e.Message)); ok {
		logUnknownKind(field)
	}

	remote := chatID(ctx, dev, media, e.Info.Chat)
	if !e.Info.IsFromMe || dev.isSelfChat(ctx, e.Info.Chat) || !c.knownChat(remote) {
		c.ensureChat(ctx, sink, dev, media, e.Info)
	}

	m := c.improvedSenderName(message(ctx, dev, e.Info, e.Message, &c.placeholderLog), senderNameRank(ctx, dev, e.Info))
	// An album's photo or video, or anything in a disappearing-message
	// chat, arrives wrapped; its media and poll are read from the message
	// inside, the same one its kind and text came from (see unwrap), as
	// history sync already does.
	inner := unwrap(e.Message)
	key := messageKey{senderID: senderKeyID(e.Info), fromMe: e.Info.IsFromMe, timestamp: m.Created}

	// A false here means the id is reused by a different sender (see
	// keys.go), so m is reported nowhere, never attached to that id's
	// first sender.
	keyed := incomingKeyedMessage{conversationRemoteID: remote, messageRemoteID: m.RemoteID, key: key, msg: inner}
	if saveIncomingKeyedData(ctx, dev, media, keyed) {
		c.reportContent(ctx, sink, e, remote, m)
	}
}

// reportContent delivers m to sink: replacing an undecryptable
// placeholder (see handleUndecryptable), reporting our own echoed
// message as history, or reporting it as an ordinary incoming message.
func (c *Connector) reportContent(ctx context.Context, sink connector.Sink, e *events.Message, remote string, m domain.Message) {
	if c.resolveUndecryptable(remote, m.RemoteID) {
		if e.UnavailableRequestID != "" {
			// whatsmeow sets this when the redelivery came from the
			// primary phone answering AutomaticMessageRerequestFromPhone's
			// request, rather than the original sender's own retry.
			logPhoneResend()
		}
		sink.Edited(ctx, c.account.ID, remote, m)
		return
	}

	if e.Info.IsFromMe {
		sink.History(ctx, c.account.ID, remote, m)
		return
	}

	sink.Incoming(ctx, c.account.ID, remote, m)
}

// ensureChat reports info's chat as a conversation: the account's own
// self-chat, a group, resolving its name when this connector has not
// seen it yet, or a direct chat, so a message in a chat that history
// sync has not reached still gets somewhere to live.
func (c *Connector) ensureChat(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, info types.MessageInfo) {
	remote := chatID(ctx, dev, media, info.Chat)

	if dev.isSelfChat(ctx, info.Chat) {
		c.reportConversation(ctx, sink, domain.Conversation{
			AccountID: c.account.ID, RemoteID: remote, Kind: domain.KindDirect, Title: selfChatTitle,
		})

		return
	}

	if kindFor(info.Chat) == domain.KindGroup {
		name, members := c.resolveGroupName(ctx, syncSource{dev: dev, media: media, sink: sink}, info.Chat, "", 0)
		c.reportConversation(ctx, sink, domain.Conversation{
			AccountID: c.account.ID, RemoteID: remote, Kind: domain.KindGroup, Title: name, Members: members,
		})

		return
	}

	pushName, businessName := info.PushName, verifiedName(info)
	if info.IsFromMe {
		// The sender is this account, so its names describe us, not the chat.
		pushName, businessName = "", ""
	}

	title := c.resolveDirectTitle(ctx, syncSource{dev: dev, media: media}, info.Chat, pushName, businessName)
	c.reportConversation(ctx, sink, domain.Conversation{
		AccountID: c.account.ID, RemoteID: remote, Kind: domain.KindDirect, Title: title,
	})
	c.flushBusinessLookups(ctx, sink, dev, media)
}

// handleReaction folds a live reaction change into its message's full
// tally and reports the result.
func (c *Connector) handleReaction(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	remote := chatID(ctx, dev, media, e.Info.Chat)
	messageRemoteID, emoji := reaction(e.Message)

	tally := c.reactTo(remote, messageRemoteID, reactorKey(ctx, dev, e.Info), emoji)
	sink.Reacted(ctx, c.account.ID, remote, messageRemoteID, tally)
}

// reactorKey identifies who a reaction or receipt belongs to: "self"
// for this account, from whichever of its devices, or the sender's
// canonical id otherwise (see normalize.go's personID), so the same
// real person reacting under two address forms is never counted as
// two different reactors.
func reactorKey(ctx context.Context, dev device, info types.MessageInfo) string {
	if info.IsFromMe {
		return "self"
	}

	return personID(ctx, dev, info.Sender)
}

// handleRevoke reports a message deleted from the service, dropping it
// when its sender is not the one allowed to delete it (see authorizedActor).
func (c *Connector) handleRevoke(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	remote := chatID(ctx, dev, media, e.Info.Chat)
	messageRemoteID := revoke(e.Message)
	key, found, err := messageKeyFor(ctx, media, remote, messageRemoteID)
	if err != nil || !authorizedActor(ctx, dev, key, found, e.Info) {
		logDropped(reasonForgedRevoke)
		return
	}

	c.reportDeleted(ctx, sink, remote, messageRemoteID, revokeActorIDs(ctx, dev, e.Info))
}

// revokeActorIDs lists every form this connector knows for whoever
// sent a revoke, in the same form a message's own sender id is
// recorded ("self" for this account; see normalize_message.go), so
// Sink.DeletedBy can check them against the revoked message's stored
// sender even when this connector's own record of that sender
// (message_keys, above) has gone stale (see connector.ActorDeleter).
// A plain []string{remoteID(info.Sender)} alone would misfire on a
// genuine sender reported by phone JID here but by LID in message_keys,
// or the other way round (see docs/decisions.md); actorIdentities adds
// whichever of the two whatsmeow's own LID store already maps.
func revokeActorIDs(ctx context.Context, dev device, info types.MessageInfo) []string {
	if info.IsFromMe {
		return []string{"self"}
	}

	return actorIdentities(ctx, dev, remoteID(info.Sender))
}

// reportDeleted reports a deleted message through sink, naming
// actorIDs when the sink can check them against the message's own
// recorded sender (see connector.ActorDeleter), or falling back to a
// plain report when it cannot, such as for a test fake.
func (c *Connector) reportDeleted(ctx context.Context, sink connector.Sink, conversationRemoteID, messageRemoteID string, actorIDs []string) {
	if checked, ok := sink.(connector.ActorDeleter); ok {
		checked.DeletedBy(ctx, c.account.ID, []string{conversationRemoteID}, []string{messageRemoteID}, actorIDs)
		return
	}

	sink.Deleted(ctx, c.account.ID, []string{conversationRemoteID}, []string{messageRemoteID})
}

// handleEdit reports a message changed after it was sent, dropping it
// when its sender is not the one allowed to change it (see authorizedActor).
func (c *Connector) handleEdit(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	remote := chatID(ctx, dev, media, e.Info.Chat)
	messageRemoteID := e.Message.GetProtocolMessage().GetKey().GetID()
	key, found, err := messageKeyFor(ctx, media, remote, messageRemoteID)
	if err != nil || !authorizedActor(ctx, dev, key, found, e.Info) {
		logDropped(reasonForgedEdit)
		return
	}

	m := c.improvedSenderName(edit(ctx, dev, e.Info, e.Message, &c.placeholderLog), senderNameRank(ctx, dev, e.Info))
	sink.Edited(ctx, c.account.ID, remote, m)
}

// handleEphemeralSetting reports a direct chat's disappearing-message
// timer changing live, read-only: it never calls ensureChat, since an
// ephemeral setting about a chat this run has not seen yet is not a
// real scenario for a signed-in account's own history, and chatID's
// lookup for an unknown chat simply resolves to nothing useful. A
// group's EPHEMERAL_SETTING is dropped: whatsmeow's own send.go says
// groups never use this message, so any member could otherwise send
// one to set the timer this app applies to the user's own sends in
// that group. A group's real timer comes only from events.GroupInfo
// (see handleGroupInfo).
func (c *Connector) handleEphemeralSetting(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	if e.Info.IsGroup {
		logDropped(reasonGroupEphemeralSetting)
		return
	}

	pm := e.Message.GetProtocolMessage()
	remote := chatID(ctx, dev, media, e.Info.Chat)
	c.reportDisappearingTimer(ctx, sink, remote, int64(pm.GetEphemeralExpiration()))
}

// handleGroupInfo reports a group's own disappearing-message timer
// changing, the one real source for it now that handleEphemeralSetting
// drops a group's EPHEMERAL_SETTING (see its own comment): WhatsApp's
// server emits this event whenever a group's real settings change,
// Ephemeral set only when that change was the disappearing timer.
func (c *Connector) handleGroupInfo(ctx context.Context, sink connector.Sink, e *events.GroupInfo) {
	if e.Ephemeral == nil {
		return
	}

	c.reportDisappearingTimer(ctx, sink, remoteID(e.JID), int64(e.Ephemeral.DisappearingTimer))
}

// reportDisappearingTimer reports a chat's disappearing-message period,
// dropping the report when the sink given to this run does not keep
// it (see connector.DisappearingTimerReporter).
func (c *Connector) reportDisappearingTimer(ctx context.Context, sink connector.Sink, remote string, seconds int64) {
	reporter, ok := sink.(connector.DisappearingTimerReporter)
	if !ok {
		return
	}

	reporter.DisappearingTimer(ctx, c.account.ID, remote, seconds)
}

// handleChatPresence reports someone typing or stopping, naming them
// only in a group: a direct chat's single header has no room for a
// name, matching how this helper's other connector reports it.
func (c *Connector) handleChatPresence(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.ChatPresence) {
	name := ""
	if e.IsGroup {
		name, _ = c.nameFor(remoteID(e.Sender))
	}

	sink.Typing(ctx, c.account.ID, chatID(ctx, dev, media, e.Chat), name, typingActive(e.State))
}

// handleReceipt reports the one kind of receipt that is ours to handle
// here: this account reading a chat on one of its other devices, which
// WhatsApp never breaks down by message, so the whole conversation is
// marked read. A receipt about a message this account sent (IsFromMe
// false here, since then the chat partner is the one acknowledging it)
// is lane B's outgoing delivery and read progress instead.
func (c *Connector) handleReceipt(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Receipt) {
	if !e.IsFromMe {
		return
	}

	if e.Type != types.ReceiptTypeRead && e.Type != types.ReceiptTypeReadSelf {
		return
	}

	sink.Unread(ctx, c.account.ID, chatID(ctx, dev, media, e.Chat), 0)
}

// undecryptablePlaceholder stands in for a message whatsmeow could not
// decrypt, in WhatsApp's own wording style, until either the real
// content replaces it (see resolveUndecryptable) or it is accepted as
// permanently lost.
const undecryptablePlaceholder = "Waiting for this message"

// handleUndecryptable reports a placeholder for a message whatsmeow
// received but could not decrypt. This is most often one of this
// account's own other linked devices (such as a bot replying in the
// self-chat) sending before a session with that device exists yet.
// whatsmeow first asks the sender to retry on its own; if the sender
// never answers, AutomaticMessageRerequestFromPhone (set in device.go)
// has it ask the primary phone directly instead. Either way, a
// successful redelivery arrives as an ordinary events.Message with the
// same id, which handleContent then uses to replace this placeholder
// (see markUndecryptable) instead of reporting it twice. Nothing is
// reported for a system JID, the same as a real message. Its
// message_keys row is saved here too, the same as a real message's, so
// MarkRead can still mark it read later even if it is never resolved
// into real content. The chat is still ensured the first time this run
// sees it regardless of direction, the same as handleContent, so an
// undecryptable outgoing-first message is never reported for a
// conversation Ingest has never been told exists (see handleContent's
// own doc comment).
func (c *Connector) handleUndecryptable(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.UndecryptableMessage) {
	logUndecryptable(e.IsUnavailable, e.DecryptFailMode)

	if isSystemJID(e.Info.Chat) {
		return
	}

	remote := chatID(ctx, dev, media, e.Info.Chat)
	if !e.Info.IsFromMe || dev.isSelfChat(ctx, e.Info.Chat) || !c.knownChat(remote) {
		c.ensureChat(ctx, sink, dev, media, e.Info)
	}
	c.markUndecryptable(remote, e.Info.ID)

	m := domain.Message{
		RemoteID: e.Info.ID,
		Text:     undecryptablePlaceholder,
		Outgoing: e.Info.IsFromMe,
		Status:   domain.StatusReceived,
		Created:  e.Info.Timestamp.UnixMilli(),
	}

	if e.Info.IsFromMe {
		m.SenderID, m.SenderName, m.Status = "self", "You", domain.StatusSent
		saveMessageKey(ctx, media, remote, m.RemoteID, messageKey{fromMe: true, timestamp: m.Created})
		sink.History(ctx, c.account.ID, remote, m)
		return
	}

	m.SenderID = remoteID(e.Info.Sender)
	name, rank := senderDisplayName(ctx, dev, e.Info)
	m.SenderName = name
	m = c.improvedSenderName(m, rank)
	saveMessageKey(ctx, media, remote, m.RemoteID, messageKey{senderID: senderKeyID(e.Info), fromMe: false, timestamp: m.Created})
	sink.Incoming(ctx, c.account.ID, remote, m)
}
