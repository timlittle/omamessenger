package whatsapp

// Split out of live_test.go to stay under its own file-length limit:
// handleEphemeralSetting's and handleGroupInfo's own checks for a
// chat's disappearing-message timer changing live, covering both the
// direct-chat case a real client sends and the group case a security
// review found any member could otherwise forge (see live.go).

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// TestHandleMessage_ReportsADisappearingTimerChange checks that an
// EPHEMERAL_SETTING protocol message in a direct chat, which WhatsApp
// sends live whenever its disappearing timer changes, is reported
// through the sink rather than silently dropped as housekeeping.
func TestHandleMessage_ReportsADisappearingTimerChange(t *testing.T) {
	t.Parallel()

	c, dev, sink, media := handlerMediaFixture(t)

	c.handleMessage(t.Context(), sink, dev, media, &events.Message{
		Info: liveInfo(), Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: u32(604800),
		}},
	})

	if !sink.Has("timer 15551234567@s.whatsapp.net 604800") {
		t.Errorf("events = %q, want the chat's new disappearing timer reported", sink.Lines())
	}
}

// TestHandleMessage_IgnoresAGroupEphemeralSetting checks that a
// security review's finding stays fixed: whatsmeow's own send.go says
// groups never use EPHEMERAL_SETTING, so one carrying a group chat is
// never a real client's own change - any member could otherwise send
// one to secretly set the timer this app applies to the user's own
// sends in that group. Group timers come only from events.GroupInfo
// (see handleGroupInfo, tested below).
func TestHandleMessage_IgnoresAGroupEphemeralSetting(t *testing.T) {
	t.Parallel()

	c, dev, sink, media := handlerMediaFixture(t)
	group := types.NewJID("12345-1600000000", types.GroupServer)

	c.handleMessage(t.Context(), sink, dev, media, &events.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: liveInfo().Sender, IsGroup: true}, ID: "M1", Timestamp: time.Unix(1, 0)},
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: u32(0),
		}},
	})

	if len(sink.Lines()) != 0 {
		t.Errorf("events = %q, want a group's EPHEMERAL_SETTING dropped, not reported as a timer change", sink.Lines())
	}
}

// TestHandleGroupInfo_ReportsTheNewTimer checks that WhatsApp's own
// events.GroupInfo, emitted by the server for a real settings change,
// reports a group's new disappearing timer when it carries one.
func TestHandleGroupInfo_ReportsTheNewTimer(t *testing.T) {
	t.Parallel()

	c, _, sink, _ := handlerMediaFixture(t)
	group := types.NewJID("12345-1600000000", types.GroupServer)

	c.handleGroupInfo(t.Context(), sink, &events.GroupInfo{
		JID: group, Ephemeral: &types.GroupEphemeral{DisappearingTimer: 604800},
	})

	if !sink.Has("timer 12345-1600000000@g.us 604800") {
		t.Errorf("events = %q, want the group's new disappearing timer reported", sink.Lines())
	}
}

// TestHandleGroupInfo_IgnoresAChangeWithNoEphemeralField checks that a
// group settings change unrelated to the disappearing timer (a name
// or topic change, say) never reports a timer at all.
func TestHandleGroupInfo_IgnoresAChangeWithNoEphemeralField(t *testing.T) {
	t.Parallel()

	c, _, sink, _ := handlerMediaFixture(t)
	group := types.NewJID("12345-1600000000", types.GroupServer)

	c.handleGroupInfo(t.Context(), sink, &events.GroupInfo{JID: group})

	if len(sink.Lines()) != 0 {
		t.Errorf("events = %q, want nothing reported for a non-timer group change", sink.Lines())
	}
}
