package server_test

// Split out of methods_test.go to stay under its own line limit.

import (
	"bufio"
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

// TestMessagesList_WireBytesStayUnderBudget reproduces the security
// finding directly, through a real jsonrpc2.Conn over an in-memory
// pipe rather than domain.EncodedSize's own estimate: a flood of large
// messages must still produce a reply line that fits in
// domain.MaxMessagesPageBytes plus a small envelope on the actual
// wire, where jsonrpc2 marshals the result with HTML escaping before
// this package's own stream ever sees it.
func TestMessagesList_WireBytesStayUnderBudget(t *testing.T) {
	t.Parallel()

	db := openSeeded(t)
	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: &storeAccounts{db: db},
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{},
		Outgoing: cache.NewOutgoing(t.TempDir(), 24*time.Hour, 1<<30, storeExists(db)), Clipboard: &fakeClipboard{},
	}

	ctx := t.Context()
	text := strings.Repeat("<", domain.MaxIncomingTextLength)
	for i := range 40 {
		if _, _, err := db.AddMessage(ctx, domain.Message{
			ConversationID: "chat", RemoteID: fmt.Sprintf("r%d", i), SenderID: "them", Text: text,
			Created: int64(i), Status: domain.StatusReceived,
		}); err != nil {
			t.Fatalf("AddMessage %d: %v", i, err)
		}
	}

	srv := server.New("1.2.3", log.New(io.Discard, "", 0))
	deps.Store = db
	deps.Publisher = srv
	commands, _ := app.New(deps)

	serverSide, clientSide := net.Pipe()
	srv.Start(ctx, serverSide, commands)
	t.Cleanup(func() { _ = clientSide.Close(); srv.Wait() })

	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"messages.list","params":{"conversationId":"chat"}}` + "\n")
	if _, err := clientSide.Write(request); err != nil {
		t.Fatalf("write request: %v", err)
	}

	line, err := bufio.NewReader(clientSide).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}

	// The envelope around the messages array - id, jsonrpc version,
	// field names - is tiny and fixed; a few hundred bytes of
	// headroom is generous for it, so this still proves the array
	// itself stayed under budget.
	const envelope = 512
	if len(line) > domain.MaxMessagesPageBytes+envelope {
		t.Fatalf("reply line is %d bytes, want <= budget (%d) plus a small envelope", len(line), domain.MaxMessagesPageBytes)
	}
}
