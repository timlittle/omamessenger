package connector_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestNewManager_RejectsInvalidConnectors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		connectors []connector.Connector
	}{
		{"nil connector", []connector.Connector{nil}},
		{"empty account id", []connector.Connector{&fakeConnector{}}},
		{"duplicate account", []connector.Connector{&fakeConnector{id: "a"}, &fakeConnector{id: "a"}}},
	}

	for _, tt := range tests {
		if _, err := connector.NewManager(tt.connectors...); err == nil {
			t.Errorf("%s: NewManager succeeded", tt.name)
		}
	}
}

func TestRegister_RecordsEveryInitialAccount(t *testing.T) {
	t.Parallel()

	m, err := connector.NewManager(&fakeConnector{id: "a"}, &fakeConnector{id: "b"})
	if err != nil {
		t.Fatal(err)
	}

	accounts := &accountList{}
	if err := m.Register(t.Context(), accounts); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(accounts.ids, []string{"a", "b"}) {
		t.Errorf("recorded accounts = %v, want [a b]", accounts.ids)
	}
}

// TestRegister_RunsBeforeStartLaunchesAnything confirms a caller can
// register every initial account, such as before it starts serving
// requests that list them, without that also launching the connectors:
// main.go relies on this gap to keep the first accounts.list reply from
// racing a connector that settles before Start is even called.
func TestRegister_RunsBeforeStartLaunchesAnything(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 1)
	c := &fakeConnector{id: "a", run: func(ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		return nil
	}}

	m, err := connector.NewManager(c)
	if err != nil {
		t.Fatal(err)
	}

	if err := m.Register(t.Context(), &accountList{}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-started:
		t.Fatal("Register launched a connector; want it to only record the account")
	default:
	}

	ctx, cancel := context.WithCancel(t.Context())
	if err := m.Start(ctx, &connectortest.Sink{}); err != nil {
		t.Fatal(err)
	}

	<-started
	cancel()
	m.Wait()
}

// stopManager registers a cleanup that cancels ctx and waits for m to
// stop, for a test whose only remaining step once its assertions pass
// is to shut the manager down.
func stopManager(t *testing.T, cancel context.CancelFunc, m *connector.Manager) {
	t.Helper()

	t.Cleanup(func() {
		cancel()
		m.Wait()
	})
}

func TestRegister_FailsWhenAccountCannotBeRecorded(t *testing.T) {
	t.Parallel()

	m, err := connector.NewManager(&fakeConnector{id: "a"})
	if err != nil {
		t.Fatal(err)
	}

	if err := m.Register(t.Context(), &accountList{err: errBroken}); !errors.Is(err, errBroken) {
		t.Fatalf("Register = %v, want errBroken", err)
	}
}

func TestSend_RoutesByAccount(t *testing.T) {
	t.Parallel()

	a, b := &fakeConnector{id: "a"}, &fakeConnector{id: "b"}
	ctx, cancel := context.WithCancel(t.Context())
	m, _ := startManager(t, ctx, a, b)
	stopManager(t, cancel, m)

	if err := m.Send(ctx, domain.Conversation{AccountID: "b"}, domain.Message{ID: "m1"}); err != nil {
		t.Fatal(err)
	}

	if len(a.sent) != 0 || !slices.Equal(b.sent, []string{"m1"}) {
		t.Errorf("sent a=%v b=%v, want only b=[m1]", a.sent, b.sent)
	}

	if err := m.MarkRead(ctx, domain.Conversation{AccountID: "a"}); err != nil {
		t.Errorf("MarkRead = %v", err)
	}

	for _, err := range []error{
		m.Send(ctx, domain.Conversation{AccountID: "x"}, domain.Message{}),
		m.MarkRead(ctx, domain.Conversation{AccountID: "x"}),
	} {
		if !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("unknown account = %v, want ErrNoConnector", err)
		}
	}
}

func TestAdd_RunsAConnectorWhileTheManagerRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		m, _ := startManager(t, ctx)
		stopManager(t, cancel, m)

		started := make(chan struct{})
		added := &fakeConnector{id: "b", run: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return nil
		}}
		if err := m.Add(ctx, added); err != nil {
			t.Fatal(err)
		}
		<-started

		if err := m.Send(ctx, domain.Conversation{AccountID: "b"}, domain.Message{ID: "m1"}); err != nil {
			t.Errorf("Send to the added account = %v", err)
		}

		if err := m.Add(ctx, &fakeConnector{id: "b"}); !errors.Is(err, connector.ErrDuplicateAccount) {
			t.Errorf("adding the same account again = %v, want ErrDuplicateAccount", err)
		}
	})
}

