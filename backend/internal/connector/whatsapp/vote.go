package whatsapp

// vote.go implements connector.Voter: casting the signed-in user's
// choice in a poll with whatsmeow's BuildPollVote, and decrypting a
// vote whatsmeow reports arriving, ours or anyone else's, with
// DecryptPollVote. WhatsApp identifies an option by the SHA-256 hash of
// its text rather than a message-specific id (see poll.go's
// pollOptionID), so a vote decrypts to hashes alone, with no text and
// no running tally of its own; pollstore.go is what turns that back
// into a tally against the right option.

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

var _ connector.SenderVoter = (*Connector)(nil)

// voteTimeout bounds how long Vote waits for WhatsApp to accept the
// vote, matching Send's and React's own timeouts.
const voteTimeout = 30 * time.Second

// errUnknownVoteTarget reports a vote asked for a poll this connector
// never recorded the sender of, so it cannot build the key WhatsApp
// needs to identify it.
var errUnknownVoteTarget = errors.New("whatsapp: vote: unknown poll")

// errUnknownPollOption reports a vote for an option id this connector
// never saved for the poll, so it has no option text to cast a vote
// with.
var errUnknownPollOption = errors.New("whatsapp: vote: unknown option")

// Vote casts the signed-in user's choice in a poll, the same as VoteAs
// with no sender to check against, for a caller that has none to give,
// such as the Voter interface's own tests.
func (c *Connector) Vote(ctx context.Context, conv domain.Conversation, messageRemoteID string, optionIDs []string) error {
	return c.VoteAs(ctx, conv, messageRemoteID, "", optionIDs)
}

// VoteAs is Vote, except messageSenderID is the app's own record of
// who created the poll ("self" for one of this account's own, "" when
// unresolved), checked against this connector's own cached key: a
// group member reusing another message's id can have poisoned it (see
// docs/decisions.md), and acting on the wrong message's key would
// target whichever poll that id now collides with instead.
func (c *Connector) VoteAs(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string, optionIDs []string) error {
	dev, sink, err := c.session()
	if err != nil {
		return err
	}

	media := c.mediaFor()
	if media == nil {
		return errNotConnected
	}

	pollInfo, err := votePollInfo(ctx, dev, media, voteTarget{conversationRemoteID: conv.RemoteID, messageRemoteID: messageRemoteID, messageSenderID: messageSenderID})
	if err != nil {
		return fmt.Errorf("whatsapp: vote: %w", err)
	}

	names, err := optionNames(ctx, media, conv.RemoteID, messageRemoteID, optionIDs)
	if err != nil {
		return fmt.Errorf("whatsapp: vote: %w", err)
	}

	voteCtx, cancel := context.WithTimeout(ctx, voteTimeout)
	defer cancel()

	msg, err := dev.buildPollVote(voteCtx, pollInfo, names)
	if err != nil {
		return fmt.Errorf("whatsapp: vote: %w", err)
	}

	if _, err := dev.sendMessage(voteCtx, pollInfo.Chat, msg, dev.generateMessageID()); err != nil {
		return fmt.Errorf("whatsapp: vote: %w", err)
	}

	c.reportTally(ctx, dev, media, sink, voteReport{conversationRemoteID: conv.RemoteID, messageRemoteID: messageRemoteID, voterID: "self", optionIDs: optionIDs})

	return nil
}

// voteTarget bundles what votePollInfo needs besides ctx, dev and
// media, keeping its own argument count within this codebase's limit
// (see sendTarget and fetchRequest for the same pattern elsewhere).
type voteTarget struct {
	conversationRemoteID string
	messageRemoteID      string
	messageSenderID      string
}

// votePollInfo rebuilds the message info BuildPollVote needs to
// identify the poll: the chat, the poll's own sender and message id,
// read back from the key saved when the poll creation message first
// arrived (see keys.go), preferring target.messageSenderID over that
// cached key when it disagrees (see trustedSender).
func votePollInfo(ctx context.Context, dev device, media *mediaStore, target voteTarget) (*types.MessageInfo, error) {
	chat, err := jidFromRemoteID(target.conversationRemoteID)
	if err != nil {
		return nil, err
	}

	key, found, err := media.messageKeyFor(ctx, target.conversationRemoteID, target.messageRemoteID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errUnknownVoteTarget
	}
	key = trustedSender(ctx, dev, key, target.messageSenderID)

	sender := chat
	if !key.fromMe {
		sender, err = jidFromRemoteID(key.senderID)
		if err != nil {
			return nil, err
		}
	}

	return &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat: chat, Sender: sender, IsFromMe: key.fromMe, IsGroup: chat.Server == types.GroupServer,
		},
		ID: types.MessageID(target.messageRemoteID),
	}, nil
}

