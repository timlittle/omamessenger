package store

import (
	"context"
	"errors"
	"reflect"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// SetPoll updates a stored message's poll after the service reports it
// changing, such as a new vote tally, without a full edit, found by its
// conversation and the service's id for it. The update is folded onto
// whatever poll the message already carries with domain.MergePoll, so
// a tallies-only update never loses the question or option text an
// earlier report already filled in. A message that is not stored, or
// one with no media to attach a poll to, is ignored, not an error.
// changed is false when the merge leaves the poll exactly as it was,
// so a caller can skip republishing a message that did not actually
// change: a service can resend the same tally repeatedly, and this is
// the UI's single largest message, published in full on every call.
func (s *Store) SetPoll(ctx context.Context, conversationID, remoteID string, poll domain.Poll) (_ domain.Message, found, changed bool, _ error) {
	m, err := s.MessageByRemote(ctx, conversationID, remoteID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Message{}, false, false, nil
	}
	if err != nil {
		return m, false, false, err
	}

	media := m.Media
	if media == nil {
		media = &domain.Media{Kind: domain.MediaPoll}
	}

	var before domain.Poll
	if media.Poll != nil {
		before = *media.Poll
	}

	merged := domain.MergePoll(media.Poll, poll)
	if reflect.DeepEqual(before, merged) {
		return m, true, false, nil
	}
	media.Poll = &merged

	encoded, err := encodeMedia(media)
	if err != nil {
		return m, false, false, wrap("set poll", err)
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET media=? WHERE id=?`, encoded, m.ID); err != nil {
		return m, false, false, wrap("set poll", err)
	}

	m.Media = media

	return m, true, true, nil
}
