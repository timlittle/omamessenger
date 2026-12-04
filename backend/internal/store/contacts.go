package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// contactColumns lists the columns scanContact reads, in order.
const contactColumns = `account_id,remote_id,name`

// ErrInvalidContact reports a contact without an account id or remote
// id, or a remote id past domain.MaxRemoteIDLength.
var ErrInvalidContact = errors.New("contact needs accountId and a remoteId within the length limit")

// UpsertContact records a contact, or renames an existing one.
func (s *Store) UpsertContact(ctx context.Context, c domain.Contact) error {
	if !domain.ValidContact(c) {
		return fmt.Errorf("store: upsert contact: %w", ErrInvalidContact)
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO contacts(`+contactColumns+`) VALUES(?,?,?)
		ON CONFLICT(account_id,remote_id) DO UPDATE SET name=excluded.name`,
		c.AccountID, c.RemoteID, c.Name)

	return wrap("upsert contact", err)
}

// Contact returns one contact of an account, or not found for a row
// with an oversized id.
func (s *Store) Contact(ctx context.Context, accountID, remoteID string) (domain.Contact, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+contactColumns+` FROM contacts
		WHERE account_id=? AND remote_id=?`, accountID, remoteID)
	c, err := scanContact(row)
	if err == nil && oversizedContactID(c) {
		return domain.Contact{}, wrap("contact", domain.ErrNotFound)
	}

	return c, wrap("contact", err)
}

// Contacts returns an account's contacts whose name contains query,
// ignoring case, ordered by name, capped at domain.MaxContactResults:
// a service's own contact sync fully controls how many contacts an
// account ends up with, with no limit of its own.
func (s *Store) Contacts(ctx context.Context, accountID, query string) ([]domain.Contact, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+contactColumns+` FROM contacts
		WHERE account_id=? AND name LIKE ? ESCAPE '\' ORDER BY name COLLATE NOCASE LIMIT ?`,
		accountID, likePattern(query), domain.MaxContactResults)
	if err != nil {
		return nil, wrap("contacts", err)
	}

	contacts, err := scanAll(rows, scanContact)
	if err != nil {
		return nil, wrap("contacts", err)
	}
	// Drop a legacy row with an oversized id rather than failing the list.
	contacts = slices.DeleteFunc(contacts, oversizedContactID)

	return contacts, nil
}

// oversizedContactID reports whether a row left by an older release
// has an over-long or NUL-holding RemoteID, mirroring messages' own
// oversizedID: a migration should already have cleared it, but a read
// never trusts that alone (see docs/decisions.md).
func oversizedContactID(c domain.Contact) bool {
	return !domain.ValidContact(c)
}

// scanContact reads one row selected with contactColumns, re-applying the
// display-name cap in case the row predates it.
func scanContact(row scanner) (domain.Contact, error) {
	var c domain.Contact
	if err := row.Scan(&c.AccountID, &c.RemoteID, &c.Name); err != nil {
		return c, err
	}

	c.Name = domain.CapDisplayName(c.Name)

	return c, nil
}
