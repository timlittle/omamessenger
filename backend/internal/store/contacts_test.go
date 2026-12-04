package store_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

func TestUpsertContact_RenamesExisting(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	for _, name := range []string{"Alice Smith", "Alice Cooper"} {
		if err := s.UpsertContact(ctx, domain.Contact{AccountID: "wa", RemoteID: "1", Name: name}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Contact(ctx, "wa", "1")
	if err != nil || got.Name != "Alice Cooper" {
		t.Fatalf("Contact = %+v, %v", got, err)
	}

	if _, err := s.Contact(ctx, "wa", "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Contact(missing) = %v, want ErrNotFound", err)
	}
}

func TestContacts_SearchIgnoresCaseAndSortsByName(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	for _, c := range []domain.Contact{
		{AccountID: "wa", RemoteID: "3", Name: "Zara Khan"},
		{AccountID: "wa", RemoteID: "2", Name: "alice Jones"},
		{AccountID: "wa", RemoteID: "1", Name: "Alice Cooper"},
	} {
		if err := s.UpsertContact(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		query string
		want  []string
	}{
		{"ALICE", []string{"Alice Cooper", "alice Jones"}},
		{"", []string{"Alice Cooper", "alice Jones", "Zara Khan"}},
		{"%", []string{}},
	}

	for _, tt := range tests {
		contacts, err := s.Contacts(ctx, "wa", tt.query)
		if err != nil {
			t.Fatal(err)
		}

		names := []string{}
		for _, c := range contacts {
			names = append(names, c.Name)
		}

		if !slices.Equal(names, tt.want) {
			t.Errorf("Contacts(%q) = %v, want %v", tt.query, names, tt.want)
		}
	}
}

// TestContacts_CapsAnOversizedResultSet reproduces an account whose
// synced contact count, fully controlled by the service's own sync,
// has no limit of its own: Contacts must never return more than
// domain.MaxContactResults at once, however many a search matches.
func TestContacts_CapsAnOversizedResultSet(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	for i := 0; i < domain.MaxContactResults+50; i++ {
		c := domain.Contact{AccountID: "wa", RemoteID: fmt.Sprintf("%d", i), Name: fmt.Sprintf("Contact %04d", i)}
		if err := s.UpsertContact(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	contacts, err := s.Contacts(ctx, "wa", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(contacts) != domain.MaxContactResults {
		t.Errorf("Contacts returned %d, want exactly %d", len(contacts), domain.MaxContactResults)
	}
}

// TestContact_CapsAStoredNameOnRead confirms a contact's own Name,
// stored uncapped by a release before domain.MaxDisplayNameLength
// existed - or by any other path that skips the app layer's own
// CapDisplayName call (see app.Ingest.Contact) - is capped on every
// read, from both Contact and Contacts.
func TestContact_CapsAStoredNameOnRead(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	huge := strings.Repeat("x", domain.MaxDisplayNameLength+1)
	if err := s.UpsertContact(ctx, domain.Contact{AccountID: "wa", RemoteID: "1", Name: huge}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Contact(ctx, "wa", "1")
	if err != nil {
		t.Fatalf("Contact: %v", err)
	}
	if domain.UTF16Len(got.Name) != domain.MaxDisplayNameLength {
		t.Errorf("Contact.Name length = %d, want %d", domain.UTF16Len(got.Name), domain.MaxDisplayNameLength)
	}

	contacts, err := s.Contacts(ctx, "wa", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(contacts) != 1 || domain.UTF16Len(contacts[0].Name) != domain.MaxDisplayNameLength {
		t.Errorf("Contacts()[0].Name length = %d, want %d", domain.UTF16Len(contacts[0].Name), domain.MaxDisplayNameLength)
	}
}

// TestUpsertContact_RejectsOversizedRemoteID confirms a contact whose
// remote id runs past domain.MaxRemoteIDLength is refused rather than
// stored, the same cap EnsureConversation gives a chat id.
func TestUpsertContact_RejectsOversizedRemoteID(t *testing.T) {
	t.Parallel()

	s := openStore(t)
	ctx := t.Context()
	addAccount(t, s, "wa")

	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1)
	err := s.UpsertContact(ctx, domain.Contact{AccountID: "wa", RemoteID: huge, Name: "Alex"})
	if !errors.Is(err, store.ErrInvalidContact) {
		t.Fatalf("UpsertContact(oversized remote id) = %v, want ErrInvalidContact", err)
	}

	if _, err := s.Contact(ctx, "wa", huge); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Contact(oversized remote id) = %v, want ErrNotFound", err)
	}
}
