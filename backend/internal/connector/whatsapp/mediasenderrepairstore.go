package whatsapp

// mediasenderrepairstore.go remembers, once and for good, that this
// account's one-time pass over message_keys clearing media an older
// release let a reused id's sender swap in has finished (see
// mediasenderrepair.go), so a restart never repeats a scan that can
// only ever find what has already been repaired.

import (
	"context"
	"database/sql"
	"fmt"
)

// mediaSenderRepairSchema creates the table mediaSenderRepairDone and
// markMediaSenderRepairDone use, if it does not already exist. A row's
// presence, not any column of it, is what "done" means.
const mediaSenderRepairSchema = `CREATE TABLE IF NOT EXISTS media_sender_repair (
	completed_at INTEGER NOT NULL
)`

// ensureMediaSenderRepairTable creates the media_sender_repair table
// in db, if it does not already exist.
func ensureMediaSenderRepairTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, mediaSenderRepairSchema); err != nil {
		return fmt.Errorf("whatsapp: prepare media sender repair store: %w", err)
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
