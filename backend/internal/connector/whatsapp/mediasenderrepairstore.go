package whatsapp

// mediasenderrepairstore.go remembers, once and for good, that this
// account's pass over message_keys clearing media an older release
// let a reused id's sender swap in has finished (see
// mediasenderrepair.go), so a restart never repeats a scan that can
// only ever find what has already been repaired; and, while rows
// remain genuinely ambiguous, how many connects the pass has already
// retried them over, so it eventually gives up rather than scanning
// forever.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// mediaSenderRepairSchema creates the table mediaSenderRepairDone and
// markMediaSenderRepairDone use, if it does not already exist. A row's
// presence, not any column of it, is what "done" means.
const mediaSenderRepairSchema = `CREATE TABLE IF NOT EXISTS media_sender_repair (
	completed_at INTEGER NOT NULL
)`

// mediaSenderRepairProgressSchema creates the single-row table
// mediaSenderRepairAttempts and recordMediaSenderRepairAttempt use to
// track retries of a pass left with ambiguous rows, if it does not
// already exist.
const mediaSenderRepairProgressSchema = `CREATE TABLE IF NOT EXISTS media_sender_repair_progress (
	id               INTEGER PRIMARY KEY CHECK (id = 1),
	attempts         INTEGER NOT NULL,
	first_attempt_at INTEGER NOT NULL
)`

// ensureMediaSenderRepairTable creates the media_sender_repair and
// media_sender_repair_progress tables in db, if they do not already
// exist.
func ensureMediaSenderRepairTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, mediaSenderRepairSchema); err != nil {
		return fmt.Errorf("whatsapp: prepare media sender repair store: %w", err)
	}
	if _, err := db.ExecContext(ctx, mediaSenderRepairProgressSchema); err != nil {
		return fmt.Errorf("whatsapp: prepare media sender repair progress store: %w", err)
	}

	return nil
}

// mediaSenderRepairDone reports whether this account's repair pass has
// already finished, in a previous run or earlier in this one.
func (m *mediaStore) mediaSenderRepairDone(ctx context.Context) (bool, error) {
	var n int
	if err := m.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_sender_repair`).Scan(&n); err != nil {
		return false, fmt.Errorf("whatsapp: load media sender repair state: %w", err)
	}

	return n > 0, nil
}

// markMediaSenderRepairDone records that this account's repair pass has
// finished, so it never runs again.
func (m *mediaStore) markMediaSenderRepairDone(ctx context.Context, completedAt int64) error {
	if _, err := m.db.ExecContext(ctx, `INSERT INTO media_sender_repair (completed_at) VALUES (?)`, completedAt); err != nil {
		return fmt.Errorf("whatsapp: save media sender repair state: %w", err)
	}

	return nil
}

// mediaSenderRepairAttempts returns how many connects this account's
// repair pass has already retried its remaining ambiguous rows over,
// and when the first of those retries happened. found is false before
// the first row left ambiguous.
func (m *mediaStore) mediaSenderRepairAttempts(ctx context.Context) (attempts int, firstAttemptAt int64, found bool, err error) {
	row := m.db.QueryRowContext(ctx, `SELECT attempts, first_attempt_at FROM media_sender_repair_progress WHERE id = 1`)
	err = row.Scan(&attempts, &firstAttemptAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("whatsapp: load media sender repair progress: %w", err)
	}

	return attempts, firstAttemptAt, true, nil
}

// recordMediaSenderRepairAttempt records one more connect's attempt
// at resolving this account's remaining ambiguous rows, starting the
// count at the first one with firstAttemptAt set to now, and returns
// the totals so the caller can decide whether to give up.
func (m *mediaStore) recordMediaSenderRepairAttempt(ctx context.Context, now int64) (attempts int, firstAttemptAt int64, err error) {
	attempts, firstAttemptAt, found, err := m.mediaSenderRepairAttempts(ctx)
	if err != nil {
		return 0, 0, err
	}
	if !found {
		firstAttemptAt = now
	}
	attempts++

	const q = `INSERT INTO media_sender_repair_progress (id, attempts, first_attempt_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET attempts = excluded.attempts, first_attempt_at = excluded.first_attempt_at`
	if _, err := m.db.ExecContext(ctx, q, attempts, firstAttemptAt); err != nil {
		return 0, 0, fmt.Errorf("whatsapp: save media sender repair progress: %w", err)
	}

	return attempts, firstAttemptAt, nil
}

// repairCandidate is one message_keys row mediaSenderRepairBatch
// reads: enough for the repair pass to ask the app whether its own
// stored message agrees with this key's sender.
type repairCandidate struct {
	rowID                int64
	conversationRemoteID string
	messageRemoteID      string
	senderIdentity       string
}

// mediaSenderRepairBatch returns up to limit message_keys rows after
// afterRowID, ordered by rowid, so the repair pass can walk the whole
// table in bounded batches rather than one long scan or transaction.
func (m *mediaStore) mediaSenderRepairBatch(ctx context.Context, afterRowID int64, limit int) ([]repairCandidate, error) {
	const q = `SELECT rowid, conversation_id, message_id, sender_id, from_me FROM message_keys
		WHERE rowid > ? ORDER BY rowid LIMIT ?`

	rows, err := m.db.QueryContext(ctx, q, afterRowID, limit)
	if err != nil {
		return nil, fmt.Errorf("whatsapp: load message keys for repair: %w", err)
	}
	defer rows.Close()

	batch, err := scanRepairCandidates(rows)
	if err != nil {
		return nil, err
	}

	return batch, rows.Err()
}

// scanRepairCandidates reads every row of rows into a repairCandidate,
// resolving each one's senderIdentity from its stored sender id and
// from-me flag the same way senderIdentity does for a domain.Message.
func scanRepairCandidates(rows *sql.Rows) ([]repairCandidate, error) {
	var batch []repairCandidate
	for rows.Next() {
		var c repairCandidate
		var senderID string
		var fromMe bool
		if err := rows.Scan(&c.rowID, &c.conversationRemoteID, &c.messageRemoteID, &senderID, &fromMe); err != nil {
			return nil, fmt.Errorf("whatsapp: load message keys for repair: %w", err)
		}

		c.senderIdentity = senderID
		if fromMe {
			c.senderIdentity = "self"
		}
		batch = append(batch, c)
	}

	return batch, nil
}
