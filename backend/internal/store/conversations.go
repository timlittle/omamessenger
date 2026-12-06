package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// conversationColumns lists the columns scanConversation reads, in order.
// Queries alias conversations as c and join accounts as a.
const conversationColumns = `c.id,c.account_id,a.service,c.remote_id,c.kind,c.title,c.members,
	c.preview,c.preview_sender,c.preview_out,c.unread,c.muted,c.pinned,c.pin_order,c.archived,c.hidden,c.last_activity,c.reminder_at,c.reminder_notified_at,c.blocked,c.notification_sound,c.disappearing_timer`

// conversationFrom is the FROM clause conversationColumns expects.
const conversationFrom = ` FROM conversations c JOIN accounts a ON a.id=c.account_id`

// ErrInvalidConversation reports a conversation without an account, a
// remote id or a title.
var ErrInvalidConversation = errors.New("conversation needs accountId, remoteId and title")

// EnsureConversation returns the conversation for the account and remote id,
// creating it when missing. Title, kind and member count follow the remote
// service. created reports whether a new conversation was stored, and
// changed reports whether its title, kind or member count actually came
// out different from before - true for a new conversation too. An
// existing one whose title, kind and member count already match c is left
// untouched - no write at all - so a connector reporting the same
// conversation on every incoming message costs nothing once it settles.
func (s *Store) EnsureConversation(ctx context.Context, c domain.Conversation) (_ domain.Conversation, created, changed bool, _ error) {
	if !domain.ValidConversation(c) {
		return c, false, false, fmt.Errorf("store: ensure conversation: %w", ErrInvalidConversation)
	}

	if c.Kind == "" {
		c.Kind = domain.KindDirect
	}

	existing, err := s.ConversationByRemote(ctx, c.AccountID, c.RemoteID)
	if err == nil {
		if existing.Title == c.Title && existing.Kind == c.Kind && existing.Members == c.Members {
			return existing, false, false, nil
		}

		updated, err := s.refreshConversation(ctx, existing.ID, c)
		return updated, false, err == nil, err
	}

	if !errors.Is(err, domain.ErrNotFound) {
		return c, false, false, err
	}

	inserted, err := s.insertConversation(ctx, c)

	return inserted, err == nil, err == nil, err
}

// refreshConversation copies the remote service's title, kind and member
// count onto a stored conversation. It never touches pinned, archived or
// hidden, which are set elsewhere.
func (s *Store) refreshConversation(ctx context.Context, id string, c domain.Conversation) (domain.Conversation, error) {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET title=?,kind=?,members=? WHERE id=?`,
		c.Title, c.Kind, c.Members, id)
	if err != nil {
		return c, wrap("update conversation", err)
	}

	return s.Conversation(ctx, id)
}

// insertConversation stores a new conversation, assigning an id if needed.
// It always starts unpinned and unarchived; see refreshConversation.
func (s *Store) insertConversation(ctx context.Context, c domain.Conversation) (domain.Conversation, error) {
	if c.ID == "" {
		c.ID = newID("c")
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO conversations
		(id,account_id,remote_id,kind,title,members,muted,last_activity) VALUES(?,?,?,?,?,?,?,?)`,
		c.ID, c.AccountID, c.RemoteID, c.Kind, c.Title, c.Members, boolInt(c.Muted), c.LastActivity)
	if err != nil {
		return c, wrap("insert conversation", err)
	}

	return s.Conversation(ctx, c.ID)
}

// Conversation returns one conversation by its local id, or not found
// for a row with an oversized id.
func (s *Store) Conversation(ctx context.Context, id string) (domain.Conversation, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+conversationColumns+conversationFrom+` WHERE c.id=?`, id)
	c, err := scanConversation(row)
	if err == nil && oversizedConversationID(c) {
		return domain.Conversation{}, wrap("conversation", domain.ErrNotFound)
	}

	return c, wrap("conversation", err)
}

// ConversationByRemote returns one conversation by its service's id,
// like Conversation.
func (s *Store) ConversationByRemote(ctx context.Context, accountID, remoteID string) (domain.Conversation, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+conversationColumns+conversationFrom+`
		WHERE c.account_id=? AND c.remote_id=?`, accountID, remoteID)
	c, err := scanConversation(row)
	if err == nil && oversizedConversationID(c) {
		return domain.Conversation{}, wrap("conversation by remote", domain.ErrNotFound)
	}

	return c, wrap("conversation by remote", err)
}

// conversationsByTitle lists conversations whose title matches pattern (or
// all of them when query is empty), newest activity first. It is the whole
// of Conversations' search when query has no word characters to look up in
// messages_fts: an empty FTS5 MATCH argument is invalid, so a query such as
// "_" or "%" can only match a title, the way LIKE always has.
const conversationsByTitle = `SELECT ` + conversationColumns + `, NULL AS match, NULL AS match_message_id, NULL AS match_sender
	` + conversationFrom + `
	WHERE :query = '' OR c.title LIKE :pattern ESCAPE '\'
	ORDER BY c.pinned DESC, c.pin_order ASC, c.last_activity DESC, c.id
	LIMIT :limit`

