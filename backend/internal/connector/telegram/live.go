package telegram

import (
	"context"
	"strconv"
	"strings"

	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// handleUpdates reports live updates: new, edited and deleted messages,
// read receipts for what we sent, what the user read elsewhere, and
// typing.
func (c *Connector) handleUpdates(d tg.UpdateDispatcher, sink connector.Sink) {
	c.handleMessageUpdates(d, sink)
	c.handleReceiptUpdates(d, sink)
	c.handleOrganizeUpdates(d, sink)
	c.handleBlockUpdates(d, sink)
}

// handleMessageUpdates reports messages arriving, edited or deleted.
func (c *Connector) handleMessageUpdates(d tg.UpdateDispatcher, sink connector.Sink) {
	d.OnNewMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
		c.newMessage(ctx, sink, u.Message, e)
		return nil
	})

	d.OnNewChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		c.newMessage(ctx, sink, u.Message, e)
		return nil
	})

	d.OnEditMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditMessage) error {
		c.editMessage(ctx, sink, u.Message, e)
		return nil
	})

	d.OnEditChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditChannelMessage) error {
		c.editMessage(ctx, sink, u.Message, e)
		return nil
	})

	d.OnDeleteMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDeleteMessages) error {
		// Users and basic groups share one message id space per account,
		// so this update carries no peer: scope the search to every such
		// conversation we know, never a channel, which numbers its own
		// messages and could otherwise lose an unrelated one that shares
		// the same id.
		c.deleteMessages(ctx, sink, c.nonChannelRemotes(), u.Messages)
		return nil
	})

	d.OnDeleteChannelMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDeleteChannelMessages) error {
		remote, ok := c.lookup("channel:" + strconv.FormatInt(u.ChannelID, 10))
		if !ok {
			return nil
		}
		c.deleteMessages(ctx, sink, []string{remote}, u.Messages)
		return nil
	})

	d.OnMessageReactions(func(ctx context.Context, _ tg.Entities, u *tg.UpdateMessageReactions) error {
		c.reactionsChanged(ctx, sink, u)
		return nil
	})

	d.OnMessagePoll(func(ctx context.Context, _ tg.Entities, u *tg.UpdateMessagePoll) error {
		c.pollChanged(ctx, sink, u)
		return nil
	})
}

// handleReceiptUpdates reports read receipts, typing and unread counts.
func (c *Connector) handleReceiptUpdates(d tg.UpdateDispatcher, sink connector.Sink) {
	d.OnReadHistoryOutbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadHistoryOutbox) error {
		c.readUpTo(ctx, sink, shortKey(u.Peer), u.MaxID)
		return nil
	})

	d.OnUserTyping(func(ctx context.Context, _ tg.Entities, u *tg.UpdateUserTyping) error {
		c.typing(ctx, sink, u)
		return nil
	})

	d.OnReadHistoryInbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadHistoryInbox) error {
		c.unread(ctx, sink, shortKey(u.Peer), u.StillUnreadCount)
		return nil
	})

	d.OnReadChannelInbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadChannelInbox) error {
		c.unread(ctx, sink, "channel:"+strconv.FormatInt(u.ChannelID, 10), u.StillUnreadCount)
		return nil
	})
}

// editMessage reports a message changed after it was sent, dropping the
// update when its conversation is not known to us. Unlike newMessage,
// there is nothing to attach a placeholder conversation to, and the
// edit is harmless to lose since the message it edits already created
// or will create that conversation. Telegram sets EditHide on a
// private chat or basic group message whose reactions changed, not
// its content, and shows it to the user as unmodified; that is
// reported as a reaction change instead, never as an edit, so it
// never marks the message edited.
func (c *Connector) editMessage(ctx context.Context, sink connector.Sink, m tg.MessageClass, te tg.Entities) {
	msg, ok := m.(*tg.Message)
	if !ok {
		logDropped("not a text message")
		return
	}

	e := fromUpdate(te)
	c.learnNames(ctx, sink, e)
	conv, ok := peerConversation(c.account.ID, msg.PeerID, e)
	if !ok {
		remote, known := c.lookup(shortKey(msg.PeerID))
		if !known {
			logDropped("edit for an unresolved conversation")
			return
		}
		conv.RemoteID = remote
	}

	c.learnResolved(ctx, sink, conv.RemoteID)

	if msg.EditHide {
		sink.Reacted(ctx, c.account.ID, conv.RemoteID, strconv.Itoa(msg.ID), reactions(msg.Reactions))
		return
	}

	sink.Edited(ctx, c.account.ID, conv.RemoteID, c.resolvedMessage(msg, e, c.selfUserID()))
}

// reactionsChanged reports a message's reaction chips changing on their
// own, dropping the update when its conversation is not known to us: it
// names a peer without entities, so it can only be resolved from what a
// message or dialog has already taught c.learn.
func (c *Connector) reactionsChanged(ctx context.Context, sink connector.Sink, u *tg.UpdateMessageReactions) {
	remote, ok := c.lookup(shortKey(u.Peer))
	if !ok {
		return
	}

	sink.Reacted(ctx, c.account.ID, remote, strconv.Itoa(u.MsgID), reactions(u.Reactions))
}

