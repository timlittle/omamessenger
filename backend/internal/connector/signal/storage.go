package signal

// storage.go persists each message's attachment pointer, server GUID,
// report-spam token and poll state, in its own database beside the
// signalmeow session, the way WhatsApp's media and poll stores do.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
)

// mediaStore is an account's attachment, message metadata and poll
// database.
type mediaStore struct {
	db *sql.DB
}

// mediaStoreSchema creates the attachment and message-metadata tables
// mediaStore reads and writes, if they do not already exist; the poll
// tables are pollSchema, in pollstore.go.
const mediaStoreSchema = `
CREATE TABLE IF NOT EXISTS attachment_refs (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	cdn_id          INTEGER NOT NULL,
	cdn_key         TEXT NOT NULL,
	cdn_number      INTEGER NOT NULL,
	enc_key         BLOB NOT NULL,
	digest          BLOB NOT NULL,
	size            INTEGER NOT NULL,
	content_type    TEXT NOT NULL DEFAULT '',
	file_name       TEXT NOT NULL DEFAULT '',
	plaintext_hash  BLOB NOT NULL DEFAULT '',
	PRIMARY KEY (conversation_id, message_id)
);
CREATE TABLE IF NOT EXISTS message_meta (
	conversation_id TEXT NOT NULL,
	message_id      TEXT NOT NULL,
	server_guid     TEXT NOT NULL,
	report_token    BLOB NOT NULL,
	PRIMARY KEY (conversation_id, message_id)
);`

// openMediaStore opens, creating if needed, the database that holds
// account's attachments, message metadata and polls in dir.
func openMediaStore(ctx context.Context, dir, accountID string) (*mediaStore, error) {
	path := mediaStorePath(dir, accountID)
	if err := createPrivateFile(path); err != nil {
		return nil, fmt.Errorf("signal: open media store: %w", err)
	}

	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=busy_timeout(5000)"

	return openMediaStoreDSN(ctx, dsn)
}

// openMediaStoreDSN opens a media store from a database/sql data source
// name, shared by openMediaStore's real file and the in-memory one
// tests default to.
func openMediaStoreDSN(ctx context.Context, dsn string) (*mediaStore, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("signal: open media store: %w", err)
	}

	if _, err := db.ExecContext(ctx, mediaStoreSchema); err != nil {
		_ = db.Close() // the database could not be prepared; nothing to flush
		return nil, fmt.Errorf("signal: prepare media store: %w", err)
	}

	if err := ensurePollTables(ctx, db); err != nil {
		_ = db.Close() // the database could not be prepared; nothing to flush
		return nil, err
	}

	if err := ensurePlaintextHashColumn(ctx, db); err != nil {
		_ = db.Close() // the database could not be upgraded; nothing to flush
		return nil, err
	}

	if err := cleanupOrphanPollRows(ctx, db); err != nil {
		_ = db.Close() // the database could not be upgraded; nothing to flush
		return nil, err
	}

	return &mediaStore{db: db}, nil
}

