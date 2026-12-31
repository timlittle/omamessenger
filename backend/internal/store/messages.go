package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// messageColumns lists the columns scanMessage reads, in order.
const messageColumns = `id,conversation_id,remote_id,sender_id,sender_name,text,outgoing,status,created,media,edited,reply_to,reactions,mentions,mentions_me,retry_at,retry_attempts,retry_since,attachment_original_path,attachment_original_modtime,formatting,expire_after,arm_on_read,expires_at,view_once`

// Page sizes for Messages.
const (
	DefaultPageSize = 50
	MaxPageSize     = 500
)

// ErrInvalidMessage reports a message without a conversation or text.
var ErrInvalidMessage = errors.New("message needs conversationId and text")

// AddMessage stores a message and updates its conversation's preview,
// unread count and activity time. A message whose RemoteID is already
// stored is returned unchanged with inserted false; from the same sender,
// its media fills in the stored row's missing media.
func (s *Store) AddMessage(ctx context.Context, m domain.Message) (_ domain.Message, inserted bool, _ error) {
	return s.addMessage(ctx, m, true, false)
}

// AddHistoryMessage stores a message the same way AddMessage does, but
// never counts it towards the conversation's unread total, and silently
// drops one whose disappearing timer, armed immediately, has already
// run out by now: a connector backfilling history must never resurrect
// a message that would already be gone. Older history is not new: the
// service's own unread count, synced separately through Unread, is
// authoritative, so a backfilled message (the first open of a
// conversation whose history was not yet paged locally, or scrolling
// further back) must never raise or lower it.
func (s *Store) AddHistoryMessage(ctx context.Context, m domain.Message) (_ domain.Message, inserted bool, _ error) {
	return s.addMessage(ctx, m, false, true)
}

// addMessage is AddMessage and AddHistoryMessage's shared implementation.
// countUnread decides whether an unread, incoming message bumps its
// conversation's unread count; skipAlreadyExpired decides whether a
// message already past its own disappearing timer is dropped instead of
// stored (see AddHistoryMessage).
func (s *Store) addMessage(ctx context.Context, m domain.Message, countUnread, skipAlreadyExpired bool) (_ domain.Message, inserted bool, _ error) {
	if m.ConversationID == "" || !domain.HasText(m) {
		return m, false, fmt.Errorf("store: add message: %w", ErrInvalidMessage)
	}

	if existing, found, err := s.existingByRemote(ctx, m); found || err != nil {
		return s.mergeIntoExisting(ctx, existing, m, err)
	}

	return s.insertNewMessage(ctx, m, countUnread, skipAlreadyExpired)
}

// mergeIntoExisting folds m's media into a message already stored under
// the same remote id, the one way AddMessage and AddHistoryMessage
// update a row rather than inserting one (see addMessage). lookupErr is
// existingByRemote's own error, returned unchanged.
func (s *Store) mergeIntoExisting(ctx context.Context, existing, m domain.Message, lookupErr error) (domain.Message, bool, error) {
	if lookupErr != nil || existing.Media != nil || m.Media == nil || !sameSender(existing, m) {
		return existing, false, lookupErr
	}

	return s.fillMedia(ctx, existing, m.Media)
}

// insertNewMessage stores m as a new row: its id and initial status, its
// expiry armed where that is already known, dropped unstored when
// skipAlreadyExpired finds it already past that expiry, its reply
// resolved and its thumbnail checked.
func (s *Store) insertNewMessage(ctx context.Context, m domain.Message, countUnread, skipAlreadyExpired bool) (domain.Message, bool, error) {
	m = withMessageDefaults(m)
	m = armExpiry(m)
	if skipAlreadyExpired && alreadyExpired(m) {
		return m, false, nil
	}

	m = s.resolveReply(ctx, m)
	m.Media = verifyThumb(m.Media)
	if err := s.insertMessage(ctx, m, countUnread); err != nil {
		return m, false, wrap("add message", err)
	}

	return m, true, nil
}

// armExpiry computes a disappearing message's ExpiresAt as soon as its
// countdown is known to have started: immediately, for every rule but
// Signal's own "starts when read" one, which arms instead the first
// time UpdateMessageStatus reports it read (see that function).
func armExpiry(m domain.Message) domain.Message {
	if m.ExpireAfter > 0 && !m.ArmOnRead && m.ExpiresAt == 0 {
		m.ExpiresAt = m.Created + m.ExpireAfter*1000
	}

	return m
}

