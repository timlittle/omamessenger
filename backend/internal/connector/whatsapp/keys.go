package whatsapp

// keys.go persists each message's sender, whether this account sent it,
// and when it arrived, in the same per-account database as the media
// store (see storage.go), so React and reply sending can rebuild the key
// WhatsApp needs to act on a message after this connector's own run
// that first saw it has ended: the chat, who sent it, and whether that
// was this account. The timestamp exists for MarkRead (see markread.go):
// it is what lets a restarted process, with nothing of its own left in
// memory, still work out which of a conversation's saved messages are
// its newest incoming ones.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// messageKeySchema creates the table ensureMessageKeysTable installs, if
// it does not already exist.
const messageKeySchema = `CREATE TABLE IF NOT EXISTS message_keys (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	sender_id       TEXT NOT NULL,
	from_me         INTEGER NOT NULL,
	timestamp       INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (conversation_id, message_id)
)`

// ensureMessageKeysTable creates the message_keys table in db, if it
// does not already exist, and adds its timestamp column to one created
// before MarkRead needed it: CREATE TABLE IF NOT EXISTS above never
// adds a column to a table that already exists under the older schema.
func ensureMessageKeysTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, messageKeySchema); err != nil {
		return fmt.Errorf("whatsapp: prepare message key store: %w", err)
	}

	return addMessageKeyTimestampColumn(ctx, db)
}

// addMessageKeyTimestampColumn adds message_keys' timestamp column when
// an account's existing database still lacks it.
func addMessageKeyTimestampColumn(ctx context.Context, db *sql.DB) error {
	has, err := hasMessageKeyTimestampColumn(ctx, db)
	if err != nil || has {
		return err
	}

	if _, err := db.ExecContext(ctx, `ALTER TABLE message_keys ADD COLUMN timestamp INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("whatsapp: add message key timestamp: %w", err)
	}

	return nil
}

// hasMessageKeyTimestampColumn reports whether message_keys already has
// its timestamp column.
func hasMessageKeyTimestampColumn(ctx context.Context, db *sql.DB) (bool, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(message_keys)`)
	if err != nil {
		return false, fmt.Errorf("whatsapp: inspect message key store: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, fmt.Errorf("whatsapp: inspect message key store: %w", err)
		}
		if name == "timestamp" {
			return true, nil
		}
	}

	return false, rows.Err()
}

// messageKey is the sender, from-me flag and timestamp (Unix
// milliseconds, matching domain.Message.Created) a message was last
// seen with. The sender and from-me flag are enough to rebuild the key
// WhatsApp needs to react to or quote it; senderID is "" for a message
// this account sent, since fromMe alone identifies the sender then.
// timestamp exists for MarkRead (see markread.go): it is what lets a
// restarted process, with nothing of its own left in memory, still
// work out which of a conversation's saved messages are its newest
// incoming ones. targetKey and senderKeyID, which only ever build or
// read the first two fields, ignore it.
type messageKey struct {
	senderID  string
	fromMe    bool
	timestamp int64
}

// putMessageKey records messageRemoteID's key, first-writer-wins on sender and
// from-me, so a later message cannot forge authorship under a reused id (see
// docs/decisions.md). A rejected save is not an error.
func (m *mediaStore) putMessageKey(ctx context.Context, conversationRemoteID, messageRemoteID string, key messageKey) error {
	const q = `INSERT INTO message_keys (conversation_id, message_id, sender_id, from_me, timestamp)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (conversation_id, message_id) DO UPDATE SET
			sender_id = excluded.sender_id, from_me = excluded.from_me, timestamp = excluded.timestamp
		WHERE message_keys.sender_id = excluded.sender_id AND message_keys.from_me = excluded.from_me`

	// A cut id could read as a different, shorter sender, so drop an oversized one to "" instead.
	key.senderID = domain.CapRemoteID(key.senderID)

	res, err := m.db.ExecContext(ctx, q, conversationRemoteID, messageRemoteID, key.senderID, key.fromMe, key.timestamp)
	if err != nil {
		return fmt.Errorf("whatsapp: save message key: %w", err)
	}

	if affected, err := res.RowsAffected(); err == nil && affected == 0 {
		logDropped(reasonReusedMessageID)
	}

	return nil
}

