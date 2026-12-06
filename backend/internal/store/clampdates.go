package store

// clampdates.go repairs message dates a v0.3.7 Signal bug let a sender
// set into the future: domain.ClampCreated only ever bounded a new
// message at ingest and the value scanMessage returns, never the
// stored row or the conversation state bumpConversation already
// derived from it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// clampFutureSkewMillis mirrors domain.ClampCreated's own margin. A
// plain SQL step cannot import domain, and this repair needs one
// fixed "now" shared by every row it touches, so the margin is kept
// in step with ClampCreated by hand rather than called per row.
const clampFutureSkewMillis = int64(5 * 60 * 1000)

// clampStoredMessageDates repairs every message.created a sender
// could already have dated into the future or below zero, then
// recomputes every conversation's last_activity, preview, preview
// sender and preview direction from its messages' repaired dates,
// since the clamp can change which message is actually newest.
func clampStoredMessageDates(ctx context.Context, tx *sql.Tx) error {
	now := time.Now().UnixMilli()

	// A clamped row sinks to one millisecond before this migration
	// ran, not to "now" itself, so it never ties with or outranks a
	// message a connector reports moments after the upgrade that runs
	// this - it would otherwise still show as the newest.
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET created=? WHERE created>?`,
		now-1, now+clampFutureSkewMillis); err != nil {
		return fmt.Errorf("clamp future message dates: %w", err)
	}

	// A negative created is corrupt, not merely skewed, and there is
	// no separate insertion-time column to recover a real one from.
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET created=0 WHERE created<0`); err != nil {
		return fmt.Errorf("clamp negative message dates: %w", err)
	}

	return refreshConversationsFromMessages(ctx, tx, now)
}

// conversationActivityRow is one conversation's id and current
// last_activity, read by refreshConversationsFromMessages.
type conversationActivityRow struct {
	id           string
	lastActivity int64
}

// scanConversationActivityRow reads one row selected by
// refreshConversationsFromMessages.
func scanConversationActivityRow(row scanner) (conversationActivityRow, error) {
	var c conversationActivityRow
	err := row.Scan(&c.id, &c.lastActivity)

	return c, err
}

// refreshConversationsFromMessages recomputes last_activity, preview,
// preview_sender and preview_out for every conversation from its own
// messages, the same way bumpConversation derives them for one
// message arriving, or clamps the existing last_activity when a
// conversation has no messages left to recompute it from.
func refreshConversationsFromMessages(ctx context.Context, tx *sql.Tx, now int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, last_activity FROM conversations`)
	if err != nil {
		return err
	}

	conversations, err := scanAll(rows, scanConversationActivityRow)
	if err != nil {
		return err
	}

	for _, c := range conversations {
		if err := refreshConversationFromMessages(ctx, tx, c, now); err != nil {
			return err
		}
	}

	return nil
}

// refreshConversationFromMessages recomputes one conversation's
// last_activity, preview, preview_sender and preview_out from its own
// newest message - the same created DESC, rowid DESC order Messages
// itself pages by - or clamps its existing last_activity in place
// when it has no messages at all.
func refreshConversationFromMessages(ctx context.Context, tx *sql.Tx, c conversationActivityRow, now int64) error {
	var created int64
	var text, senderName string
	var outgoing bool

	row := tx.QueryRowContext(ctx, `SELECT created, text, sender_name, outgoing FROM messages
		WHERE conversation_id=? ORDER BY created DESC, rowid DESC LIMIT 1`, c.id)
	err := row.Scan(&created, &text, &senderName, &outgoing)
	if errors.Is(err, sql.ErrNoRows) {
		return clampConversationActivity(ctx, tx, c, now)
	}
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `UPDATE conversations SET
			last_activity=?, preview=?, preview_sender=?, preview_out=?
		WHERE id=?`,
		created, domain.CapPreview(text), senderName, boolInt(outgoing), c.id)

	return err
}

// clampConversationActivity bounds c's own last_activity by the same
// rule clampStoredMessageDates applies to a message, for a
// conversation left with no messages to recompute it from instead.
func clampConversationActivity(ctx context.Context, tx *sql.Tx, c conversationActivityRow, now int64) error {
	clamped := c.lastActivity
	switch {
	case clamped < 0:
		clamped = 0
	case clamped > now+clampFutureSkewMillis:
		clamped = now - 1
	default:
		return nil
	}

	_, err := tx.ExecContext(ctx, `UPDATE conversations SET last_activity=? WHERE id=?`, clamped, c.id)

	return err
}