// alreadyExpired reports whether m's own disappearing timer, once armed,
// has already run out by now.
func alreadyExpired(m domain.Message) bool {
	return m.ExpiresAt > 0 && m.ExpiresAt <= time.Now().UnixMilli()
}

// resolveReply fills a reply's quoted sender id, name and excerpt from
// the message it answers, when the caller did not already supply all
// three. The lookup is scoped to m's own conversation, since a remote
// id is only unique within one. A quoted message not stored yet
// leaves the reply as given.
func (s *Store) resolveReply(ctx context.Context, m domain.Message) domain.Message {
	if m.ReplyTo == nil || m.ReplyTo.RemoteID == "" {
		return m
	}
	if m.ReplyTo.SenderID != "" && m.ReplyTo.SenderName != "" && m.ReplyTo.Text != "" {
		return m
	}

	quoted, err := s.MessageByRemote(ctx, m.ConversationID, m.ReplyTo.RemoteID)
	if err != nil {
		return m
	}
	// A sender can reuse an id this device never stored, so a quote that
	// names its author only matches a message from that author.
	if m.ReplyTo.SenderID != "" && quoted.SenderID != m.ReplyTo.SenderID {
		return m
	}

	reply := *m.ReplyTo
	reply.SenderID = quoted.SenderID
	reply.SenderName = quoted.SenderName
	reply.Text = domain.Excerpt(quoted.Text)
	m.ReplyTo = &reply

	return m
}

// sameSender reports whether m's sender and direction match an
// already-stored message's, so a second sender cannot attach media to
// another sender's message by reusing its remote id.
func sameSender(existing, m domain.Message) bool {
	return existing.SenderID == m.SenderID && existing.Outgoing == m.Outgoing
}