// conversationsByTitleOrMessage lists conversations whose title matches
// pattern or that have a message matching fts. A title match ranks above
// any message match; among message matches, the most recently matching
// conversation comes first, and bm25 relevance only breaks a tie between
// two matches with the same timestamp. matched finds every message hit;
// hits picks the newest one per conversation, which becomes the ranking
// signal and the Match snippet, MatchMessageID and MatchSender, read
// through an external-content FTS5 table kept in step with messages by
// triggers (see migrate.go). The snippet comes from FTS5's snippet() aux
// function, bounded to 32 tokens around the match rather than a message's
// whole text.
const conversationsByTitleOrMessage = `WITH matched AS (
		SELECT m.conversation_id AS conversation_id, m.id AS message_id, m.sender_name AS sender_name,
			snippet(messages_fts, 0, '', '', '…', 32) AS snippet, bm25(messages_fts) AS rank, m.created AS created, m.rowid AS rowid
		FROM messages_fts
		JOIN messages m ON m.rowid = messages_fts.rowid
		WHERE messages_fts MATCH :fts
	), hits AS (
		SELECT *, ROW_NUMBER() OVER (
			PARTITION BY conversation_id ORDER BY created DESC, rowid DESC
		) AS rn
		FROM matched
	)
	SELECT ` + conversationColumns + `, hits.snippet AS match, hits.message_id AS match_message_id, hits.sender_name AS match_sender
	` + conversationFrom + `
	LEFT JOIN hits ON hits.conversation_id = c.id AND hits.rn = 1
	WHERE c.title LIKE :pattern ESCAPE '\' OR hits.conversation_id IS NOT NULL
	ORDER BY
		CASE WHEN c.title LIKE :pattern ESCAPE '\' THEN 0 ELSE 1 END,
		COALESCE(hits.created, -1) DESC,
		hits.rank,
		c.last_activity DESC, c.id
	LIMIT :limit`

// Conversations lists conversations, newest or best match first, up to
// domain.MaxConversationsPageRows of them: a remote contact can add the
// account to many groups, and a hostile service can report unlimited
// conversations, so the query itself never loads more rows than that,
// whatever a caller's own further budget trims off on top (see
// app.Commands.Conversations). A non-empty query keeps those whose
// title contains it, or that have a message matching it word by word
// as a prefix, case and accent insensitively; Match holds the newest
// matching message, or "" when only the title matched. truncated
// reports whether more conversations existed than the row cap allowed
// through.
func (s *Store) Conversations(ctx context.Context, query string) (conversations []domain.Conversation, truncated bool, _ error) {
	query = strings.TrimSpace(query)
	pattern := likePattern(query)
	fts := ftsQuery(query)

	// One row past the cap is asked for, purely so a result sitting
	// exactly at the cap can be told apart from one actually cut; it is
	// never part of what is returned.
	limit := sql.Named("limit", domain.MaxConversationsPageRows+1)

	stmt, args := conversationsByTitle, []any{sql.Named("query", query), sql.Named("pattern", pattern), limit}
	if fts != "" {
		stmt, args = conversationsByTitleOrMessage, []any{sql.Named("fts", fts), sql.Named("pattern", pattern), limit}
	}

	rows, err := s.db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, false, wrap("conversations", err)
	}

	conversations, err = scanAll(rows, scanConversationMatch)
	if err != nil {
		return nil, false, wrap("conversations", err)
	}
	// Drop a legacy row with an oversized id rather than failing the page.
	conversations = slices.DeleteFunc(conversations, oversizedConversationID)

	if len(conversations) > domain.MaxConversationsPageRows {
		return conversations[:domain.MaxConversationsPageRows], true, nil
	}

	return conversations, false, nil
}

// queryWord matches a run of letters or digits in any script, the unit
// ftsQuery turns into one FTS5 search term.
var queryWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

// ftsQuery turns free-text input into an FTS5 query that matches a message
// containing every word of query as a prefix, case and accent
// insensitively. Each word is quoted, which FTS5 always treats as a
// literal token rather than syntax, so quotes, "*", "-" and operator
// keywords such as AND or NEAR in the input can never make the query
// invalid or change its meaning. It returns "" when query has no words,
// since an empty MATCH argument is itself invalid.
func ftsQuery(query string) string {
	words := queryWord.FindAllString(query, -1)
	if len(words) == 0 {
		return ""
	}

	terms := make([]string, len(words))
	for i, w := range words {
		terms[i] = `"` + w + `"*`
	}

	return strings.Join(terms, " ")
}

