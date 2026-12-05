package whatsapp

// fetch_sender_test.go covers CheckMediaSender, FetchMediaAs's own
// sender check run on its own for a caller about to serve an
// already-cached copy of a reference without downloading it again
// (see fetch.go). Kept separate from fetch_test.go's own download
// mechanics tests to stay within this codebase's file-length limit.

import (
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestCheckMediaSender_FailsWhenNotConnected confirms CheckMediaSender
// surfaces errNotConnected the same way FetchMediaAs does, rather than
// silently reporting a mismatch, when there is no session to check
// against at all.
func TestCheckMediaSender_FailsWhenNotConnected(t *testing.T) {
	t.Parallel()

	c := New(domain.Account{ID: "wa-1"}, t.TempDir())

	_, err := c.CheckMediaSender(t.Context(), directChat, "msg-1", "mallory")
	if !errors.Is(err, errNotConnected) {
		t.Errorf("CheckMediaSender = %v, want errNotConnected", err)
	}
}

// TestCheckMediaSender_FailsWithoutAMediaStore confirms CheckMediaSender
// also reports errNotConnected for a connector wired without a media
// store, the same case FetchMediaAs refuses before it ever reaches the
// sender check.
func TestCheckMediaSender_FailsWithoutAMediaStore(t *testing.T) {
	t.Parallel()

	_, _, c := connectedFixture(t)

	ok, err := c.CheckMediaSender(t.Context(), directChat, "msg-1", "mallory")
	if !errors.Is(err, errNotConnected) {
		t.Errorf("CheckMediaSender = %v, %v, want errNotConnected", ok, err)
	}
}

// TestCheckMediaSender_FalseForAMismatchedSender confirms CheckMediaSender
// reports false, nil - never downloading anything - for exactly the
// reference FetchMediaAs would have refused as domain.ErrNotFound.
func TestCheckMediaSender_FalseForAMismatchedSender(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)
	bob := types.NewJID("15551112222", types.DefaultUserServer)
	if err := media.put(t.Context(), groupChat.RemoteID, "msg-1", savedRef()); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "msg-1", messageKey{senderID: remoteID(bob), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	ok, err := c.CheckMediaSender(t.Context(), groupChat, "msg-1", "mallory")
	if err != nil || ok {
		t.Errorf("CheckMediaSender = %v, %v, want false, nil for a mismatched sender", ok, err)
	}
	if len(dev.downloadCalls) != 0 {
		t.Errorf("downloadCalls = %+v, want nothing downloaded by a sender check", dev.downloadCalls)
	}
}

// TestCheckMediaSender_TrueForAnAgreeingSender confirms CheckMediaSender
// reports true, nil for exactly the reference FetchMediaAs would have
// downloaded, again without downloading anything itself.
func TestCheckMediaSender_TrueForAnAgreeingSender(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)
	bob := types.NewJID("15551112222", types.DefaultUserServer)
	if err := media.put(t.Context(), groupChat.RemoteID, "msg-1", savedRef()); err != nil {
		t.Fatal(err)
	}
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "msg-1", messageKey{senderID: remoteID(bob), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	ok, err := c.CheckMediaSender(t.Context(), groupChat, "msg-1", remoteID(bob))
	if err != nil || !ok {
		t.Errorf("CheckMediaSender = %v, %v, want true, nil for an agreeing sender", ok, err)
	}
	if len(dev.downloadCalls) != 0 {
		t.Errorf("downloadCalls = %+v, want nothing downloaded by a sender check", dev.downloadCalls)
	}
}