// fillMedia adds media to a message stored before the service reported
// it, such as one synced before link previews existed.
func (s *Store) fillMedia(ctx context.Context, m domain.Message, media *domain.Media) (domain.Message, bool, error) {
	media = verifyThumb(media)
	encoded, err := encodeMedia(media)
	if err != nil {
		return m, false, wrap("fill media", err)
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET media=? WHERE id=?`, encoded, m.ID); err != nil {
		return m, false, wrap("fill media", err)
	}

	m.Media = media

	return m, false, nil
}

// existingByRemote finds a stored copy of m by its remote id. found is false
// when m has no remote id or no copy is stored.
func (s *Store) existingByRemote(ctx context.Context, m domain.Message) (_ domain.Message, found bool, _ error) {
	if m.RemoteID == "" {
		return m, false, nil
	}

	existing, err := s.MessageByRemote(ctx, m.ConversationID, m.RemoteID)
	if errors.Is(err, domain.ErrNotFound) {
		return m, false, nil
	}

	return existing, err == nil, err
}

// withMessageDefaults assigns an id and the initial delivery status.
func withMessageDefaults(m domain.Message) domain.Message {
	if m.ID == "" {
		m.ID = newID("m")
	}

	switch {
	case m.Status != "":
	case m.Outgoing:
		m.Status = domain.StatusPending
	default:
		m.Status = domain.StatusReceived
	}

	return m
}

// insertMessage writes m and updates its conversation in one transaction.
// countUnread is passed straight through to bumpConversation.
func (s *Store) insertMessage(ctx context.Context, m domain.Message, countUnread bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	// Rollback after a successful Commit is a no-op that returns
	// sql.ErrTxDone, so its error carries no information.
	defer func() { _ = tx.Rollback() }()

	if err := bumpConversation(ctx, tx, m, countUnread); err != nil {
		return err
	}

	media, err := encodeMedia(m.Media)
	if err != nil {
		return err
	}

	replyTo, err := encodeReply(m.ReplyTo)
	if err != nil {
		return err
	}

	reactions, err := encodeReactions(m.Reactions)
	if err != nil {
		return err
	}

	mentions, err := encodeMentions(m.Mentions)
	if err != nil {
		return err
	}

	formatting, err := encodeFormatting(m.Formatting)
	if err != nil {
		return err
	}

	originalPath, originalModTime := originalAttachment(m.Media)

	_, err = tx.ExecContext(ctx, `INSERT INTO messages(`+messageColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.ConversationID, m.RemoteID, m.SenderID, m.SenderName, m.Text, m.Outgoing, m.Status, m.Created, media, m.Edited, replyTo, reactions, mentions, m.MentionsMe,
		m.RetryAt, m.RetryAttempts, m.RetrySince, originalPath, originalModTime, formatting,
		m.ExpireAfter, m.ArmOnRead, m.ExpiresAt, m.ViewOnce)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// originalAttachment reports media's original file path and modification
// time, or "" and 0 when media is nil or has no original to remember.
func originalAttachment(media *domain.Media) (path string, modTime int64) {
	if media == nil {
		return "", 0
	}

	return media.OriginalPath, media.OriginalModTime
}

// bumpConversation counts m as unread when countUnread is set and it is
// incoming and not yet read, and makes it the preview when it is the
// newest message. Older history arriving later leaves the preview alone.
func bumpConversation(ctx context.Context, tx *sql.Tx, m domain.Message, countUnread bool) error {
	unread := boolInt(countUnread && !m.Outgoing && m.Status != domain.StatusRead)
	preview := domain.CapPreview(m.Text)
	res, err := tx.ExecContext(ctx, `UPDATE conversations SET
			unread=unread+?,
			preview=CASE WHEN ?>=last_activity THEN ? ELSE preview END,
			preview_sender=CASE WHEN ?>=last_activity THEN ? ELSE preview_sender END,
			preview_out=CASE WHEN ?>=last_activity THEN ? ELSE preview_out END,
			last_activity=MAX(last_activity,?)
		WHERE id=?`,
		unread, m.Created, preview, m.Created, m.SenderName,
		m.Created, boolInt(m.Outgoing), m.Created, m.ConversationID)
	if err != nil {
		return err
	}

	return requireRow("bump conversation", res)
}

// Message returns one message by its local id, or not found for a row
// with an oversized id.
func (s *Store) Message(ctx context.Context, id string) (domain.Message, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=?`, id)
	m, err := scanMessage(row)
	if err == nil && oversizedID(m) {
		return domain.Message{}, wrap("message", domain.ErrNotFound)
	}

	return m, wrap("message", err)
}

// MessageByRemote returns one message by its service's id, like Message.
func (s *Store) MessageByRemote(ctx context.Context, conversationID, remoteID string) (domain.Message, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages
		WHERE conversation_id=? AND remote_id=? AND remote_id!=''`, conversationID, remoteID)
	m, err := scanMessage(row)
	if err == nil && oversizedID(m) {
		return domain.Message{}, wrap("message by remote", domain.ErrNotFound)
	}

	return m, wrap("message by remote", err)
}

// SetMessageRemoteID records the service's id for a sent message.
func (s *Store) SetMessageRemoteID(ctx context.Context, id, remoteID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET remote_id=? WHERE id=?`, remoteID, id)

	return wrap("set message remote id", err)
}

// UpdateMessageStatus applies a delivery state change when it is forward
// progress (see domain.StatusAdvances). changed reports whether it
// applied: the update's WHERE clause repeats the status this call just
// read, so it only takes effect if nothing else changed the row first.
// Without that compare-and-swap, two concurrent callers - the retry
// scheduler's own pass and a user's manual retry racing on the same
// failed message, say - could both read "failed", both decide the move
// to "pending" is forward progress, and both go on to send.
func (s *Store) UpdateMessageStatus(ctx context.Context, id, status string) (_ domain.Message, changed bool, _ error) {
	m, err := s.Message(ctx, id)
	if err != nil {
		return m, false, err
	}

	if !domain.StatusAdvances(m.Status, status) {
		return m, false, nil
	}

	res, err := s.db.ExecContext(ctx, `UPDATE messages SET status=? WHERE id=? AND status=?`, status, id, m.Status)
	if err != nil {
		return m, false, wrap("update message status", err)
	}

	changed, err = rowsChanged("update message status", res)
	if err != nil {
		return m, false, err
	}
	if !changed {
		current, err := s.Message(ctx, id)

		return current, false, err
	}

	m.Status = status

	return m, true, nil
}