// pollChanged reports a poll's options or tallies changing live, such
// as someone else voting, dropping the update when either its
// conversation is not known to us or the sink given to this run does
// not keep polls (see connector.PollUpdater).
func (c *Connector) pollChanged(ctx context.Context, sink connector.Sink, u *tg.UpdateMessagePoll) {
	updater, ok := sink.(connector.PollUpdater)
	if !ok {
		return
	}

	peer, ok := u.GetPeer()
	if !ok {
		return
	}

	remote, ok := c.lookup(shortKey(peer))
	if !ok {
		return
	}

	updater.PollUpdated(ctx, c.account.ID, remote, strconv.Itoa(u.MsgID), pollUpdate(u))
}

// deleteMessages reports messages removed from the service, named by
// Telegram's own ids for them, scoped to the conversations they might
// belong to.
func (c *Connector) deleteMessages(ctx context.Context, sink connector.Sink, remotes []string, messageIDs []int) {
	if len(messageIDs) == 0 || len(remotes) == 0 {
		return
	}

	remoteIDs := make([]string, len(messageIDs))
	for i, id := range messageIDs {
		remoteIDs[i] = strconv.Itoa(id)
	}

	sink.Deleted(ctx, c.account.ID, remotes, remoteIDs)
}

// unread reports Telegram's unread count for a known conversation, after
// the user read some of it here or on another device.
func (c *Connector) unread(ctx context.Context, sink connector.Sink, key string, count int) {
	if remote, ok := c.lookup(key); ok {
		sink.Unread(ctx, c.account.ID, remote, count)
	}
}

// newMessage reports a message, first reporting its conversation so a
// brand-new chat is never dropped (see resolveConversation). Our own
// messages from other devices are history: they never notify. A
// service message carrying a chat-wide setting change is handled on
// its own (see serviceMessage); every other kind is dropped the same
// way a non-text message always was.
func (c *Connector) newMessage(ctx context.Context, sink connector.Sink, m tg.MessageClass, te tg.Entities) {
	if service, ok := m.(*tg.MessageService); ok {
		c.serviceMessage(ctx, sink, service, te)
		return
	}

	msg, ok := m.(*tg.Message)
	if !ok {
		logDropped("not a text message")
		return
	}

	e := fromUpdate(te)
	c.learnNames(ctx, sink, e)
	conv, ok := c.resolveConversation(ctx, sink, msg.PeerID, e)
	if !ok {
		logDropped("unresolved peer")
		return
	}

	if msg.Out {
		sink.History(ctx, c.account.ID, conv.RemoteID, c.resolvedMessage(msg, e, c.selfUserID()))
		return
	}

	sink.Incoming(ctx, c.account.ID, conv.RemoteID, c.resolvedMessage(msg, e, c.selfUserID()))
}

// serviceMessage reports a chat's disappearing-message timer changing,
// the only kind of service notice this connector acts on; any other
// action is dropped like a non-text message, since there is nothing
// here yet to do with it.
func (c *Connector) serviceMessage(ctx context.Context, sink connector.Sink, m *tg.MessageService, te tg.Entities) {
	action, ok := m.Action.(*tg.MessageActionSetMessagesTTL)
	if !ok {
		logDropped("not a text message")
		return
	}

	e := fromUpdate(te)
	c.learnNames(ctx, sink, e)
	conv, ok := c.resolveConversation(ctx, sink, m.PeerID, e)
	if !ok {
		logDropped("unresolved peer")
		return
	}

	c.reportDisappearingTimer(ctx, sink, conv.RemoteID, int64(action.Period))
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

// resolveConversation returns the conversation a live message's peer
// belongs to, resolved from the update's own entities, then this
// connector's cache of learned peers, then a bare placeholder (see
// placeholderConversation), so a sender this account has never seen
// still gets a conversation rather than a dropped message. A
// placeholder's real access hash is then looked up in the background
// (see resolvePlaceholderHash) so it becomes safe to reply to.
func (c *Connector) resolveConversation(ctx context.Context, sink connector.Sink, peer tg.PeerClass, e entities) (domain.Conversation, bool) {
	if conv, ok := peerConversation(c.account.ID, peer, e); ok {
		c.learnResolved(ctx, sink, conv.RemoteID)
		sink.Conversation(ctx, conv)

		return conv, true
	}

	if remote, known := c.lookup(shortKey(peer)); known {
		return domain.Conversation{RemoteID: remote}, true
	}

	conv, ok := placeholderConversation(c.account.ID, peer)
	if !ok {
		return domain.Conversation{}, false
	}

	c.learn(conv.RemoteID)
	sink.Conversation(ctx, conv)

	if u, ok := peer.(*tg.PeerUser); ok {
		c.resolvePlaceholderHash(ctx, sink, u.UserID)
	}

	return conv, true
}

// readUpTo marks our messages in a conversation read, up to Telegram's
// message id maxID.
func (c *Connector) readUpTo(ctx context.Context, sink connector.Sink, key string, maxID int) {
	remote, ok := c.lookup(key)
	if !ok {
		return
	}

	c.mu.Lock()
	var read []string
	for k, localID := range c.sent {
		i := strings.LastIndex(k, "/")
		conv, id := k[:i], k[i+1:]
		n, err := strconv.Atoi(id)
		if conv == remote && err == nil && n <= maxID {
			read = append(read, localID)
			delete(c.sent, k)
		}
	}
	c.mu.Unlock()

	for _, localID := range read {
		sink.OutgoingStatus(ctx, localID, "", domain.StatusRead)
	}
}

// typing reports someone typing in a direct chat. It never names them
// (see Sink.Typing).
func (c *Connector) typing(ctx context.Context, sink connector.Sink, u *tg.UpdateUserTyping) {
	remote, ok := c.lookup("user:" + strconv.FormatInt(u.UserID, 10))
	if !ok {
		return
	}

	_, stopped := u.Action.(*tg.SendMessageCancelAction)
	sink.Typing(ctx, c.account.ID, remote, "", !stopped)
}

// handleOrganizeUpdates reports archive and pin changes made on another
// device or client, so they reach this account the same way a change
// made here reaches Telegram.
func (c *Connector) handleOrganizeUpdates(d tg.UpdateDispatcher, sink connector.Sink) {
	d.OnFolderPeers(func(ctx context.Context, _ tg.Entities, u *tg.UpdateFolderPeers) error {
		c.folderPeersChanged(ctx, sink, u)
		return nil
	})

	d.OnDialogPinned(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDialogPinned) error {
		c.dialogPinnedChanged(ctx, sink, u)
		return nil
	})

	d.OnPinnedDialogs(func(ctx context.Context, _ tg.Entities, u *tg.UpdatePinnedDialogs) error {
		c.pinnedDialogsChanged(ctx, sink, u)
		return nil
	})
}

