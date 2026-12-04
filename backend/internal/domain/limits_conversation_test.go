package domain_test

// limits_conversation_test.go covers domain.ValidConversation, kept
// apart from limits_test.go the same way limits_messageid_test.go
// already is: this checks a conversation can be stored at all, not a
// field capped in place.

import (
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestValidConversation_AcceptsAccountRemoteIDAndTitle confirms a
// conversation carrying all three required fields passes.
func TestValidConversation_AcceptsAccountRemoteIDAndTitle(t *testing.T) {
	t.Parallel()

	c := domain.Conversation{AccountID: "acc1", RemoteID: "r1", Title: "Alex"}
	if !domain.ValidConversation(c) {
		t.Errorf("ValidConversation(%+v) = false, want true", c)
	}
}

// TestValidConversation_RejectsMissingField confirms a conversation
// missing any one of AccountID, RemoteID or Title is rejected: the
// store cannot key a conversation, and every later message for it,
// without all three.
func TestValidConversation_RejectsMissingField(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		c    domain.Conversation
	}{
		{"missing account", domain.Conversation{RemoteID: "r1", Title: "Alex"}},
		{"missing remote id", domain.Conversation{AccountID: "acc1", Title: "Alex"}},
		{"missing title", domain.Conversation{AccountID: "acc1", RemoteID: "r1"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if domain.ValidConversation(tt.c) {
				t.Errorf("ValidConversation(%+v) = true, want false", tt.c)
			}
		})
	}
}

// TestValidConversation_RejectsOversizedRemoteID confirms a chat id
// past MaxRemoteIDLength is rejected, the same as whatsmeow's own JID
// parsing would let a hostile or corrupt chat report grow a remote id
// well past any real chat's.
func TestValidConversation_RejectsOversizedRemoteID(t *testing.T) {
	t.Parallel()

	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1) + "@s.whatsapp.net"
	c := domain.Conversation{AccountID: "acc1", RemoteID: huge, Title: "Alex"}
	if domain.ValidConversation(c) {
		t.Errorf("ValidConversation(%+v) = true, want false", c)
	}
}

// TestValidConversation_RejectsRemoteIDWithANULOrMultibyteOverflow
// confirms the same rejection reaches a remote id SQLite's own
// length() would miss: a NUL-led id, and a multi-byte id that sits at
// MaxRemoteIDLength by character count but runs well past it in
// bytes (see docs/decisions.md).
func TestValidConversation_RejectsRemoteIDWithANULOrMultibyteOverflow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		remoteID string
	}{
		{"NUL-led", "\x00" + strings.Repeat("9", 1000)},
		{"multibyte overflow", strings.Repeat("é", domain.MaxRemoteIDLength)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := domain.Conversation{AccountID: "acc1", RemoteID: tt.remoteID, Title: "Alex"}
			if domain.ValidConversation(c) {
				t.Errorf("ValidConversation(%+v) = true, want false", c)
			}
		})
	}
}

// TestValidContact_AcceptsAccountAndRemoteID confirms a contact
// carrying both required fields passes.
func TestValidContact_AcceptsAccountAndRemoteID(t *testing.T) {
	t.Parallel()

	c := domain.Contact{AccountID: "acc1", RemoteID: "r1", Name: "Alex"}
	if !domain.ValidContact(c) {
		t.Errorf("ValidContact(%+v) = false, want true", c)
	}
}

// TestValidContact_RejectsMissingFieldOrOversizedRemoteID confirms a
// contact missing its account id or remote id, or whose remote id runs
// past MaxRemoteIDLength, is rejected.
func TestValidContact_RejectsMissingFieldOrOversizedRemoteID(t *testing.T) {
	t.Parallel()

	huge := strings.Repeat("9", domain.MaxRemoteIDLength+1)
	tests := []struct {
		name string
		c    domain.Contact
	}{
		{"missing account", domain.Contact{RemoteID: "r1", Name: "Alex"}},
		{"missing remote id", domain.Contact{AccountID: "acc1", Name: "Alex"}},
		{"oversized remote id", domain.Contact{AccountID: "acc1", RemoteID: huge, Name: "Alex"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if domain.ValidContact(tt.c) {
				t.Errorf("ValidContact(%+v) = true, want false", tt.c)
			}
		})
	}
}

// TestValidContact_RejectsRemoteIDWithANULOrMultibyteOverflow mirrors
// TestValidConversation_RejectsRemoteIDWithANULOrMultibyteOverflow
// for a contact's own remote id.
func TestValidContact_RejectsRemoteIDWithANULOrMultibyteOverflow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		remoteID string
	}{
		{"NUL-led", "\x00" + strings.Repeat("9", 1000)},
		{"multibyte overflow", strings.Repeat("é", domain.MaxRemoteIDLength)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := domain.Contact{AccountID: "acc1", RemoteID: tt.remoteID, Name: "Alex"}
			if domain.ValidContact(c) {
				t.Errorf("ValidContact(%+v) = true, want false", c)
			}
		})
	}
}

// TestHasText checks the rule the store applies to every message: a
// message without text is refused, so a connector must give one.
func TestHasText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		m    domain.Message
		want bool
	}{
		{"text", domain.Message{Text: "hi"}, true},
		{"placeholder", domain.Message{Text: domain.MediaPlaceholder(domain.MediaPhoto)}, true},
		{"empty", domain.Message{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := domain.HasText(tt.m); got != tt.want {
				t.Errorf("HasText() = %t, want %t", got, tt.want)
			}
		})
	}
}