// MessageEdit is what EditMessage applies to a stored message: its new
// text, media, reactions, mentions and formatting spans, bundled into
// one argument to keep the function's signature short.
type MessageEdit struct {
	Text       string
	Media      *domain.Media
	Reactions  []domain.Reaction
	Mentions   []domain.Mention
	MentionsMe bool
	Formatting []domain.Span
}

// EditMessage updates a stored message's text, media and reactions after
// the service reports it changed, found by its conversation and the
// service's id for it. A message that is not stored is ignored, not an
// error.
func (s *Store) EditMessage(ctx context.Context, conversationID, remoteID string, edit MessageEdit) (_ domain.Message, found bool, _ error) {
	m, err := s.MessageByRemote(ctx, conversationID, remoteID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Message{}, false, nil
	}
	if err != nil {
		return m, false, err
	}

	edit.Media = verifyThumb(edit.Media)
	encodedMedia, err := encodeMedia(edit.Media)
	if err != nil {
		return m, false, wrap("edit message", err)
	}

	encodedReactions, err := encodeReactions(edit.Reactions)
	if err != nil {
		return m, false, wrap("edit message", err)
	}

	encodedMentions, err := encodeMentions(edit.Mentions)
	if err != nil {
		return m, false, wrap("edit message", err)
	}

	encodedFormatting, err := encodeFormatting(edit.Formatting)
	if err != nil {
		return m, false, wrap("edit message", err)
	}

	_, err = s.db.ExecContext(ctx, `UPDATE messages SET text=?,media=?,edited=1,reactions=?,mentions=?,mentions_me=?,formatting=? WHERE id=?`,
		edit.Text, encodedMedia, encodedReactions, encodedMentions, edit.MentionsMe, encodedFormatting, m.ID)
	if err != nil {
		return m, false, wrap("edit message", err)
	}

	m.Text, m.Media, m.Edited, m.Reactions = edit.Text, edit.Media, true, edit.Reactions
	m.Mentions, m.MentionsMe = edit.Mentions, edit.MentionsMe
	m.Formatting = edit.Formatting

	return m, true, nil
}