func TestRemove_StopsOnlyThatConnector(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		stopped := make(chan string, 2)
		connectorFor := func(id string) *fakeConnector {
			return &fakeConnector{id: id, run: func(ctx context.Context) error {
				<-ctx.Done()
				stopped <- id
				return nil
			}}
		}
		m, _ := startManager(t, ctx, connectorFor("a"), connectorFor("b"))
		stopManager(t, cancel, m)
		synctest.Wait()

		if err := m.Remove(ctx, "a"); err != nil {
			t.Fatal(err)
		}

		if got := <-stopped; got != "a" {
			t.Errorf("stopped %q, want a", got)
		}

		if err := m.Send(ctx, domain.Conversation{AccountID: "a"}, domain.Message{}); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("Send to a removed account = %v, want ErrNoConnector", err)
		}

		if err := m.Remove(ctx, "a"); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("removing it twice = %v, want ErrNoConnector", err)
		}
	})
}

func TestRemove_LogsOutAConnectorThatSupportsItBeforeStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withLogout{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg)
		stopManager(t, cancel, m)
		synctest.Wait()

		if err := m.Remove(ctx, "tg"); err != nil {
			t.Fatal(err)
		}

		if !tg.loggedOut {
			t.Error("Remove did not call Logout on a connector that supports it")
		}
	})
}

func TestRemove_IgnoresALogoutFailureAndStillStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withLogout{fakeConnector: fakeConnector{id: "tg"}, logoutErr: errors.New("offline")}
		m, _ := startManager(t, ctx, tg)
		stopManager(t, cancel, m)
		synctest.Wait()

		if err := m.Remove(ctx, "tg"); err != nil {
			t.Fatalf("Remove = %v, want nil even when Logout fails", err)
		}
	})
}

func TestSubmitAuth_ReachesConnectorsThatSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &signingIn{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if err := m.SubmitAuth(ctx, "tg", "code", "12345"); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(tg.answers, []string{"code=12345"}) {
			t.Errorf("answers = %v", tg.answers)
		}

		if err := m.SubmitAuth(ctx, "plain", "code", "1"); !errors.Is(err, connector.ErrNoAuthentication) {
			t.Errorf("SubmitAuth to a connector that does not sign in = %v", err)
		}

		if err := m.SubmitAuth(ctx, "nobody", "code", "1"); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("SubmitAuth to an unknown account = %v", err)
		}
	})
}

func TestLoadOlder_AsksConnectorsThatKeepHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withHistory{fakeConnector: fakeConnector{id: "tg"}, count: 3}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if n, err := m.LoadOlder(ctx, domain.Conversation{AccountID: "tg"}, "40", 30); err != nil || n != 3 {
			t.Errorf("LoadOlder = %d, %v; want 3", n, err)
		}

		if !slices.Equal(tg.from, []string{"40"}) {
			t.Errorf("loaded from %v, want [40]", tg.from)
		}

		if n, err := m.LoadOlder(ctx, domain.Conversation{AccountID: "plain"}, "40", 30); err != nil || n != 0 {
			t.Errorf("LoadOlder from a connector without history = %d, %v; want nothing", n, err)
		}

		if _, err := m.LoadOlder(ctx, domain.Conversation{AccountID: "nobody"}, "40", 30); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("LoadOlder for an unknown account = %v", err)
		}
	})
}

func TestRefreshMessages_AsksConnectorsThatKeepHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withRefresh{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if err := m.RefreshMessages(ctx, domain.Conversation{AccountID: "tg"}, []string{"1", "2"}); err != nil {
			t.Fatal(err)
		}

		if want := [][]string{{"1", "2"}}; !slices.EqualFunc(tg.asked, want, slices.Equal) {
			t.Errorf("asked %v, want %v", tg.asked, want)
		}

		if err := m.RefreshMessages(ctx, domain.Conversation{AccountID: "plain"}, []string{"1"}); err != nil {
			t.Errorf("RefreshMessages on a connector without it = %v, want nothing", err)
		}

		if err := m.RefreshMessages(ctx, domain.Conversation{AccountID: "nobody"}, []string{"1"}); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("RefreshMessages for an unknown account = %v", err)
		}
	})
}

func TestSetPinned_AsksConnectorsThatOrganize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withOrganizer{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if err := m.SetPinned(ctx, domain.Conversation{AccountID: "tg"}, true); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(tg.pinned, []bool{true}) {
			t.Errorf("pinned %v, want [true]", tg.pinned)
		}

		if err := m.SetPinned(ctx, domain.Conversation{AccountID: "plain"}, true); err != nil {
			t.Errorf("SetPinned on a connector that does not organize = %v, want nothing", err)
		}

		if err := m.SetPinned(ctx, domain.Conversation{AccountID: "nobody"}, true); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("SetPinned for an unknown account = %v", err)
		}
	})
}

func TestSetArchived_AsksConnectorsThatOrganize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withOrganizer{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if err := m.SetArchived(ctx, domain.Conversation{AccountID: "tg"}, true); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(tg.archived, []bool{true}) {
			t.Errorf("archived %v, want [true]", tg.archived)
		}

		if err := m.SetArchived(ctx, domain.Conversation{AccountID: "plain"}, true); err != nil {
			t.Errorf("SetArchived on a connector that does not organize = %v, want nothing", err)
		}

		if err := m.SetArchived(ctx, domain.Conversation{AccountID: "nobody"}, true); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("SetArchived for an unknown account = %v", err)
		}
	})
}

