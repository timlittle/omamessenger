package app

// mediarepair.go clears media an older release merged into another
// sender's message under a reused remote id, once a connector's own
// repair pass over its sender records finds the disagreement (see
// docs/decisions.md). It never acts on a write made since the id-reuse
// guards shipped: those already agree with their message_keys row by
// construction, so this only ever touches what was poisoned before.

import (
	"context"
	"strings"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

var _ connector.MediaSenderRepairer = (*Ingest)(nil)

// ClearMediaUnlessSender clears conversationRemoteID/messageRemoteID's
// stored media, within account, unless the message's own stored
// sender already agrees with one of sender.Identities (see
// actorMatchesSender), or disagreesWithStoredSender cannot yet tell
// a genuine, not-yet-mapped address form apart from an actual
// different sender. It reports whether anything changed, and whether
// the message is still too ambiguous to decide (see
// connector.MediaSenderRepairer's own doc comment), so a repair pass
// knows to retry it later rather than treat it as settled; this clear,
// unlike a refusal to download or act, cannot be undone. An unknown
// conversation or message, or one with no media or no disagreement,
// changes nothing and is never ambiguous.
func (in *Ingest) ClearMediaUnlessSender(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, sender connector.SenderMatch) (cleared, stillAmbiguous bool, err error) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return false, false, nil //nolint:nilerr // deliberate: an unknown conversation has nothing to repair, not a failure
	}

	existing, err := in.store.MessageByRemote(ctx, conv.ID, messageRemoteID)
	if err != nil {
		return false, false, nil //nolint:nilerr // deliberate: an unknown message has nothing to repair, not a failure
	}
	if existing.Media == nil || actorMatchesSender(sender.Identities, existing) {
		return false, false, nil
	}
	if !disagreesWithStoredSender(sender, existing) {
		return false, true, nil
	}

	before, didClear, err := in.store.ClearMessageMedia(ctx, conv.ID, messageRemoteID)
	if err != nil || !didClear {
		return false, false, err
	}

	in.logClearedMedia()
	removeIncomingMedia(ctx, in.cache, in.logger, before)

	updated := before
	updated.Media = nil
	in.events.publish(ctx, EventMessageUpdated, updated)

	return true, false, nil
}

// ClearMedia unconditionally clears conversationRemoteID/messageRemoteID's
// stored media, within account, once the repair pass has given up
// deciding its sender either way (see connector.MediaSenderRepairer's
// own doc comment): FetchMediaAs already refuses an ambiguous row's
// download forever, so keeping its old cache and thumbnail is worse
// than losing them. An unknown conversation or message, or one with
// no media, changes nothing.
func (in *Ingest) ClearMedia(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string) (cleared bool, err error) {
	conv, err := in.store.ConversationByRemote(ctx, accountID, conversationRemoteID)
	if err != nil {
		return false, nil //nolint:nilerr // deliberate: an unknown conversation has nothing to repair, not a failure
	}

	before, didClear, err := in.store.ClearMessageMedia(ctx, conv.ID, messageRemoteID)
	if err != nil || !didClear {
		return false, err
	}

	in.logClearedMedia()
	removeIncomingMedia(ctx, in.cache, in.logger, before)

	updated := before
	updated.Media = nil
	in.events.publish(ctx, EventMessageUpdated, updated)

	return true, nil
}

// disagreesWithStoredSender decides, for a sender already known not to
// match existing's own stored one, whether that is a genuine
// disagreement to clear existing's media over, rather than a
// not-yet-mapped address form of the same person (see
// connector.SenderMatch's own doc comment). existing.Outgoing settles
// it outright: this account's own message can never legitimately be
// keyed to anyone else, ambiguous or not. Otherwise, a connector that
// could confirm every form (sender.Ambiguous false) already disagrees
// for real; one that could not is still settled when sender.Kind
// matches existing's own stored sender's kind, since a plain mismatch
// within the same address kind is never the same person either (see
// docs/decisions.md) - only a genuine kind mismatch with no known
// mapping stays undecided.
func disagreesWithStoredSender(sender connector.SenderMatch, existing domain.Message) bool {
	if existing.Outgoing {
		return true
	}
	if !sender.Ambiguous {
		return true
	}

	return matchesSenderKind(sender.Kind, existing.SenderID)
}

// matchesSenderKind reports whether kind, a connector's own opaque
// address kind for one sender id, equals senderID's own kind - the
// substring after its first "@", read the same generic way regardless
// of which service's id format it is. It never parses the id any
// further than that split, so this package stays free of any one
// connector's own address format (see docs/decisions.md). False when
// kind is empty, since the connector then has nothing to compare.
func matchesSenderKind(kind, senderID string) bool {
	if kind == "" {
		return false
	}

	_, suffix, ok := strings.Cut(senderID, "@")

	return ok && suffix == kind
}

// logClearedMedia logs that a repair pass cleared a message's media
// for disagreeing with its sender, never the ids involved (see
// privacy.md).
func (in *Ingest) logClearedMedia() {
	if in.logger != nil {
		in.logger.Printf("ingest: cleared media (reason=sender mismatch)")
	}
}