// handleBlockUpdates reports the service's own blocked contacts, so
// blocking or unblocking someone on another device or client reaches
// this account too.
func (c *Connector) handleBlockUpdates(d tg.UpdateDispatcher, sink connector.Sink) {
	d.OnPeerBlocked(func(ctx context.Context, _ tg.Entities, u *tg.UpdatePeerBlocked) error {
		c.peerBlocked(ctx, sink, u)
		return nil
	})
}

// folderPeersChanged reports a dialog moving in or out of Telegram's
// archive folder, dropping any peer this connector has not learned about.
func (c *Connector) folderPeersChanged(ctx context.Context, sink connector.Sink, u *tg.UpdateFolderPeers) {
	for _, fp := range u.FolderPeers {
		remote, ok := c.lookup(shortKey(fp.Peer))
		if !ok {
			continue
		}

		c.setArchived(ctx, sink, remote, fp.FolderID == archiveFolderID)
	}
}

// dialogPinnedChanged reports a single dialog being pinned or unpinned,
// dropping an update for a peer folder (not a chat) or one this
// connector has not learned about.
func (c *Connector) dialogPinnedChanged(ctx context.Context, sink connector.Sink, u *tg.UpdateDialogPinned) {
	dp, ok := u.Peer.(*tg.DialogPeer)
	if !ok {
		return
	}

	remote, ok := c.lookup(shortKey(dp.Peer))
	if !ok {
		return
	}

	c.setPinned(ctx, sink, remote, u.Pinned)
}

// pinnedDialogsChanged reports Telegram's full replacement of a
// folder's pinned order: every known dialog in that folder is pinned
// when it appears in the new order, unpinned otherwise.
func (c *Connector) pinnedDialogsChanged(ctx context.Context, sink connector.Sink, u *tg.UpdatePinnedDialogs) {
	order, _ := u.GetOrder()
	folderID, _ := u.GetFolderID()

	pinned := map[string]bool{}
	for _, o := range order {
		dp, ok := o.(*tg.DialogPeer)
		if !ok {
			continue
		}
		if remote, ok := c.lookup(shortKey(dp.Peer)); ok {
			pinned[remote] = true
		}
	}

	for _, remote := range c.pinnedInFolder(folderID == archiveFolderID) {
		c.setPinned(ctx, sink, remote, pinned[remote])
	}
}

// peerBlocked reports a direct contact blocked or unblocked with the
// service, dropping an update for a group or channel (a block only
// ever names a direct contact) or a peer this connector has not
// learned about.
func (c *Connector) peerBlocked(ctx context.Context, sink connector.Sink, u *tg.UpdatePeerBlocked) {
	reporter, ok := sink.(connector.BlockReporter)
	if !ok {
		return
	}

	if _, ok := u.PeerID.(*tg.PeerUser); !ok {
		return
	}

	remote, ok := c.lookup(shortKey(u.PeerID))
	if !ok {
		return
	}

	reporter.Blocked(ctx, c.account.ID, remote, u.Blocked)
}

// fromUpdate turns an update's entities into ours.
func fromUpdate(te tg.Entities) entities {
	return entities{users: te.Users, chats: te.Chats, channels: te.Channels}
}
