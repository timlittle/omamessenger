// live_organize_test.go covers archive and pin changes made on another
// device or client reaching this connector live: tg.UpdateFolderPeers,
// tg.UpdateDialogPinned and tg.UpdatePinnedDialogs. Before this, only a
// fresh dialog sync ever reported pinned or archived state, so a change
// made elsewhere never reached a running helper until its next restart.
package telegram

import (
	"slices"
	"testing"

	"github.com/gotd/td/tg"

	"github.com/timlittle/omamessenger/backend/internal/connector/connectortest"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestFolderPeersChanged_ReportsArchiveAndUnarchiveKeepingPinned
// confirms a folder move reports the combined state, keeping whatever
// pinned flag was last known rather than clobbering it with false.
func TestFolderPeersChanged_ReportsArchiveAndUnarchiveKeepingPinned(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")
	c.recordOrganized("user:42:99", true, false)

	c.folderPeersChanged(t.Context(), &sink, &tg.UpdateFolderPeers{
		FolderPeers: []tg.FolderPeer{{Peer: &tg.PeerUser{UserID: 42}, FolderID: archiveFolderID}},
	})

	want := []string{"organized user:42:99 true true"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}

	c.folderPeersChanged(t.Context(), &sink, &tg.UpdateFolderPeers{
		FolderPeers: []tg.FolderPeer{{Peer: &tg.PeerUser{UserID: 42}, FolderID: 0}},
	})

	want = []string{"organized user:42:99 true true", "organized user:42:99 true false"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

// TestFolderPeersChanged_IgnoresAnUnlearnedPeer confirms a folder move
// for a peer this connector has not resolved is dropped, the same way
// every other live update is.
func TestFolderPeersChanged_IgnoresAnUnlearnedPeer(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")

	c.folderPeersChanged(t.Context(), &sink, &tg.UpdateFolderPeers{
		FolderPeers: []tg.FolderPeer{{Peer: &tg.PeerUser{UserID: 42}, FolderID: archiveFolderID}},
	})

	if got := sink.Lines(); len(got) != 0 {
		t.Errorf("events = %q, want none", got)
	}
}

// TestDialogPinnedChanged_ReportsPinAndUnpinKeepingArchived confirms a
// single dialog's pin change reports the combined state, keeping
// whatever archived flag was last known.
func TestDialogPinnedChanged_ReportsPinAndUnpinKeepingArchived(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")
	c.recordOrganized("user:42:99", false, true)

	c.dialogPinnedChanged(t.Context(), &sink, &tg.UpdateDialogPinned{
		Pinned: true, Peer: &tg.DialogPeer{Peer: &tg.PeerUser{UserID: 42}},
	})

	want := []string{"organized user:42:99 true true"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

// TestDialogPinnedChanged_IgnoresAPeerFolder confirms an update naming
// a whole peer folder rather than one chat (tg.DialogPeerFolder) is
// dropped, since it names no single conversation to report.
func TestDialogPinnedChanged_IgnoresAPeerFolder(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")

	c.dialogPinnedChanged(t.Context(), &sink, &tg.UpdateDialogPinned{
		Pinned: true, Peer: &tg.DialogPeerFolder{FolderID: 1},
	})

	if got := sink.Lines(); len(got) != 0 {
		t.Errorf("events = %q, want none", got)
	}
}

// TestPinnedDialogsChanged_ReplacesTheFolderSOrder confirms Telegram's
// full replacement of a folder's pinned order pins every dialog named
// in it and unpins every other dialog this connector already knew was
// in that same folder, without touching a dialog's archived flag.
func TestPinnedDialogsChanged_ReplacesTheFolderSOrder(t *testing.T) {
	t.Parallel()

	var sink connectortest.Sink
	c := New(domain.Account{ID: "tg"}, "")
	c.learn("user:42:99")
	c.learn("chat:7")
	c.recordOrganized("user:42:99", true, false)
	c.recordOrganized("chat:7", false, false)

	update := &tg.UpdatePinnedDialogs{}
	update.SetOrder([]tg.DialogPeerClass{&tg.DialogPeer{Peer: &tg.PeerChat{ChatID: 7}}})
	c.pinnedDialogsChanged(t.Context(), &sink, update)

	want := []string{"organized chat:7 true false", "organized user:42:99 false false"}
	if got := sink.Lines(); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}
