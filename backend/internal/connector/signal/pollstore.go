package signal

// pollstore.go persists a poll's question and option text, and the
// options each voter has currently chosen, in the same mediaStore
// storage.go opens, the way WhatsApp's own pollstore.go does. A
// sender's poll creation and vote messages never pass through
// domain.SanitizeIncoming before landing here, so every insert below
// bounds what it writes itself.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// pollSchema creates the poll tables ensurePollTables installs, if
// they do not already exist.
const pollSchema = `
CREATE TABLE IF NOT EXISTS poll_meta (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	question        TEXT NOT NULL,
	multiple_choice INTEGER NOT NULL,
	closed          INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (conversation_id, message_id)
);
CREATE TABLE IF NOT EXISTS poll_options (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	option_id       TEXT NOT NULL,
	text            TEXT NOT NULL,
	position        INTEGER NOT NULL,
	PRIMARY KEY (conversation_id, message_id, option_id)
);
CREATE TABLE IF NOT EXISTS poll_votes (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	voter_id        TEXT NOT NULL,
	option_id       TEXT NOT NULL,
	PRIMARY KEY (conversation_id, message_id, voter_id, option_id)
);
CREATE TABLE IF NOT EXISTS poll_vote_counters (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	voter_id        TEXT NOT NULL,
	counter         INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (conversation_id, message_id, voter_id)
);`

// ensurePollTables creates poll_meta, poll_options, poll_votes and
// poll_vote_counters in db, if they do not already exist.
func ensurePollTables(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, pollSchema); err != nil {
		return fmt.Errorf("signal: prepare poll store: %w", err)
	}

	return nil
}

// cleanupOrphanPollRows removes poll rows an earlier build saved
// before putPoll and setVotes capped them: options past
// domain.MaxPollOptions, votes for a poll this account never tracked,
// and votes left pointing at an option trimmed away above. Run on
// every open; each delete is a no-op once the rows are gone.
func cleanupOrphanPollRows(ctx context.Context, db *sql.DB) error {
	const trimOptions = `DELETE FROM poll_options WHERE position >= ?`
	if _, err := db.ExecContext(ctx, trimOptions, domain.MaxPollOptions); err != nil {
		return fmt.Errorf("signal: trim stored poll options: %w", err)
	}

	const untrackedVotes = `DELETE FROM poll_votes WHERE NOT EXISTS (
		SELECT 1 FROM poll_meta pm WHERE pm.conversation_id = poll_votes.conversation_id AND pm.message_id = poll_votes.message_id)`
	if _, err := db.ExecContext(ctx, untrackedVotes); err != nil {
		return fmt.Errorf("signal: remove votes for untracked polls: %w", err)
	}

	const orphanVotes = `DELETE FROM poll_votes WHERE NOT EXISTS (
		SELECT 1 FROM poll_options po WHERE po.conversation_id = poll_votes.conversation_id
			AND po.message_id = poll_votes.message_id AND po.option_id = poll_votes.option_id)`
	if _, err := db.ExecContext(ctx, orphanVotes); err != nil {
		return fmt.Errorf("signal: remove votes past the option cap: %w", err)
	}

	return nil
}