// messageKeyFor returns the key saved for a message, or false when none
// was saved for it.
func (m *mediaStore) messageKeyFor(ctx context.Context, conversationRemoteID, messageRemoteID string) (messageKey, bool, error) {
	const q = `SELECT sender_id, from_me, timestamp FROM message_keys WHERE conversation_id = ? AND message_id = ?`

	var key messageKey
	row := m.db.QueryRowContext(ctx, q, conversationRemoteID, messageRemoteID)
	err := row.Scan(&key.senderID, &key.fromMe, &key.timestamp)
	if errors.Is(err, sql.ErrNoRows) {
		return messageKey{}, false, nil
	}
	if err != nil {
		return messageKey{}, false, fmt.Errorf("whatsapp: load message key: %w", err)
	}

	return key, true, nil
}

// saveMessageKey remembers a message's key for later, best effort: a
// failure, or a nil media store such as a test connector built without
// one, only means a later react or reply to this one message cannot
// build more than the plain stanza-id fallback, and that MarkRead
// cannot pick it out of the conversation's newest messages after a
// restart; the message is reported either way.
func saveMessageKey(ctx context.Context, media *mediaStore, conversationRemoteID, messageRemoteID string, key messageKey) {
	if media == nil {
		return
	}

	_ = media.putMessageKey(ctx, conversationRemoteID, messageRemoteID, key)
}

// keyIdentity is key's own identity in the same form domain.Message.SenderID
// and connector.ActorDeleter's actorID use: "self" for a message this
// account sent, its sender id otherwise.
func keyIdentity(key messageKey) string {
	if key.fromMe {
		return "self"
	}

	return key.senderID
}

// sameSender decides whether a and b, two sender identities in the
// form message_keys and domain.Message.SenderID both store ("self", a
// phone JID or a LID), name the same genuine WhatsApp account. WhatsApp
// addresses one person by either form depending on which internal path
// reported them, and whatsmeow only learns the mapping between a
// contact's two forms at some point after it starts seeing them (see
// chatID's own doc comment for the same gap on a chat's address rather
// than a sender's); two reports of the same genuine message can
// therefore legitimately disagree in form with no attacker involved
// (see docs/decisions.md). same is true when a and b are identical, or
// one is a phone JID and the other the LID whatsmeow's own LID store
// already maps it to, in either direction (phoneFormOf and lidFormOf
// both read the one table that backs it, so either suffices once the
// mapping is known; both are tried for the rare case where the local
// cache has filled only one of them so far - see store/sqlstore's
// CachedLIDMap). ok is false only when a and b are different kinds (one
// a phone JID, one a LID) and neither direction maps one to the other:
// then there is no way to tell a genuine, not-yet-mapped pair from two
// different people who merely happen to be reported in different forms,
// and the caller must decide how to treat that (see each caller's own
// doc comment).
func sameSender(ctx context.Context, dev device, a, b string) (same, ok bool) {
	if a == b {
		return true, true
	}
	if a == "" || b == "" || a == "self" || b == "self" {
		return false, true
	}

	aJID, aErr := jidFromRemoteID(a)
	bJID, bErr := jidFromRemoteID(b)
	if aErr != nil || bErr != nil {
		return false, true
	}
	if aJID.Server == bJID.Server {
		// Same kind of id, different value: never the same person.
		return false, true
	}

	return mappedSameSender(ctx, dev, remoteIdentity{jid: aJID, raw: a}, remoteIdentity{jid: bJID, raw: b})
}

// remoteIdentity is one side of a sameSender comparison once it is
// confirmed to parse as a JID: the JID itself, to map through
// phoneFormOf or lidFormOf, and the exact raw string it came from, to
// compare the other side's own mapped result against.
type remoteIdentity struct {
	jid types.JID
	raw string
}

// mappedSameSender is sameSender's own last step, once a and b are
// confirmed to parse as JIDs of two different kinds (one a phone JID,
// one a LID): same is true the moment either direction's mapping,
// through phoneFormOf or lidFormOf, resolves one to the other; ok is
// false when neither does, since that leaves no way to tell a genuine,
// not-yet-mapped pair apart from two different people.
func mappedSameSender(ctx context.Context, dev device, a, b remoteIdentity) (same, ok bool) {
	if remoteID(phoneFormOf(ctx, dev, a.jid)) == b.raw || remoteID(phoneFormOf(ctx, dev, b.jid)) == a.raw {
		return true, true
	}
	if remoteID(lidFormOf(ctx, dev, a.jid)) == b.raw || remoteID(lidFormOf(ctx, dev, b.jid)) == a.raw {
		return true, true
	}

	return false, false
}