// MarkRead clears a conversation's unread count and arms the expiry of
// any message in it whose disappearing timer starts only once read
// (Signal's own rule for something received; see domain.Message.ArmOnRead).
// changed is false when the conversation was already read.
func (s *Store) MarkRead(ctx context.Context, id string) (changed bool, _ error) {
	changed, err := s.SetUnread(ctx, id, 0)
	if err != nil {
		return changed, err
	}

	return changed, s.armReadExpiries(ctx, id)
}

// armReadExpiries starts the countdown, from now, of every message in
// conversationID whose expiry waits for this moment and has not already
// started one.
func (s *Store) armReadExpiries(ctx context.Context, conversationID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET expires_at=?+expire_after*1000
		WHERE conversation_id=? AND arm_on_read=1 AND expire_after>0 AND expires_at=0`,
		time.Now().UnixMilli(), conversationID)

	return wrap("arm read expiries", err)
}

// SetUnread sets a conversation's unread count, as the service counts it.
// changed is false when it already had that count.
func (s *Store) SetUnread(ctx context.Context, id string, count int) (changed bool, _ error) {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET unread=? WHERE id=? AND unread<>?`, count, id, count)
	if err != nil {
		return false, wrap("set unread", err)
	}

	changed, err = rowsChanged("set unread", res)
	if changed || err != nil {
		return changed, err
	}

	// No row changed: either it already had that count or it does not exist.
	_, err = s.Conversation(ctx, id)

	return false, err
}

// SetDisappearingTimer records a chat's disappearing-message period, in
// seconds, as a connector reports it changing. changed is false when it
// already had that period. Unlike the general fields EnsureConversation
// refreshes, this is never touched by an ordinary conversation report
// that does not know the current setting: only this method ever
// changes it.
func (s *Store) SetDisappearingTimer(ctx context.Context, id string, seconds int64) (changed bool, _ error) {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET disappearing_timer=? WHERE id=? AND disappearing_timer<>?`, seconds, id, seconds)
	if err != nil {
		return false, wrap("set disappearing timer", err)
	}

	changed, err = rowsChanged("set disappearing timer", res)
	if changed || err != nil {
		return changed, err
	}

	// No row changed: either it already had that period or it does not exist.
	_, err = s.Conversation(ctx, id)

	return false, err
}

// SetMuted mutes or unmutes a conversation.
func (s *Store) SetMuted(ctx context.Context, id string, muted bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET muted=? WHERE id=?`, boolInt(muted), id)
	if err != nil {
		return wrap("set muted", err)
	}

	return requireRow("set muted", res)
}

// SetNotificationSound records whether a conversation has its own custom
// notification sound; the sound's bytes live outside the database, in the
// helper's sound store.
func (s *Store) SetNotificationSound(ctx context.Context, id string, hasCustom bool) error {
	sound := ""
	if hasCustom {
		sound = "custom"
	}

	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET notification_sound=? WHERE id=?`, sound, id)
	if err != nil {
		return wrap("set notification sound", err)
	}

	return requireRow("set notification sound", res)
}

// SetArchived archives or unarchives a conversation, which decides whether
// it shows in the conversation list by default.
func (s *Store) SetArchived(ctx context.Context, id string, archived bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET archived=? WHERE id=?`, boolInt(archived), id)
	if err != nil {
		return wrap("set archived", err)
	}

	return requireRow("set archived", res)
}

// SetHidden hides or unhides a conversation from the standard list. This
// is local to this computer only: nothing here is ever reported to or
// read from the service.
func (s *Store) SetHidden(ctx context.Context, id string, hidden bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET hidden=? WHERE id=?`, boolInt(hidden), id)
	if err != nil {
		return wrap("set hidden", err)
	}

	return requireRow("set hidden", res)
}

// SetBlocked records whether the account has blocked the contact
// behind a direct conversation. Like hidden, this never changes what
// Conversations or Conversation otherwise read from the service: a
// connector that blocks or unblocks the contact with the service is
// asked separately (see app.Commands.BlockContact).
func (s *Store) SetBlocked(ctx context.Context, id string, blocked bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET blocked=? WHERE id=?`, boolInt(blocked), id)
	if err != nil {
		return wrap("set blocked", err)
	}

	return requireRow("set blocked", res)
}

