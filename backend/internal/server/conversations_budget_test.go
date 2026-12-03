package server_test

// Split out of methods_test.go to stay under its own line limit.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/cache"
	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/server"
)

// TestConversationsList_WireBytesStayUnderBudget reproduces the
// security finding directly, through a real jsonrpc2.Conn over an
// in-memory pipe rather than domain.EncodedSize's own estimate: a
// remote contact adding the account to thousands of groups, each with
// a hostile, HTML-escaping title and preview, must still produce a
// reply line that fits in domain.MaxConversationsPageBytes plus a
// small envelope on the actual wire. Pinned and unread conversations
// among them must still be in the reply, never dropped in favour of
// an older, plain one.
func TestConversationsList_WireBytesStayUnderBudget(t *testing.T) {
	t.Parallel()

	db := openSeeded(t)
	ctx := t.Context()

	const count = 5000
	hostile := strings.Repeat("<", domain.MaxDisplayNameLength)
	for i := range count {
		id := fmt.Sprintf("hostile-%d", i)
		conv := domain.Conversation{ID: id, AccountID: "wa", RemoteID: id, Title: hostile}
		if _, _, err := db.EnsureConversation(ctx, conv); err != nil {
			t.Fatalf("EnsureConversation %d: %v", i, err)
		}

		// AddHistoryMessage fills the hostile preview without counting
		// towards unread, so only the conversations below are
		// deliberately pinned or unread.
		if _, _, err := db.AddHistoryMessage(ctx, domain.Message{
			ConversationID: id, RemoteID: "r", SenderID: "them", SenderName: hostile, Text: hostile,
			Created: int64(i), Status: domain.StatusReceived,
		}); err != nil {
			t.Fatalf("AddHistoryMessage %d: %v", i, err)
		}

		if i%1000 == 0 {
			if err := db.SetPinned(ctx, id, true); err != nil {
				t.Fatalf("SetPinned %d: %v", i, err)
			}
		}
		if i%700 == 0 {
			if _, err := db.SetUnread(ctx, id, 2); err != nil {
				t.Fatalf("SetUnread %d: %v", i, err)
			}
		}
	}

	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: &storeAccounts{db: db},
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{},
		Outgoing: cache.NewOutgoing(t.TempDir(), 24*time.Hour, 1<<30, storeExists(db)), Clipboard: &fakeClipboard{},
	}

	srv := server.New("1.2.3", log.New(io.Discard, "", 0))
	deps.Store = db
	deps.Publisher = srv
	commands, _ := app.New(deps)

	serverSide, clientSide := net.Pipe()
	srv.Start(ctx, serverSide, commands)
	t.Cleanup(func() { _ = clientSide.Close(); srv.Wait() })

	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"conversations.list","params":{}}` + "\n")
	if _, err := clientSide.Write(request); err != nil {
		t.Fatalf("write request: %v", err)
	}

	line, err := bufio.NewReader(clientSide).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}

	// The envelope around the conversations array - id, jsonrpc
	// version, field names, truncated - is tiny and fixed; a few
	// hundred bytes of headroom is generous for it, so this still
	// proves the array itself stayed under budget.
	const envelope = 512
	if len(line) > domain.MaxConversationsPageBytes+envelope {
		t.Fatalf("reply line is %d bytes, want <= budget (%d) plus a small envelope", len(line), domain.MaxConversationsPageBytes)
	}

	var reply struct {
		Result struct {
			Conversations []domain.Conversation `json:"conversations"`
			Truncated     bool                  `json:"truncated"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		t.Fatalf("unmarshal reply: %v", err)
	}
	if !reply.Result.Truncated {
		t.Fatalf("truncated = false, want true for a flood of %d hostile conversations", count)
	}

	kept := map[string]bool{}
	for _, c := range reply.Result.Conversations {
		kept[c.ID] = true
	}
	for i := range count {
		if i%1000 != 0 && i%700 != 0 {
			continue
		}
		id := fmt.Sprintf("hostile-%d", i)
		if !kept[id] {
			t.Fatalf("pinned or unread conversation %s was dropped", id)
		}
	}
}