func TestArchiveUnpins_ReportsWhicheverTheConnectorSays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		wa := &withArchiveUnpinner{withOrganizer: withOrganizer{fakeConnector: fakeConnector{id: "wa"}}}
		tg := &withOrganizer{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, wa, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if !m.ArchiveUnpins("wa") {
			t.Error("ArchiveUnpins(wa) = false, want true")
		}

		if m.ArchiveUnpins("tg") {
			t.Error("ArchiveUnpins(tg) = true, want false: it organizes but does not unpin on archive")
		}

		if m.ArchiveUnpins("plain") {
			t.Error("ArchiveUnpins(plain) = true, want false: it does not organize at all")
		}

		if m.ArchiveUnpins("nobody") {
			t.Error("ArchiveUnpins(nobody) = true, want false: no connector is running for it")
		}
	})
}

func TestEditMessage_AsksConnectorsThatSupportEditing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withEditor{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		mentions := []domain.Mention{{UserID: "u1", Name: "Ben", Offset: 0, Length: 3}}
		if err := m.EditMessage(ctx, domain.Conversation{AccountID: "tg"}, "40", "hi there", mentions); err != nil {
			t.Fatal(err)
		}
		if want := []string{`40 "hi there" [{u1 Ben 0 3}]`}; !slices.Equal(tg.edited, want) {
			t.Errorf("edited %v, want %v", tg.edited, want)
		}

		if err := m.EditMessage(ctx, domain.Conversation{AccountID: "plain"}, "40", "hi", nil); !errors.Is(err, connector.ErrNoEditor) {
			t.Errorf("EditMessage on a connector without editing = %v, want ErrNoEditor", err)
		}

		if err := m.EditMessage(ctx, domain.Conversation{AccountID: "nobody"}, "40", "hi", nil); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("EditMessage for an unknown account = %v", err)
		}
	})
}

func TestFetchMedia_AsksConnectorsThatDownloadMedia(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tg := &withMedia{fakeConnector: fakeConnector{id: "tg"}}
		m, _ := startManager(t, ctx, tg, &fakeConnector{id: "plain"})
		stopManager(t, cancel, m)

		if err := m.FetchMedia(ctx, domain.Conversation{AccountID: "tg"}, "40", "alex", connector.MediaDestination{Path: "/tmp/x.part"}); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(tg.fetched, []string{"40 /tmp/x.part"}) {
			t.Errorf("fetched %v", tg.fetched)
		}

		if err := m.FetchMedia(ctx, domain.Conversation{AccountID: "plain"}, "40", "alex", connector.MediaDestination{Path: "/tmp/x"}); !errors.Is(err, connector.ErrNoMedia) {
			t.Errorf("FetchMedia from a connector without media = %v, want ErrNoMedia", err)
		}

		if err := m.FetchMedia(ctx, domain.Conversation{AccountID: "nobody"}, "40", "alex", connector.MediaDestination{Path: "/tmp/x"}); !errors.Is(err, connector.ErrNoConnector) {
			t.Errorf("FetchMedia for an unknown account = %v", err)
		}
	})
}

// TestFetchMedia_PrefersFetchMediaAsOverFetchMedia confirms a connector
// that needs the app's own record of a message's sender to check
// against its own cached key (see SenderMediaFetcher) is asked through
// FetchMediaAs, not the plain FetchMedia every MediaFetcher implements.
func TestFetchMedia_PrefersFetchMediaAsOverFetchMedia(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		wa := &withSenderMediaFetcher{withMedia: withMedia{fakeConnector: fakeConnector{id: "wa"}}}
		m, _ := startManager(t, ctx, wa)
		stopManager(t, cancel, m)

		if err := m.FetchMedia(ctx, domain.Conversation{AccountID: "wa"}, "40", "alex", connector.MediaDestination{Path: "/tmp/x"}); err != nil {
			t.Fatal(err)
		}

		if !slices.Equal(wa.fetchedAs, []string{"40 alex /tmp/x"}) {
			t.Errorf("fetchedAs = %v, want FetchMediaAs to have been called", wa.fetchedAs)
		}
		if len(wa.fetched) != 0 {
			t.Errorf("fetched = %v, want FetchMedia never called", wa.fetched)
		}
	})
}

func TestAdd_GivesUpWhenTheManagerIsNotRunning(t *testing.T) {
	t.Parallel()

	m, err := connector.NewManager()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := m.Add(ctx, &fakeConnector{id: "a"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Add before Start = %v, want context.Canceled", err)
	}

	if err := m.Add(ctx, nil); err == nil {
		t.Error("Add(nil) succeeded")
	}
}