// putPoll saves a newly created poll's question, multiple-choice flag
// and option text, the first time this message id is seen. A later
// call for the same id, such as the author resending the poll's
// creation message, is a no-op: option ids are positions, so
// relabelling or reordering them after people have voted would move
// those votes to the new labels. The option list is trimmed to
// domain.MaxPollOptions and each kept option's text capped the same
// way a poll already reaching the UI is, since a sender's own poll
// creation message never passes through that sanitizer before
// landing here; otherwise a sender naming tens of thousands of
// options, each arbitrarily long, would grow this table without
// bound.
func (m *mediaStore) putPoll(ctx context.Context, conversationRemoteID, messageRemoteID string, p newPoll) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("signal: save poll: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // only reached after Commit fails or on an early return, nothing left to flush

	exists, err := pollMetaExists(ctx, tx, conversationRemoteID, messageRemoteID)
	if err != nil {
		return fmt.Errorf("signal: save poll: %w", err)
	}
	if exists {
		return nil
	}

	question := domain.CapPoll(domain.Poll{Question: p.question}).Question
	options := p.options
	if len(options) > domain.MaxPollOptions {
		options = options[:domain.MaxPollOptions]
	}

	const meta = `INSERT INTO poll_meta (conversation_id, message_id, question, multiple_choice) VALUES (?, ?, ?, ?)`
	if _, err := tx.ExecContext(ctx, meta, conversationRemoteID, messageRemoteID, question, p.multipleChoice); err != nil {
		return fmt.Errorf("signal: save poll: %w", err)
	}

	const option = `INSERT INTO poll_options (conversation_id, message_id, option_id, text, position) VALUES (?, ?, ?, ?, ?)`
	for i, text := range options {
		if _, err := tx.ExecContext(ctx, option, conversationRemoteID, messageRemoteID, formatOptionID(i), capPollOptionText(text), i); err != nil {
			return fmt.Errorf("signal: save poll: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("signal: save poll: %w", err)
	}

	return nil
}

// capPollOptionText trims one option's own text, the same length
// domain.CapPoll holds a poll already reaching the UI to, without
// touching any other option: a vote here addresses an option by its
// index, not its text (see formatOptionID), so this never reorders or
// drops an option the way running the whole list through domain.CapPoll
// at once would, by its own duplicate-text rule.
func capPollOptionText(text string) string {
	capped := domain.CapPoll(domain.Poll{Options: []domain.PollOption{{ID: "o", Text: text}}})
	if len(capped.Options) == 0 {
		return ""
	}

	return capped.Options[0].Text
}

// pollMetaExists reports whether a poll is already saved under
// messageRemoteID, so putPoll can tell a fresh poll from a re-send.
func pollMetaExists(ctx context.Context, tx *sql.Tx, conversationRemoteID, messageRemoteID string) (bool, error) {
	const q = `SELECT 1 FROM poll_meta WHERE conversation_id = ? AND message_id = ?`

	var found int
	err := tx.QueryRowContext(ctx, q, conversationRemoteID, messageRemoteID).Scan(&found)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	default:
		return true, nil
	}
}

// setVotes replaces voterID's selected options: Signal always sends a
// voter's complete current choice rather than a delta. A vote for a
// poll this account never tracked is dropped outright, and an index
// outside that poll's own option count is dropped too, so a sender
// naming a made-up poll or tens of thousands of indexes can grow this
// table by at most one real poll's worth of rows.
func (m *mediaStore) setVotes(ctx context.Context, conversationRemoteID, messageRemoteID, voterID string, optionIndexes []int) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("signal: save vote: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // only reached after Commit fails or on an early return, nothing left to flush

	optionCount, err := pollOptionCount(ctx, tx, conversationRemoteID, messageRemoteID)
	if err != nil {
		return fmt.Errorf("signal: save vote: %w", err)
	}
	if optionCount == 0 {
		return nil
	}

	const clear = `DELETE FROM poll_votes WHERE conversation_id = ? AND message_id = ? AND voter_id = ?`
	if _, err := tx.ExecContext(ctx, clear, conversationRemoteID, messageRemoteID, voterID); err != nil {
		return fmt.Errorf("signal: save vote: %w", err)
	}

	target := voteTarget{conversationRemoteID: conversationRemoteID, messageRemoteID: messageRemoteID, voterID: voterID}
	if err := insertVotes(ctx, tx, target, optionIndexes, optionCount); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("signal: save vote: %w", err)
	}

	return nil
}

// voteTarget names which voter's choice setVotes and insertVotes are
// writing, and under which message: grouped into one value so passing
// it around stays within the usual argument count.
type voteTarget struct {
	conversationRemoteID, messageRemoteID, voterID string
}

// insertVotes writes one row per distinct index in optionIndexes that
// falls within [0, optionCount), dropping anything else: an index past
// the poll's own inventory of choices, or a repeat, since a sender's
// own vote message is trusted for neither.
func insertVotes(ctx context.Context, tx *sql.Tx, target voteTarget, optionIndexes []int, optionCount int) error {
	const insert = `INSERT INTO poll_votes (conversation_id, message_id, voter_id, option_id) VALUES (?, ?, ?, ?)`

	seen := make(map[int]bool, min(len(optionIndexes), optionCount))
	for _, idx := range optionIndexes {
		if idx < 0 || idx >= optionCount || seen[idx] {
			continue
		}
		seen[idx] = true

		if _, err := tx.ExecContext(ctx, insert, target.conversationRemoteID, target.messageRemoteID, target.voterID, formatOptionID(idx)); err != nil {
			return fmt.Errorf("signal: save vote: %w", err)
		}
	}

	return nil
}

// pollOptionCount reports how many options a tracked poll has, or 0
// when no poll is tracked under this message, so setVotes can tell a
// real index from one past the poll's own inventory of choices, or a
// vote naming no real poll at all.
func pollOptionCount(ctx context.Context, tx *sql.Tx, conversationRemoteID, messageRemoteID string) (int, error) {
	const q = `SELECT COUNT(*) FROM poll_options WHERE conversation_id = ? AND message_id = ?`

	var n int
	if err := tx.QueryRowContext(ctx, q, conversationRemoteID, messageRemoteID).Scan(&n); err != nil {
		return 0, fmt.Errorf("signal: count poll options: %w", err)
	}

	return n, nil
}

// closePoll marks a poll closed, so a later tally reports it so.
func (m *mediaStore) closePoll(ctx context.Context, conversationRemoteID, messageRemoteID string) error {
	const q = `UPDATE poll_meta SET closed = 1 WHERE conversation_id = ? AND message_id = ?`

	if _, err := m.db.ExecContext(ctx, q, conversationRemoteID, messageRemoteID); err != nil {
		return fmt.Errorf("signal: close poll: %w", err)
	}

	return nil
}

