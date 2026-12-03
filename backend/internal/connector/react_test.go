package connector_test

// Manager.React's own test sits apart from manager_test.go's other
// capability tests only to keep that file under this repository's line
// limit; it otherwise belongs there, beside Vote's and Organizer's own
// asks-the-right-connector tests (see delete_test.go for the same
// reason).

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestReact_AsksConnectorsThatSupportReactions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withReactor{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if err := m.React(ctx, domain.Conversation{AccountID: "tg"}, "40", "alice", "👍"); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(tg.reacted, []string{"40 👍"}) {
			t.Errorf("reacted %v, want [40 👍]", tg.reacted)
		}

		if err := m.React(ctx, domain.Conversation{AccountID: "plain"}, "40", "alice", "👍"); !errors.Is(err, connector.ErrNoReactions) {
			t.Errorf("React on a connector without reactions = %v, want ErrNoReactions", err)
		}

		if err := m.React(ctx, domain.Conversation{AccountID: "nobody"}, "40", "alice", "👍"); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("React for an unknown account = %v", err)
		}
	})
}

// TestReact_PrefersSenderReactor confirms React reaches ReactAs, with
// the app's own sender identity, rather than plain React, for a
// connector that implements the optional capability.
func TestReact_PrefersSenderReactor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		wa := &withSenderReactor{withReactor: withReactor{fakeConnector: fakeConnector{id: "wa"}}}
		m, _ := startManager(t, ctx, wa)
		stopManager(t, cancel, m)

		if err := m.React(ctx, domain.Conversation{AccountID: "wa"}, "40", "alice", "👍"); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(wa.reactedAs, []string{"40 alice 👍"}) {
			t.Errorf("reacted as %v, want [40 alice 👍]", wa.reactedAs)
		}
		if len(wa.reacted) != 0 {
			t.Errorf("plain React was also called: %v", wa.reacted)
		}
	})
}