// SetReminder snoozes a conversation until at, in Unix milliseconds, or
// clears its reminder when at is 0. This is local to this computer only:
// like hidden, it is never reported to or read from the service. It
// also clears any earlier MarkReminderNotified record, so a freshly set
// reminder is always eligible to notify, even one set to a due time
// that happens to match a previous reminder's.
func (s *Store) SetReminder(ctx context.Context, id string, at int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET reminder_at=?,reminder_notified_at=0 WHERE id=?`, at, id)
	if err != nil {
		return wrap("set reminder", err)
	}

	return requireRow("set reminder", res)
}

// MarkReminderNotified records that the reminder due at "at" for
// conversation id has already been announced, so a restart does not
// announce it again while it stays due: a reminder is never cleared
// automatically once it fires (see docs/decisions.md).
func (s *Store) MarkReminderNotified(ctx context.Context, id string, at int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conversations SET reminder_notified_at=? WHERE id=?`, at, id)
	if err != nil {
		return wrap("mark reminder notified", err)
	}

	return requireRow("mark reminder notified", res)
}

// PendingReminders lists every conversation with an active reminder,
// soonest due first, for the reminder scheduler to fire or wait on.
func (s *Store) PendingReminders(ctx context.Context) ([]domain.Conversation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+conversationColumns+conversationFrom+`
		WHERE c.reminder_at>0 ORDER BY c.reminder_at ASC, c.id`)
	if err != nil {
		return nil, wrap("pending reminders", err)
	}

	conversations, err := scanAll(rows, scanConversation)

	return conversations, wrap("pending reminders", err)
}

// UnreadTotal counts unread messages in conversations that are not muted.
func (s *Store) UnreadTotal(ctx context.Context) (int, error) {
	var total int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(unread),0) FROM conversations WHERE muted=0`).Scan(&total)

	return total, wrap("unread total", err)
}

// UnreadByService counts unread messages in conversations that are not
// muted, grouped by the owning account's service. A service with no
// unread messages at all is left out of the map, so the bar tooltip can
// tell "no unread" apart from "this service does not exist yet".
func (s *Store) UnreadByService(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT a.service,SUM(c.unread) FROM conversations c JOIN accounts a ON a.id=c.account_id
		WHERE c.muted=0 GROUP BY a.service HAVING SUM(c.unread)>0`)
	if err != nil {
		return nil, wrap("unread by service", err)
	}
	defer rows.Close()

	byService := map[string]int{}
	for rows.Next() {
		var service string
		var total int
		if err := rows.Scan(&service, &total); err != nil {
			return nil, wrap("unread by service", err)
		}
		byService[service] = total
	}

	return byService, wrap("unread by service", rows.Err())
}

// oversizedConversationID reports whether a row left by an older
// release has an over-long or NUL-holding RemoteID, mirroring
// messages' own oversizedID: Conversation and ConversationByRemote
// report it as not found, and Conversations drops it from the page,
// rather than trust a remote id a migration should already have
// cleared (see docs/decisions.md).
func oversizedConversationID(c domain.Conversation) bool {
	return !domain.ValidConversation(c)
}

// scanConversation reads one row selected with conversationColumns.
func scanConversation(row scanner) (domain.Conversation, error) {
	return scanConversationWith(row)
}

// scanConversationMatch reads conversationColumns followed by the search
// match, matched message id and matched sender columns, applying the same
// caps scanConversationWith does.
func scanConversationMatch(row scanner) (domain.Conversation, error) {
	var match, messageID, sender sql.NullString
	c, err := scanConversationWith(row, &match, &messageID, &sender)
	c.Match = domain.CapPreview(match.String)
	c.MatchMessageID = messageID.String
	c.MatchSender = domain.CapDisplayName(sender.String)

	return c, err
}

// scanConversationWith reads conversationColumns followed by extra columns,
// re-applying the display-name and preview caps in case the row predates them.
func scanConversationWith(row scanner, extra ...any) (domain.Conversation, error) {
	var c domain.Conversation
	dest := append([]any{
		&c.ID, &c.AccountID, &c.Service, &c.RemoteID, &c.Kind, &c.Title, &c.Members,
		&c.Preview, &c.PreviewSender, &c.PreviewOut, &c.Unread, &c.Muted, &c.Pinned, &c.PinOrder, &c.Archived, &c.Hidden, &c.LastActivity, &c.ReminderAt, &c.ReminderNotifiedAt, &c.Blocked, &c.NotificationSound, &c.DisappearingTimer,
	}, extra...)
	if err := row.Scan(dest...); err != nil {
		return c, err
	}

	c.Title = domain.CapDisplayName(c.Title)
	c.PreviewSender = domain.CapDisplayName(c.PreviewSender)
	c.Preview = domain.CapPreview(c.Preview)
	// Defence in depth behind the migration that repairs an already
	// stored, sender-dated-into-the-future last_activity (see
	// clampdates.go): the same bound domain.ClampCreated applies to a
	// message on every read.
	c.LastActivity = domain.ClampCreated(c.LastActivity)

	// A row written before every path into this column validated it
	// (see docs/decisions.md) can still hold an out-of-range value;
	// treat it as unset rather than trust it.
	if !domain.ValidDisappearingTimer(c.DisappearingTimer) {
		c.DisappearingTimer = 0
	}

	return c, nil
}