// messageLocation is where a message lives, the two fields nearly
// every lookup in this file needs together; bundling them keeps each
// such function's own argument count within this codebase's limit
// (see sendTarget and fetchRequest for the same pattern elsewhere).
type messageLocation struct {
	conversationRemoteID string
	messageRemoteID      string
}

// reusesAnotherSendersID reports whether loc already names a
// message_keys row for a different identity than key. A lookup failure,
// or two differently-formed identities sameSender cannot resolve either
// way, both count as a reuse, the safer default for a check that only
// ever refuses a save or a download, never destroys anything already
// stored (see docs/decisions.md).
func reusesAnotherSendersID(ctx context.Context, dev device, media *mediaStore, loc messageLocation, key messageKey) bool {
	if media == nil {
		return false
	}

	existing, found, err := media.messageKeyFor(ctx, loc.conversationRemoteID, loc.messageRemoteID)
	if err != nil || !found {
		return err != nil
	}

	same, ok := sameSender(ctx, dev, keyIdentity(existing), keyIdentity(key))

	return !same || !ok
}

// incomingKeyedMessage bundles what saveIncomingKeyedData needs to save one
// message's media reference, key and poll.
type incomingKeyedMessage struct {
	conversationRemoteID string
	messageRemoteID      string
	key                  messageKey
	msg                  *waE2E.Message
}

// saveIncomingKeyedData saves m's media reference, message key and poll,
// unless m's id already names a different sender's message. It reports
// whether the save went ahead.
func saveIncomingKeyedData(ctx context.Context, dev device, media *mediaStore, m incomingKeyedMessage) bool {
	if reusesAnotherSendersID(ctx, dev, media, messageLocation{conversationRemoteID: m.conversationRemoteID, messageRemoteID: m.messageRemoteID}, m.key) {
		logDropped(reasonReusedMessageID)
		return false
	}

	saveMediaRef(ctx, media, m.conversationRemoteID, m.messageRemoteID, m.msg)
	saveMessageKey(ctx, media, m.conversationRemoteID, m.messageRemoteID, m.key)
	savePoll(ctx, media, m.conversationRemoteID, m.messageRemoteID, m.msg)

	return true
}

// unreadMessageKeys returns the ids of the newest limit incoming
// (sender, not this account) messages saved for conversationRemoteID,
// by sender, so MarkRead can send a read receipt for each one from
// durable storage alone: WhatsApp's own unread count only ever says how
// many of a conversation's newest messages are unread, never which
// ones by id, the same assumption history sync's own tail used to make
// before this (see docs/decisions.md). limit <= 0 reports nothing
// pending without even querying, since a conversation with nothing
// unread has nothing to pick.
func (m *mediaStore) unreadMessageKeys(ctx context.Context, conversationRemoteID string, limit int) (map[string][]string, error) {
	if limit <= 0 {
		return nil, nil
	}

	const q = `SELECT message_id, sender_id FROM message_keys
		WHERE conversation_id = ? AND from_me = 0
		ORDER BY timestamp DESC, rowid DESC LIMIT ?`

	rows, err := m.db.QueryContext(ctx, q, conversationRemoteID, limit)
	if err != nil {
		return nil, fmt.Errorf("whatsapp: load unread message keys: %w", err)
	}
	defer rows.Close()

	bySender := map[string][]string{}
	for rows.Next() {
		var id, sender string
		if err := rows.Scan(&id, &sender); err != nil {
			return nil, fmt.Errorf("whatsapp: load unread message keys: %w", err)
		}
		bySender[sender] = append(bySender[sender], id)
	}

	return bySender, rows.Err()
}

// latestMessageKey returns the newest message saved for
// conversationRemoteID, from any sender and whether this account sent
// it, so MarkRead can tell WhatsApp's app state which message its "chat
// read up to" mutation covers. found is false for a conversation with
// no saved key yet.
func (m *mediaStore) latestMessageKey(ctx context.Context, conversationRemoteID string) (messageRemoteID string, key messageKey, found bool, err error) {
	const q = `SELECT message_id, sender_id, from_me, timestamp FROM message_keys
		WHERE conversation_id = ? ORDER BY timestamp DESC, rowid DESC LIMIT 1`

	row := m.db.QueryRowContext(ctx, q, conversationRemoteID)
	err = row.Scan(&messageRemoteID, &key.senderID, &key.fromMe, &key.timestamp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", messageKey{}, false, nil
	}
	if err != nil {
		return "", messageKey{}, false, fmt.Errorf("whatsapp: load latest message key: %w", err)
	}

	return messageRemoteID, key, true, nil
}

