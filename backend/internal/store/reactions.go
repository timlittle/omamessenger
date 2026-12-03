package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// SetReactions updates a stored message's reaction chips after the
// service reports they changed on their own, without a full edit, found
// by its conversation and the service's id for it. A message that is not
// stored is ignored, not an error. changed is false when reactions is
// the same tally already stored, so a caller can skip republishing a
// message that did not actually change: a service can report the same
// reaction state repeatedly, and this is the UI's single largest
// message, published in full on every call.
func (s *Store) SetReactions(ctx context.Context, conversationID, remoteID string, reactions []domain.Reaction) (_ domain.Message, found, changed bool, _ error) {
	m, err := s.MessageByRemote(ctx, conversationID, remoteID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Message{}, false, false, nil
	}
	if err != nil {
		return m, false, false, err
	}

	if slices.Equal(m.Reactions, reactions) {
		return m, true, false, nil
	}

	encoded, err := encodeReactions(reactions)
	if err != nil {
		return m, false, false, wrap("set reactions", err)
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET reactions=? WHERE id=?`, encoded, m.ID); err != nil {
		return m, false, false, wrap("set reactions", err)
	}

	m.Reactions = reactions

	return m, true, true, nil
}

// encodeReactions stores reaction chips as JSON, or "" for none.
func encodeReactions(reactions []domain.Reaction) (string, error) {
	if len(reactions) == 0 {
		return "", nil
	}

	b, err := json.Marshal(reactions)

	return string(b), err
}
