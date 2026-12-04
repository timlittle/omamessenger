package app

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

var _ connector.ActorPollUpdater = (*Ingest)(nil)

// PollUpdated updates a stored message's poll after the service reports
// its options or tallies changing without a full edit, such as someone
// voting live. It never notifies; the open conversation refreshes the
// message in place. A sender fully controls a poll's own question,
// option count and option text the same way they control a message's
// own text, so poll gets the same cap domain.SanitizeIncoming gives
// one arriving as part of a message (see domain.CapPoll). A report
// that leaves the stored poll unchanged publishes nothing; one that
// does change it is coalesced (see scheduleMessageUpdate), since a
// vote can repeat far faster than the UI needs to see it.
func (in *Ingest) PollUpdated(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, poll domain.Poll) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return
	}

	updated, found, changed, err := in.store.SetPoll(ctx, conv.ID, messageRemoteID, domain.CapPoll(poll))
	if err != nil || !found || !changed {
		return
	}

	in.scheduleMessageUpdate(ctx, updated)
}

// PollUpdatedBy is the same as PollUpdated, but first drops the
// update when none of actorIDs agrees with the message's stored
// sender, as defence in depth behind a connector's own check: a
// connector's own record of a poll's sender can itself go stale, or
// be forged by a later message reusing the same id, in a way its own
// check alone cannot catch (see Ingest.authorizedEdit, which does the
// same for an edit). More than one id lets a genuine owner reported
// under a different address form still agree (see
// connector.ActorPollUpdater's own doc comment).
func (in *Ingest) PollUpdatedBy(ctx context.Context, update connector.PollActorUpdate) {
	conv, err := in.store.ConversationByRemote(ctx, update.AccountID, update.ConversationRemoteID)
	if err != nil {
		return
	}

	if !in.authorizedPollUpdate(ctx, conv.ID, update.MessageRemoteID, update.ActorIDs) {
		return
	}

	in.PollUpdated(ctx, update.AccountID, update.ConversationRemoteID, update.MessageRemoteID, update.Poll)
}

// authorizedPollUpdate reports whether one of actorIDs matches
// messageRemoteID's stored sender. A message not found here is
// authorized regardless, since SetPoll's own "not found" path drops
// it safely right after.
func (in *Ingest) authorizedPollUpdate(ctx context.Context, conversationID, messageRemoteID string, actorIDs []string) bool {
	existing, err := in.store.MessageByRemote(ctx, conversationID, messageRemoteID)
	if err != nil {
		return true
	}

	if actorMatchesSender(actorIDs, existing) {
		return true
	}

	if in.logger != nil {
		in.logger.Printf("ingest: dropped poll update (reason=sender mismatch)")
	}

	return false
}