// ClearMessageMedia clears a stored message's media, found by its
// conversation and the service's id for it, used to undo media an
// older release merged into another sender's message under a reused
// id (see docs/decisions.md). before is the message as it stood
// first, so the caller can still name its cached files by the id and
// kind that are about to be cleared. cleared is false for a message
// not stored, or one with no media to begin with.
func (s *Store) ClearMessageMedia(ctx context.Context, conversationID, remoteID string) (before domain.Message, cleared bool, _ error) {
	m, err := s.MessageByRemote(ctx, conversationID, remoteID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Message{}, false, nil
	}
	if err != nil {
		return m, false, err
	}
	if m.Media == nil {
		return m, false, nil
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE messages SET media=? WHERE id=?`, "", m.ID); err != nil {
		return m, false, wrap("clear message media", err)
	}

	return m, true, nil
}

// OldestRemoteID returns the service's id for the conversation's oldest
// message that has one, or "" when none does. A connector fetches older
// history from there.
func (s *Store) OldestRemoteID(ctx context.Context, conversationID string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT remote_id FROM messages
		WHERE conversation_id=? AND remote_id<>'' ORDER BY created, rowid LIMIT 1`, conversationID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	return id, wrap("oldest remote id", err)
}

// Messages returns up to limit messages older than beforeID, or the newest
// when beforeID is empty, oldest first. hasMore reports whether older
// messages remain. A limit outside 1..MaxPageSize means DefaultPageSize.
func (s *Store) Messages(ctx context.Context, conversationID, beforeID string, limit int) (_ []domain.Message, hasMore bool, _ error) {
	if limit <= 0 || limit > MaxPageSize {
		limit = DefaultPageSize
	}

	cursor, args, err := s.pageCursor(ctx, conversationID, beforeID)
	if err != nil {
		return nil, false, err
	}

	// Fetch one extra row to learn whether another page exists.
	//nolint:gosec // deliberate: messageColumns and cursor are fixed strings this package builds; every actual value is a bound ? argument
	rows, err := s.db.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages
		WHERE conversation_id=?`+cursor+` ORDER BY created DESC, rowid DESC LIMIT ?`,
		append(args, limit+1)...)
	if err != nil {
		return nil, false, wrap("messages", err)
	}

	page, err := scanAll(rows, scanMessage)
	if err != nil {
		return nil, false, wrap("messages", err)
	}

	hasMore = len(page) > limit
	page = page[:min(len(page), limit)]
	slices.Reverse(page)
	// Drop a legacy row with an oversized id rather than failing the page.
	page = slices.DeleteFunc(page, oversizedID)

	return page, hasMore, nil
}

// pageCursor returns the SQL condition and arguments that select messages
// older than beforeID, which must belong to the conversation.
func (s *Store) pageCursor(ctx context.Context, conversationID, beforeID string) (string, []any, error) {
	args := []any{conversationID}
	if beforeID == "" {
		return "", args, nil
	}

	var created, rowid int64
	err := s.db.QueryRowContext(ctx, `SELECT created,rowid FROM messages WHERE id=? AND conversation_id=?`,
		beforeID, conversationID).Scan(&created, &rowid)
	if err != nil {
		return "", nil, wrap("page cursor", err)
	}

	return ` AND (created<? OR (created=? AND rowid<?))`, append(args, created, created, rowid), nil
}

// oversizedID reports whether a row left by an older release has an
// over-long RemoteID or SenderID, which is hidden rather than truncated
// because RemoteID is the key for dedup, reactions, edits and deletes.
func oversizedID(m domain.Message) bool {
	return !domain.ValidMessageIDs(m)
}

// scanMessage reads one row selected with messageColumns.
func scanMessage(row scanner) (domain.Message, error) {
	var m domain.Message
	var media, replyTo, reactions, mentions, originalPath, formatting string
	var originalModTime int64
	if err := row.Scan(&m.ID, &m.ConversationID, &m.RemoteID, &m.SenderID, &m.SenderName,
		&m.Text, &m.Outgoing, &m.Status, &m.Created, &media, &m.Edited, &replyTo, &reactions,
		&mentions, &m.MentionsMe, &m.RetryAt, &m.RetryAttempts, &m.RetrySince,
		&originalPath, &originalModTime, &formatting,
		&m.ExpireAfter, &m.ArmOnRead, &m.ExpiresAt, &m.ViewOnce); err != nil {
		return m, err
	}

	raw := messageRawColumns{media, replyTo, reactions, mentions, formatting, originalPath, originalModTime}
	if err := decodeMessageColumns(&m, raw); err != nil {
		return m, err
	}

	// Rows stored before the caps existed are capped on every read (see docs/decisions.md).
	return domain.SanitizeIncoming(m), nil
}

// messageRawColumns holds a message row's JSON columns as stored, plus
// the local-only original file columns that media's JSON leaves out.
type messageRawColumns struct {
	media, replyTo, reactions, mentions, formatting string
	originalPath                                    string
	originalModTime                                 int64
}

// decodeMessageColumns unmarshals raw's JSON columns into m.
func decodeMessageColumns(m *domain.Message, raw messageRawColumns) error {
	if raw.media != "" {
		m.Media = &domain.Media{}
		if err := json.Unmarshal([]byte(raw.media), m.Media); err != nil {
			return err
		}
		// Re-checked on every read so older rows are covered without a migration.
		m.Media.Thumb, m.Media.ThumbWidth, m.Media.ThumbHeight = sanitizedThumb(m.Media.Thumb)
		m.Media.OriginalPath, m.Media.OriginalModTime = raw.originalPath, raw.originalModTime
	}

	if raw.replyTo != "" {
		m.ReplyTo = &domain.Reply{}
		if err := json.Unmarshal([]byte(raw.replyTo), m.ReplyTo); err != nil {
			return err
		}
	}

	if raw.reactions != "" {
		if err := json.Unmarshal([]byte(raw.reactions), &m.Reactions); err != nil {
			return err
		}
	}

	var err error
	m.Mentions, err = decodeMentions(raw.mentions)
	if err != nil {
		return err
	}

	m.Formatting, err = decodeFormatting(raw.formatting)

	return err
}

// encodeMedia stores media as JSON, or "" for none.
func encodeMedia(media *domain.Media) (string, error) {
	if media == nil {
		return "", nil
	}

	b, err := json.Marshal(media)

	return string(b), err
}

// encodeReply stores a reply as JSON, or "" for none.
func encodeReply(reply *domain.Reply) (string, error) {
	if reply == nil {
		return "", nil
	}

	b, err := json.Marshal(reply)

	return string(b), err
}
