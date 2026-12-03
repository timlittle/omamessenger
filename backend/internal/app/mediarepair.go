package app

// mediarepair.go clears media an older release merged into another
// sender's message under a reused remote id, once a connector's own
// repair pass over its sender records finds the disagreement (see
// docs/decisions.md). It never acts on a write made since the id-reuse
// guards shipped: those already agree with their message_keys row by
// construction, so this only ever touches what was poisoned before.

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/connector"
)

var _ connector.MediaSenderRepairer = (*Ingest)(nil)

// ClearMediaUnlessSender clears conversationRemoteID/messageRemoteID's
// stored media, within account, unless the message's own stored
// sender already agrees with one of sender.Identities (see
// actorMatchesSender). sender.Ambiguous leaves a disagreement alone
// too, never clearing: the connector could not confirm every form the
// row's own sender might be known by, so the one form it did offer not
// matching might only mean the stored message used WhatsApp's other
// address form for the very same genuine sender, not a different one
// (see docs/decisions.md and connector.SenderMatch's own doc comment) -
// and this clear, unlike a refusal to download or act, cannot be
// undone. It reports whether anything changed; an unknown conversation
// or message, or one with no media, no disagreement or an ambiguous
// one, changes nothing.
func (in *Ingest) ClearMediaUnlessSender(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, sender connector.SenderMatch) (bool, error) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return false, nil //nolint:nilerr // deliberate: an unknown conversation has nothing to repair, not a failure
	}

	existing, err := in.store.MessageByRemote(ctx, conv.ID, messageRemoteID)
	if err != nil {
		return false, nil //nolint:nilerr // deliberate: an unknown message has nothing to repair, not a failure
	}
	if existing.Media == nil || actorMatchesSender(sender.Identities, existing) || sender.Ambiguous {
		return false, nil
	}

	before, cleared, err := in.store.ClearMessageMedia(ctx, conv.ID, messageRemoteID)
	if err != nil || !cleared {
		return false, err
	}

	in.logClearedMedia()
	removeIncomingMedia(ctx, in.cache, in.logger, before)

	updated := before
	updated.Media = nil
	in.events.publish(ctx, EventMessageUpdated, updated)

	return true, nil
}

// logClearedMedia logs that a repair pass cleared a message's media
// for disagreeing with its sender, never the ids involved (see
// privacy.md).
func (in *Ingest) logClearedMedia() {
	if in.logger != nil {
		in.logger.Printf("ingest: cleared media (reason=sender mismatch)")
	}
}
