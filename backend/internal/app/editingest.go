package app

// editingest.go implements Ingest.Edited, split out of ingest.go to
// stay under its own file-length limit.

import (
	"context"
	"errors"
	"slices"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

// errEditUnauthorized marks an edit whose sender does not match the
// message's stored sender; Edited drops it the same way as one for a
// message that was never stored.
var errEditUnauthorized = errors.New("ingest: edit sender mismatch")

// Edited updates a stored message's text, media and reactions after the
// service reports it changed. It never notifies; the open conversation
// refreshes the message in place. A stored poll is never changed by an
// edit, only by a vote or tally update: a connector that assigns an
// option's id by its position (Signal) would otherwise let an edit
// relabel or reorder the options under a voter without changing the
// id their next vote is sent for. A report that leaves the stored
// message exactly as it stands (see editUnchanged) publishes nothing;
// one that does change it is coalesced the same way a reaction is (see
// scheduleMessageUpdate), since a sender can repeat an edit report far
// faster than the UI needs to see it.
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
		if editUnchanged(existing, m) {
			return
		}
	}

	updated, found, err := in.store.EditMessage(ctx, conv.ID, m.RemoteID, store.MessageEdit{
		Text: m.Text, Media: m.Media, Reactions: m.Reactions, Mentions: m.Mentions, MentionsMe: m.MentionsMe,
		Formatting: m.Formatting,
	})
	if err != nil || !found {
		return
	}

	in.scheduleMessageUpdate(ctx, updated)
}

// editUnchanged reports whether an edit report changes nothing the UI
// shows: the same text, formatting, mentions and media (after the
// poll lock above) as what is already stored. A service can repeat an
// edit report with no real change - Telegram sends one for a
// reaction-only update outside the EditHide case this connector
// already filters, Signal for its own resend - and that must never
// mark the message edited or publish a fresh update for it.
func editUnchanged(existing, edited domain.Message) bool {
	return existing.Text == edited.Text &&
		existing.MentionsMe == edited.MentionsMe &&
		slices.Equal(existing.Formatting, edited.Formatting) &&
		slices.Equal(existing.Mentions, edited.Mentions) &&
		mediaEqual(existing.Media, edited.Media)
}

// mediaEqual compares two messages' media by value, since a store
// fetch and an incoming edit never share a pointer even when what
// they point to is identical.
func mediaEqual(a, b *domain.Media) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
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