// ensurePlaintextHashColumn adds attachment_refs.plaintext_hash to a
// database created before that column existed; a freshly created one
// already has it from mediaStoreSchema's own CREATE TABLE.
func ensurePlaintextHashColumn(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(attachment_refs)`)
	if err != nil {
		return fmt.Errorf("signal: inspect attachment table: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("signal: inspect attachment table: %w", err)
		}
		if name == "plaintext_hash" {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("signal: inspect attachment table: %w", err)
	}

	const alter = `ALTER TABLE attachment_refs ADD COLUMN plaintext_hash BLOB NOT NULL DEFAULT ''`
	if _, err := db.ExecContext(ctx, alter); err != nil {
		return fmt.Errorf("signal: add plaintext hash column: %w", err)
	}

	return nil
}

// mediaStorePath is where an account's media store lives.
func mediaStorePath(dir, accountID string) string {
	return filepath.Join(dir, accountID+"-media.db")
}

// close releases the media store's database handle.
func (m *mediaStore) close() error {
	return m.db.Close()
}

// putAttachment saves ptr as the attachment behind messageRemoteID in
// conversationRemoteID, replacing whatever was saved before.
// plaintextHash is a backup history import's own integrity check,
// used instead of ptr's digest when that is how the backup verified
// it (see backupmedia.go); live attachments pass nil.
func (m *mediaStore) putAttachment(ctx context.Context, conversationRemoteID, messageRemoteID string, ptr *signalpb.AttachmentPointer, plaintextHash []byte) error {
	const q = `INSERT INTO attachment_refs
		(conversation_id, message_id, cdn_id, cdn_key, cdn_number, enc_key, digest, size, content_type, file_name, plaintext_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (conversation_id, message_id) DO UPDATE SET
			cdn_id = excluded.cdn_id, cdn_key = excluded.cdn_key, cdn_number = excluded.cdn_number,
			enc_key = excluded.enc_key, digest = excluded.digest, size = excluded.size,
			content_type = excluded.content_type, file_name = excluded.file_name, plaintext_hash = excluded.plaintext_hash`

	// A nil key, digest or hash would insert SQL NULL into a NOT NULL
	// blob column; emptyBytes keeps one missing, such as a test
	// fixture, storable without weakening the real column constraint.
	_, err := m.db.ExecContext(ctx, q, conversationRemoteID, messageRemoteID,
		ptr.GetCdnId(), ptr.GetCdnKey(), ptr.GetCdnNumber(), emptyBytes(ptr.GetKey()), emptyBytes(ptr.GetDigest()), ptr.GetSize(),
		ptr.GetContentType(), ptr.GetFileName(), emptyBytes(plaintextHash))
	if err != nil {
		return fmt.Errorf("signal: save attachment: %w", err)
	}

	return nil
}

// emptyBytes turns a nil slice into an empty, non-nil one, so it
// inserts as a blob rather than SQL NULL.
func emptyBytes(b []byte) []byte {
	if b == nil {
		return []byte{}
	}

	return b
}

// attachment returns the attachment pointer saved for a message and
// its plaintext hash, when that is how it was verified rather than a
// digest (see backupmedia.go), or found false when none was saved.
func (m *mediaStore) attachment(ctx context.Context, conversationRemoteID, messageRemoteID string) (*signalpb.AttachmentPointer, []byte, bool, error) {
	const q = `SELECT cdn_id, cdn_key, cdn_number, enc_key, digest, size, content_type, file_name, plaintext_hash
		FROM attachment_refs WHERE conversation_id = ? AND message_id = ?`

	var ptr signalpb.AttachmentPointer
	var cdnID, cdnNumber, size uint32
	var cdnKey, contentType, fileName string
	var key, digest, plaintextHash []byte

	row := m.db.QueryRowContext(ctx, q, conversationRemoteID, messageRemoteID)
	err := row.Scan(&cdnID, &cdnKey, &cdnNumber, &key, &digest, &size, &contentType, &fileName, &plaintextHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("signal: load attachment: %w", err)
	}

	ptr.AttachmentIdentifier = &signalpb.AttachmentPointer_CdnKey{CdnKey: cdnKey}
	if cdnID != 0 {
		ptr.AttachmentIdentifier = &signalpb.AttachmentPointer_CdnId{CdnId: uint64(cdnID)}
	}
	// An empty digest or hash came back from emptyBytes turning a nil
	// write into a storable blob (see putAttachment); nil-ing it back
	// out here keeps the "which integrity check was used" distinction
	// DownloadAttachmentWithPointer makes on a nil digest.
	ptr.Key, ptr.Digest, ptr.Size = key, nilIfEmpty(digest), &size
	ptr.CdnNumber, ptr.ContentType, ptr.FileName = &cdnNumber, &contentType, &fileName

	return &ptr, nilIfEmpty(plaintextHash), true, nil
}

// nilIfEmpty turns an empty, non-nil slice back into nil, undoing
// emptyBytes for a value a caller tells "set" from "nil" apart by.
func nilIfEmpty(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}

	return b
}

// putMessageMeta saves a message's server GUID and report-spam token,
// replacing whatever was saved before.
func (m *mediaStore) putMessageMeta(ctx context.Context, conversationRemoteID, messageRemoteID, serverGUID string, reportToken []byte) error {
	const q = `INSERT INTO message_meta (conversation_id, message_id, server_guid, report_token) VALUES (?, ?, ?, ?)
		ON CONFLICT (conversation_id, message_id) DO UPDATE SET server_guid = excluded.server_guid, report_token = excluded.report_token`

	if _, err := m.db.ExecContext(ctx, q, conversationRemoteID, messageRemoteID, serverGUID, emptyBytes(reportToken)); err != nil {
		return fmt.Errorf("signal: save message metadata: %w", err)
	}

	return nil
}

// messageMeta returns a message's saved server GUID and report-spam
// token, or found false when none was saved for it.
func (m *mediaStore) messageMeta(ctx context.Context, conversationRemoteID, messageRemoteID string) (serverGUID string, reportToken []byte, found bool, err error) {
	const q = `SELECT server_guid, report_token FROM message_meta WHERE conversation_id = ? AND message_id = ?`

	row := m.db.QueryRowContext(ctx, q, conversationRemoteID, messageRemoteID)
	if err := row.Scan(&serverGUID, &reportToken); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, false, nil
		}

		return "", nil, false, fmt.Errorf("signal: load message metadata: %w", err)
	}

	return serverGUID, reportToken, true, nil
}

// incomingMeta is one incoming message's own server GUID and
// report-spam token, as recentIncoming lists them.
type incomingMeta struct {
	messageID   string
	serverGUID  string
	reportToken []byte
}

// recentIncoming lists conversationRemoteID's most recently saved
// incoming messages, newest first, up to limit of them: MarkRead's
// own source of which senders and timestamps to send a read receipt
// for, and ReportSpam's own source of which server GUIDs to report.
// message_meta holds only incoming originals (see events.go's
// rememberMessageMeta), so ordering by its own insertion order is
// ordering by recency.
func (m *mediaStore) recentIncoming(ctx context.Context, conversationRemoteID string, limit int) ([]incomingMeta, error) {
	const q = `SELECT message_id, server_guid, report_token FROM message_meta
		WHERE conversation_id = ? ORDER BY rowid DESC LIMIT ?`

	rows, err := m.db.QueryContext(ctx, q, conversationRemoteID, limit)
	if err != nil {
		return nil, fmt.Errorf("signal: load recent messages: %w", err)
	}
	defer rows.Close()

	var metas []incomingMeta
	for rows.Next() {
		var meta incomingMeta
		if err := rows.Scan(&meta.messageID, &meta.serverGUID, &meta.reportToken); err != nil {
			return nil, fmt.Errorf("signal: load recent messages: %w", err)
		}
		metas = append(metas, meta)
	}

	return metas, rows.Err()
}