// optionNames turns the chosen option ids back into the option text
// WhatsApp's vote protocol hashes, from the poll saved when its
// creation message first arrived (see pollstore.go).
func optionNames(ctx context.Context, media *mediaStore, conversationRemoteID, messageRemoteID string, optionIDs []string) ([]string, error) {
	shell, found, err := media.pollShell(ctx, conversationRemoteID, messageRemoteID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errUnknownVoteTarget
	}

	byID := make(map[string]string, len(shell.Options))
	for _, o := range shell.Options {
		byID[o.ID] = o.Text
	}

	names := make([]string, len(optionIDs))
	for i, id := range optionIDs {
		name, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: %q", errUnknownPollOption, id)
		}
		names[i] = name
	}

	return names, nil
}

// handlePollVote decrypts a live poll vote, folds it into that poll's
// tally and reports the result, dropping the update when it cannot be
// decrypted, its poll was never saved, or the sink given to this run
// does not keep polls (see connector.PollUpdater).
func (c *Connector) handlePollVote(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Message) {
	if media == nil {
		return
	}

	if _, ok := sink.(connector.PollUpdater); !ok {
		return
	}

	vote, err := dev.decryptPollVote(ctx, e)
	if err != nil {
		logPollVoteDecryptFailed()
		return
	}

	pollMessageID := e.Message.GetPollUpdateMessage().GetPollCreationMessageKey().GetID()
	optionIDs := make([]string, len(vote.GetSelectedOptions()))
	for i, h := range vote.GetSelectedOptions() {
		optionIDs[i] = hex.EncodeToString(h)
	}

	remote := chatID(ctx, dev, media, e.Info.Chat)
	c.reportTally(ctx, dev, media, sink, voteReport{
		conversationRemoteID: remote, messageRemoteID: pollMessageID, voterID: reactorKey(ctx, dev, e.Info), optionIDs: optionIDs,
	})
}

// voteReport bundles what reportTally needs to save a vote and report a
// poll's resulting tally, keeping that method's own parameter count
// within this codebase's limit.
type voteReport struct {
	conversationRemoteID string
	messageRemoteID      string
	voterID              string
	optionIDs            []string

	// actorIDs is filled in by reportTally itself, from this
	// connector's own saved key, once the vote is known to belong to
	// a saved poll; see pollOwnerActorIDs.
	actorIDs []string
}

// reportTally saves report's chosen options for a poll and reports its
// recomputed tally through the sink, if it keeps polls and the poll was
// saved in the first place.
func (c *Connector) reportTally(ctx context.Context, dev device, media *mediaStore, sink connector.Sink, report voteReport) {
	updater, ok := sink.(connector.PollUpdater)
	if !ok {
		return
	}

	if err := media.setVotes(ctx, report.conversationRemoteID, report.messageRemoteID, report.voterID, report.optionIDs); err != nil {
		return
	}

	poll, found, err := media.pollTally(ctx, report.conversationRemoteID, report.messageRemoteID, "self")
	if err != nil || !found {
		return
	}

	report.actorIDs = pollOwnerActorIDs(ctx, dev, media, report.conversationRemoteID, report.messageRemoteID)
	c.publishTally(ctx, sink, updater, report, poll)
}

// publishTally reports poll through sink, naming report.actorIDs - who
// this connector's own saved key currently believes owns the poll -
// when the sink can check that against the message's stored sender
// (see connector.ActorPollUpdater). That record can itself have gone
// stale under a reused id (see keys.go), which is exactly why the app
// checks it again against what it stored when the message first
// arrived; falls back to updater's plain report when the sink cannot,
// such as for a test fake.
func (c *Connector) publishTally(ctx context.Context, sink connector.Sink, updater connector.PollUpdater, report voteReport, poll domain.Poll) {
	if checked, ok := sink.(connector.ActorPollUpdater); ok {
		checked.PollUpdatedBy(ctx, connector.PollActorUpdate{
			AccountID: c.account.ID, ConversationRemoteID: report.conversationRemoteID,
			MessageRemoteID: report.messageRemoteID, ActorIDs: report.actorIDs, Poll: poll,
		})
		return
	}

	updater.PollUpdated(ctx, c.account.ID, report.conversationRemoteID, report.messageRemoteID, poll)
}

// pollOwnerActorIDs lists every form this connector knows for who its
// own saved key (see keys.go) currently names as messageRemoteID's
// sender: "self" for this account, or the saved sender id plus
// whichever other form whatsmeow's LID store already maps it to (see
// actorIdentities and docs/decisions.md). []string{""} when no key
// was saved, which authorizedPollUpdate never matches.
func pollOwnerActorIDs(ctx context.Context, dev device, media *mediaStore, conversationRemoteID, messageRemoteID string) []string {
	key, found, err := media.messageKeyFor(ctx, conversationRemoteID, messageRemoteID)
	if err != nil || !found {
		return []string{""}
	}
	if key.fromMe {
		return []string{"self"}
	}

	return actorIdentities(ctx, dev, key.senderID)
}