// pollTally rebuilds a poll's question, options and vote counts, or
// found false when no poll was saved for this message.
func (m *mediaStore) pollTally(ctx context.Context, conversationRemoteID, messageRemoteID, selfVoterID string) (domain.Poll, bool, error) {
	const metaQuery = `SELECT question, multiple_choice, closed FROM poll_meta WHERE conversation_id = ? AND message_id = ?`

	var poll domain.Poll
	row := m.db.QueryRowContext(ctx, metaQuery, conversationRemoteID, messageRemoteID)
	if err := row.Scan(&poll.Question, &poll.MultipleChoice, &poll.Closed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Poll{}, false, nil
		}

		return domain.Poll{}, false, fmt.Errorf("signal: load poll: %w", err)
	}

	options, err := m.pollOptions(ctx, conversationRemoteID, messageRemoteID)
	if err != nil {
		return domain.Poll{}, false, err
	}

	votersByOption, totalVoters, err := m.pollVoters(ctx, conversationRemoteID, messageRemoteID)
	if err != nil {
		return domain.Poll{}, false, err
	}

	for i, o := range options {
		voters := votersByOption[o.ID]
		options[i].Votes = len(voters)
		options[i].Chosen = voters[selfVoterID]
	}
	poll.Options = options
	poll.TotalVoters = totalVoters

	return poll, true, nil
}

// pollOptions returns a poll's options, in the order they were saved
// with, each with no tally yet.
func (m *mediaStore) pollOptions(ctx context.Context, conversationRemoteID, messageRemoteID string) ([]domain.PollOption, error) {
	const q = `SELECT option_id, text FROM poll_options WHERE conversation_id = ? AND message_id = ? ORDER BY position`

	rows, err := m.db.QueryContext(ctx, q, conversationRemoteID, messageRemoteID)
	if err != nil {
		return nil, fmt.Errorf("signal: load poll options: %w", err)
	}
	defer rows.Close()

	var options []domain.PollOption
	for rows.Next() {
		var o domain.PollOption
		if err := rows.Scan(&o.ID, &o.Text); err != nil {
			return nil, fmt.Errorf("signal: load poll options: %w", err)
		}
		options = append(options, o)
	}

	return options, rows.Err()
}

// pollVoters lists, for each option id, the set of voters who chose
// it, and how many distinct voters voted at all.
func (m *mediaStore) pollVoters(ctx context.Context, conversationRemoteID, messageRemoteID string) (map[string]map[string]bool, int, error) {
	const q = `SELECT option_id, voter_id FROM poll_votes WHERE conversation_id = ? AND message_id = ?`

	rows, err := m.db.QueryContext(ctx, q, conversationRemoteID, messageRemoteID)
	if err != nil {
		return nil, 0, fmt.Errorf("signal: load votes: %w", err)
	}
	defer rows.Close()

	votersByOption := map[string]map[string]bool{}
	everyVoter := map[string]bool{}
	for rows.Next() {
		var optionID, voterID string
		if err := rows.Scan(&optionID, &voterID); err != nil {
			return nil, 0, fmt.Errorf("signal: load votes: %w", err)
		}

		if votersByOption[optionID] == nil {
			votersByOption[optionID] = map[string]bool{}
		}
		votersByOption[optionID][voterID] = true
		everyVoter[voterID] = true
	}

	return votersByOption, len(everyVoter), rows.Err()
}

// nextVoteCount increments and returns voterID's own counter for the
// poll tracked under messageRemoteID: the per-voter counter Signal's
// own vote protocol needs (see vote.go) and signalmeow does not keep
// for us.
func (m *mediaStore) nextVoteCount(ctx context.Context, conversationRemoteID, messageRemoteID, voterID string) (uint32, error) {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("signal: next vote count: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // only reached after Commit fails or on an early return, nothing left to flush

	const upsert = `INSERT INTO poll_vote_counters (conversation_id, message_id, voter_id, counter) VALUES (?, ?, ?, 1)
		ON CONFLICT (conversation_id, message_id, voter_id) DO UPDATE SET counter = counter + 1`
	if _, err := tx.ExecContext(ctx, upsert, conversationRemoteID, messageRemoteID, voterID); err != nil {
		return 0, fmt.Errorf("signal: next vote count: %w", err)
	}

	const q = `SELECT counter FROM poll_vote_counters WHERE conversation_id = ? AND message_id = ? AND voter_id = ?`
	var counter int64
	if err := tx.QueryRowContext(ctx, q, conversationRemoteID, messageRemoteID, voterID).Scan(&counter); err != nil {
		return 0, fmt.Errorf("signal: next vote count: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("signal: next vote count: %w", err)
	}

	return uint32(counter), nil
}