// senderKeyID is the JID message_keys stores for a message not sent by
// this account, needed to react to or quote it correctly in a group. A
// message this account sent needs none: fromMe alone identifies it.
func senderKeyID(info types.MessageInfo) string {
	if info.IsFromMe {
		return ""
	}

	return remoteID(info.Sender)
}

// targetKey builds the key WhatsApp uses to identify a message by its
// chat, id and sender, from whichever of those message_keys last
// recorded for it. participant is set only for a group chat whose
// message was not sent by this account: a direct chat's two parties are
// already identified by fromMe alone, matching how whatsmeow's own
// BuildMessageKey decides when to include it.
func targetKey(chat types.JID, key messageKey, messageRemoteID string) *waCommon.MessageKey {
	built := &waCommon.MessageKey{
		RemoteJID: strp(chat.String()),
		FromMe:    boolp(key.fromMe),
		ID:        strp(messageRemoteID),
	}

	if !key.fromMe && chat.Server == types.GroupServer && key.senderID != "" {
		built.Participant = strp(key.senderID)
	}

	return built
}

// asMessage bundles the message id and the app's own sender identity
// for it, the two fields targetKeyAs needs alongside chat and key,
// keeping its own argument count within this codebase's limit (see
// messageLocation for the same pattern elsewhere).
type asMessage struct {
	messageRemoteID string
	messageSenderID string
}

// targetKeyAs is targetKey, but preferring m.messageSenderID over
// key's own cached sender (see trustedSender).
func targetKeyAs(ctx context.Context, dev device, chat types.JID, key messageKey, m asMessage) *waCommon.MessageKey {
	return targetKey(chat, trustedSender(ctx, dev, key, m.messageSenderID), m.messageRemoteID)
}

// trustedSender returns key as is, or, when messageSenderID is
// non-empty - the app's own record of who sent or created the message
// ("self" for one of this account's own) - a key built from that
// instead: it is trusted over key's own cached sender when the two
// disagree, since a reused message id can have poisoned the cache (see
// docs/decisions.md). key is kept unchanged, rather than rebuilt from
// messageSenderID, when sameSender finds the two agree: key's own form
// is the one actually tied to this chat's live session, and
// messageSenderID may simply be WhatsApp's other address form for the
// same genuine person (see docs/decisions.md), which targetKey would
// otherwise address by the wrong form for no reason. An empty
// messageSenderID leaves key's own cached sender in charge, for a
// caller with none to give.
func trustedSender(ctx context.Context, dev device, key messageKey, messageSenderID string) messageKey {
	if messageSenderID == "" {
		return key
	}
	if same, _ := sameSender(ctx, dev, keyIdentity(key), messageSenderID); same {
		return key
	}

	trusted := messageKey{fromMe: messageSenderID == "self", timestamp: key.timestamp}
	if !trusted.fromMe {
		trusted.senderID = messageSenderID
	}

	return trusted
}

// actorIdentities lists every form this connector currently knows for
// senderID, a raw, non-"self" sender identity: senderID itself, plus
// whichever of its phone or hidden-id form whatsmeow's LID store
// already maps it to, when that differs. The app-side checks this
// feeds (connector.ActorDeleter, ActorPollUpdater, MediaSenderRepairer)
// cannot resolve a LID themselves (see docs/decisions.md), so they
// match if any of these equal their own stored sender instead. A
// single-element result means the mapping is not known either way:
// callers for which that matters, such as MediaSenderRepairer's own
// destructive clear, say so in their own doc comment.
func actorIdentities(ctx context.Context, dev device, senderID string) []string {
	ids := []string{senderID}

	jid, err := jidFromRemoteID(senderID)
	if err != nil {
		return ids
	}

	if alt := remoteID(dev.altJID(ctx, jid)); alt != "" && alt != senderID {
		ids = append(ids, alt)
	}

	return ids
}

// boolp takes the address of a bool, for the generated protobuf structs
// that hold every optional field as a pointer.
func boolp(b bool) *bool { return &b }
