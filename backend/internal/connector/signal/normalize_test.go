package signal

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"google.golang.org/protobuf/proto"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// aci is a fixed account identifier every test in this file reuses,
// so expected remote ids are easy to read.
var aci = uuid.MustParse("22222222-2222-2222-2222-222222222222")

// TestNormalizeDataMessage_Text checks a plain text message's fields,
// built from a signalpb.DataMessage the same way signalmeow hands one
// to the event handler, never from a real account.
func TestNormalizeDataMessage_Text(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		Body:        proto.String("hello there"),
		Timestamp:   proto.Uint64(1700000000000),
		ExpireTimer: proto.Uint32(3600),
	}

	got, ptr := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000000, Server: 1700000000000}, msg, false)

	if got.RemoteID != "22222222-2222-2222-2222-222222222222:1700000000000" {
		t.Errorf("RemoteID = %q", got.RemoteID)
	}
	if got.Text != "hello there" {
		t.Errorf("Text = %q", got.Text)
	}
	if got.SenderName != "Alice" {
		t.Errorf("SenderName = %q", got.SenderName)
	}
	if got.Status != domain.StatusReceived {
		t.Errorf("Status = %q, want %q", got.Status, domain.StatusReceived)
	}
	if got.ExpireAfter != 3600 || !got.ArmOnRead {
		t.Errorf("ExpireAfter = %d, ArmOnRead = %t", got.ExpireAfter, got.ArmOnRead)
	}
	if ptr != nil {
		t.Errorf("ptr = %v, want nil for a text-only message", ptr)
	}
}

// TestNormalizeDataMessage_Outgoing checks that an outgoing (synced)
// message is marked accordingly and never arms the view-once /
// disappearing countdown on read, which only applies to what this
// account received.
func TestNormalizeDataMessage_Outgoing(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{Body: proto.String("sent"), ExpireTimer: proto.Uint32(60)}

	got, _ := normalizeDataMessage(aci, "Me", messageTimestamps{Sent: 1700000000001, Server: 1700000000001}, msg, true)

	if !got.Outgoing || got.Status != domain.StatusSent {
		t.Errorf("Outgoing = %t, Status = %q", got.Outgoing, got.Status)
	}
	if got.ArmOnRead {
		t.Error("ArmOnRead = true for an outgoing message, want false")
	}
}

// TestNormalizeDataMessage_CreatedFromServerTimestamp checks that a
// message dated by its sender's own timestamp - whether backdated to
// yesterday or future-dated to the year 2100 - is still stored with
// the server's own timestamp as Created, so a sender cannot backdate a
// message into the past or freeze its preview in the future. The
// message's remote id still keys off the sender's own timestamp,
// which Signal uses to identify the message.
func TestNormalizeDataMessage_CreatedFromServerTimestamp(t *testing.T) {
	t.Parallel()

	yesterday := uint64(time.Now().Add(-24 * time.Hour).UnixMilli())
	year2100 := uint64(4102444800000)
	serverTimestamp := uint64(1700000000000)

	tests := []struct {
		name          string
		sentTimestamp uint64
	}{
		{"backdated to yesterday", yesterday},
		{"future-dated to 2100", year2100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			msg := &signalpb.DataMessage{Body: proto.String("hi"), Timestamp: proto.Uint64(tt.sentTimestamp)}
			got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: tt.sentTimestamp, Server: serverTimestamp}, msg, false)

			if got.Created != int64(serverTimestamp) {
				t.Errorf("Created = %d, want the server timestamp %d", got.Created, serverTimestamp)
			}
			if got.RemoteID != messageRemoteID(aci, tt.sentTimestamp) {
				t.Errorf("RemoteID = %q, want keyed by the sender's own timestamp", got.RemoteID)
			}
		})
	}
}

// TestNormalizeDataMessage_CreatedFallsBackToArrivalTime checks that a
// message with no server timestamp at all - signalmeow gives none for
// some events - still gets a sane Created, the local receive time,
// rather than the sender's own claimed timestamp or zero.
func TestNormalizeDataMessage_CreatedFallsBackToArrivalTime(t *testing.T) {
	t.Parallel()

	before := time.Now().UnixMilli()
	msg := &signalpb.DataMessage{Body: proto.String("hi"), Timestamp: proto.Uint64(1)}
	got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1, Server: 0}, msg, false)
	after := time.Now().UnixMilli()

	if got.Created < before || got.Created > after {
		t.Errorf("Created = %d, want between %d and %d (local receive time)", got.Created, before, after)
	}
}

// TestNormalizeDataMessage_CreatedOverflowSentTimestampDoesNotWrap
// checks that a sender's timestamp above what int64 holds, which would
// wrap negative if cast directly, never reaches Created: the server
// timestamp is used instead, regardless of how large the sender's own
// claimed value is.
func TestNormalizeDataMessage_CreatedOverflowSentTimestampDoesNotWrap(t *testing.T) {
	t.Parallel()

	const overflow = uint64(1) << 63 // above math.MaxInt64; wraps negative if cast to int64
	serverTimestamp := uint64(1700000000000)
	msg := &signalpb.DataMessage{Body: proto.String("hi"), Timestamp: proto.Uint64(overflow)}

	got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: overflow, Server: serverTimestamp}, msg, false)

	if got.Created != int64(serverTimestamp) {
		t.Errorf("Created = %d, want the server timestamp %d, not an overflowed sender timestamp", got.Created, serverTimestamp)
	}
}

// TestNormalizeDataMessage_ViewOnce checks that view-once media is
// never downloaded: the message carries no Media at all.
func TestNormalizeDataMessage_ViewOnce(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		IsViewOnce:  proto.Bool(true),
		Attachments: []*signalpb.AttachmentPointer{{ContentType: proto.String("image/jpeg")}},
	}

	got, ptr := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000002, Server: 1700000000002}, msg, false)

	if !got.ViewOnce {
		t.Error("ViewOnce = false, want true")
	}
	if got.Media != nil {
		t.Errorf("Media = %+v, want nil for view-once", got.Media)
	}
	if ptr != nil {
		t.Error("ptr != nil for view-once, want nothing to fetch")
	}
}

// TestNormalizeDataMessage_Attachment checks a photo attachment maps
// to a fetchable Media and keeps its pointer for FetchMedia.
func TestNormalizeDataMessage_Attachment(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		Attachments: []*signalpb.AttachmentPointer{{
			ContentType: proto.String("image/jpeg"), Size: proto.Uint32(1024),
			Width: proto.Uint32(100), Height: proto.Uint32(50),
		}},
	}

	got, ptr := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000003, Server: 1700000000003}, msg, false)

	if got.Media == nil || got.Media.Kind != domain.MediaPhoto {
		t.Fatalf("Media = %+v, want a photo", got.Media)
	}
	if got.Media.Width != 100 || got.Media.Height != 50 || got.Media.Size != 1024 {
		t.Errorf("Media dimensions/size = %+v", got.Media)
	}
	if got.Text != domain.MediaPlaceholder(domain.MediaPhoto) {
		t.Errorf("Text = %q, want the photo placeholder the store needs", got.Text)
	}
	if ptr == nil {
		t.Error("ptr = nil, want the attachment pointer kept for FetchMedia")
	}
}

// TestNormalizeDataMessage_VoiceNote checks the voice flag maps to the
// voice media kind with its duration.
func TestNormalizeDataMessage_VoiceNote(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		Attachments: []*signalpb.AttachmentPointer{{
			ContentType:          proto.String("audio/aac"),
			Flags:                proto.Uint32(uint32(signalpb.AttachmentPointer_VOICE_MESSAGE)),
			AudioDurationSeconds: proto.Float32(12),
		}},
	}

	got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000004, Server: 1700000000004}, msg, false)

	if got.Media == nil || got.Media.Kind != domain.MediaVoice {
		t.Fatalf("Media = %+v, want voice", got.Media)
	}
	if got.Media.Duration != 12 {
		t.Errorf("Duration = %d, want 12", got.Media.Duration)
	}
}

// TestNormalizeDataMessage_Sticker checks a sticker maps to its own
// media kind with its emoji.
func TestNormalizeDataMessage_Sticker(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		Sticker: &signalpb.DataMessage_Sticker{
			Emoji: proto.String("🎉"),
			Data:  &signalpb.AttachmentPointer{ContentType: proto.String("image/webp")},
		},
	}

	got, ptr := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000005, Server: 1700000000005}, msg, false)

	if got.Media == nil || got.Media.Kind != domain.MediaSticker || got.Media.Emoji != "🎉" {
		t.Fatalf("Media = %+v", got.Media)
	}
	if ptr == nil {
		t.Error("ptr = nil, want the sticker's attachment pointer kept")
	}
}

// TestNormalizeDataMessage_PlaceholderText checks a message with no
// body of its own still gets text, which the store requires of every
// message; without it the message is dropped.
func TestNormalizeDataMessage_PlaceholderText(t *testing.T) {
	t.Parallel()

	video := &signalpb.AttachmentPointer{ContentType: proto.String("video/mp4")}
	tests := []struct {
		name string
		msg  *signalpb.DataMessage
		want string
	}{
		{"caption kept", &signalpb.DataMessage{Body: proto.String("look"), Attachments: []*signalpb.AttachmentPointer{video}}, "look"},
		{"video", &signalpb.DataMessage{Attachments: []*signalpb.AttachmentPointer{video}}, domain.MediaPlaceholder(domain.MediaVideo)},
		{"sticker", &signalpb.DataMessage{Sticker: &signalpb.DataMessage_Sticker{Data: &signalpb.AttachmentPointer{}}}, domain.MediaPlaceholder(domain.MediaSticker)},
		{"view-once video", &signalpb.DataMessage{IsViewOnce: proto.Bool(true), Attachments: []*signalpb.AttachmentPointer{video}}, domain.ViewOncePlaceholder(domain.MediaVideo)},
		{"poll", &signalpb.DataMessage{PollCreate: &signalpb.DataMessage_PollCreate{Question: proto.String("Lunch?")}}, "Lunch?"},
		{"bare timer change", &signalpb.DataMessage{ExpireTimer: proto.Uint32(60)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1, Server: 1}, tt.msg, false)
			if got.Text != tt.want {
				t.Errorf("Text = %q, want %q", got.Text, tt.want)
			}
		})
	}
}

// TestNormalizeDataMessage_PollCreate checks a new poll's options
// start at zero votes.
func TestNormalizeDataMessage_PollCreate(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		PollCreate: &signalpb.DataMessage_PollCreate{
			Question: proto.String("Pizza?"),
			Options:  []string{"Yes", "No"},
		},
	}

	got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000006, Server: 1700000000006}, msg, false)

	if got.Media == nil || got.Media.Kind != domain.MediaPoll {
		t.Fatalf("Media = %+v, want a poll", got.Media)
	}
	if got.Media.Poll.Question != "Pizza?" || len(got.Media.Poll.Options) != 2 {
		t.Errorf("Poll = %+v", got.Media.Poll)
	}
	for _, opt := range got.Media.Poll.Options {
		if opt.Votes != 0 {
			t.Errorf("option %q votes = %d, want 0 on creation", opt.Text, opt.Votes)
		}
	}
}

// TestNormalizeDataMessage_LinkPreview checks a link preview's url is
// dropped when it fails domain.AllowedLinkURL, so an unsafe scheme
// never reaches the UI as a clickable link.
func TestNormalizeDataMessage_LinkPreview(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		Preview: []*signalpb.Preview{{Url: proto.String("javascript:alert(1)"), Title: proto.String("evil")}},
	}

	got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000007, Server: 1700000000007}, msg, false)

	if got.Media == nil {
		t.Fatal("Media = nil, want a link preview")
	}
	if got.Media.URL != "" {
		t.Errorf("URL = %q, want dropped for an unsafe scheme", got.Media.URL)
	}
}

// TestNormalizeDataMessage_LinkPreviewKind checks a safe link preview
// maps to MediaLink, the same kind WhatsApp and Telegram use, so the
// UI shows it as a link card and CapMedia's title/description caps
// apply to it.
func TestNormalizeDataMessage_LinkPreviewKind(t *testing.T) {
	t.Parallel()

	msg := &signalpb.DataMessage{
		Preview: []*signalpb.Preview{{
			Url: proto.String("https://example.com/a"), Title: proto.String("A page"), Description: proto.String("about a thing"),
		}},
	}

	got, _ := normalizeDataMessage(aci, "Alice", messageTimestamps{Sent: 1700000000008, Server: 1700000000008}, msg, false)

	if got.Media == nil || got.Media.Kind != domain.MediaLink {
		t.Fatalf("Media = %+v, want Kind %q", got.Media, domain.MediaLink)
	}
	if got.Media.URL != "https://example.com/a" || got.Media.Title != "A page" || got.Media.Description != "about a thing" {
		t.Errorf("Media = %+v", got.Media)
	}
}

// TestBodyRanges_Formatting checks every style range maps to the
// matching span kind, and a mention range is dropped from formatting
// (see TestMentions).
func TestBodyRanges_Formatting(t *testing.T) {
	t.Parallel()

	ranges := []*signalpb.BodyRange{
		{Start: proto.Uint32(0), Length: proto.Uint32(4), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_BOLD}},
		{Start: proto.Uint32(5), Length: proto.Uint32(6), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_SPOILER}},
		{Start: proto.Uint32(12), Length: proto.Uint32(2), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_ITALIC}},
		{Start: proto.Uint32(15), Length: proto.Uint32(3), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_STRIKETHROUGH}},
		{Start: proto.Uint32(20), Length: proto.Uint32(4), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_MONOSPACE}},
		{Start: proto.Uint32(25), Length: proto.Uint32(1), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_NONE}},
	}

	spans := bodyRanges(ranges)
	if len(spans) != 5 {
		t.Fatalf("len(spans) = %d, want 5 (NONE dropped)", len(spans))
	}
	wantKinds := []string{domain.SpanBold, domain.SpanSpoiler, domain.SpanItalic, domain.SpanStrike, domain.SpanCode}
	for i, want := range wantKinds {
		if spans[i].Kind != want {
			t.Errorf("spans[%d].Kind = %q, want %q", i, spans[i].Kind, want)
		}
	}
}

// TestMentions checks a mention range maps to a domain mention naming
// the mentioned account.
func TestMentions(t *testing.T) {
	t.Parallel()

	target := uuid.New().String()
	ranges := []*signalpb.BodyRange{{
		Start: proto.Uint32(0), Length: proto.Uint32(5),
		AssociatedValue: &signalpb.BodyRange_MentionAci{MentionAci: target},
	}}

	got := mentions(ranges)
	if len(got) != 1 || got[0].UserID != target {
		t.Errorf("mentions = %+v, want one naming %q", got, target)
	}
}

// TestMentions_BinaryACI checks a mention naming its person only in
// binary form, as current Signal phones send it, is still kept.
func TestMentions_BinaryACI(t *testing.T) {
	t.Parallel()

	target := uuid.New()
	ranges := []*signalpb.BodyRange{{
		Start: proto.Uint32(0), Length: proto.Uint32(5),
		AssociatedValue: &signalpb.BodyRange_MentionAciBinary{MentionAciBinary: target[:]},
	}}

	if got := mentions(ranges); len(got) != 1 || got[0].UserID != target.String() {
		t.Errorf("mentions = %+v, want one naming %q", got, target)
	}
}

// TestMentions_SkipsRangesWithNoMention checks that a plain style
// range (no mention) is dropped rather than reported as an empty
// mention.
func TestMentions_SkipsRangesWithNoMention(t *testing.T) {
	t.Parallel()

	ranges := []*signalpb.BodyRange{{Start: proto.Uint32(0), Length: proto.Uint32(4), AssociatedValue: &signalpb.BodyRange_Style_{Style: signalpb.BodyRange_BOLD}}}

	if got := mentions(ranges); len(got) != 0 {
		t.Errorf("mentions = %+v, want none", got)
	}
}

// TestAttachmentKind checks every content type and flag combination
// this connector maps.
func TestAttachmentKind(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		contentType string
		voice       bool
		want        string
	}{
		{"image", "image/jpeg", false, domain.MediaPhoto},
		{"video", "video/mp4", false, domain.MediaVideo},
		{"voice", "audio/aac", true, domain.MediaVoice},
		{"other", "application/pdf", false, domain.MediaFile},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ptr := &signalpb.AttachmentPointer{ContentType: proto.String(tt.contentType)}
			if tt.voice {
				ptr.Flags = proto.Uint32(uint32(signalpb.AttachmentPointer_VOICE_MESSAGE))
			}
			if got := attachmentKind(ptr); got != tt.want {
				t.Errorf("attachmentKind() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestSanitizedThumb_SanitizesEmbeddedImage checks that a valid
// embedded thumbnail is re-encoded and base64-returned, and that
// garbage bytes are dropped rather than passed through.
func TestSanitizedThumb_SanitizesEmbeddedImage(t *testing.T) {
	t.Parallel()

	if got := sanitizedThumb([]byte("not an image")); got != "" {
		t.Errorf("sanitizedThumb(garbage) = %q, want empty", got)
	}
	if got := sanitizedThumb(tinyPNG(t)); got == "" {
		t.Error("sanitizedThumb(valid PNG) = empty, want sanitized bytes")
	}
}

// tinyPNG returns a minimal, valid 1x1 PNG, for tests exercising the
// success path of image sanitization.
func tinyPNG(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode tiny PNG: %v", err)
	}

	return buf.Bytes()
}

// FuzzNormalizeDataMessage checks that no wire bytes, however
// malformed, make normalizeDataMessage panic: signalmeow decoded them
// off the wire from another Signal client, which this connector does
// not otherwise trust.
func FuzzNormalizeDataMessage(f *testing.F) {
	f.Add([]byte{})
	seed := &signalpb.DataMessage{Body: proto.String("seed"), Timestamp: proto.Uint64(1)}
	raw, err := proto.Marshal(seed)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)

	f.Fuzz(func(t *testing.T, data []byte) {
		var msg signalpb.DataMessage
		if proto.Unmarshal(data, &msg) != nil {
			return
		}

		normalizeDataMessage(aci, "Fuzzer", messageTimestamps{Sent: msg.GetTimestamp(), Server: msg.GetTimestamp()}, &msg, false)
	})
}

// TestOutgoingBodyRanges_BuildsStyleAndMentionRanges checks that a
// formatting span becomes a style range and a mention becomes a
// MentionAci range, in the order given.
func TestOutgoingBodyRanges_BuildsStyleAndMentionRanges(t *testing.T) {
	t.Parallel()

	spans := []domain.Span{{Kind: domain.SpanBold, Start: 0, End: 4}}
	mentions := []domain.Mention{{UserID: aci.String(), Offset: 5, Length: 1}}

	ranges := outgoingBodyRanges(spans, mentions)
	if len(ranges) != 2 {
		t.Fatalf("outgoingBodyRanges() = %d ranges, want 2", len(ranges))
	}
	if ranges[0].GetStyle() != signalpb.BodyRange_BOLD || ranges[0].GetStart() != 0 || ranges[0].GetLength() != 4 {
		t.Errorf("ranges[0] = %+v, want a BOLD style range at 0,4", ranges[0])
	}
	if ranges[1].GetMentionAci() != aci.String() || ranges[1].GetStart() != 5 || ranges[1].GetLength() != 1 {
		t.Errorf("ranges[1] = %+v, want a mention range at 5,1", ranges[1])
	}
}

// TestOutgoingBodyRanges_NoneGivesNil checks that no spans and no
// mentions builds no ranges at all, rather than an empty slice.
func TestOutgoingBodyRanges_NoneGivesNil(t *testing.T) {
	t.Parallel()

	if got := outgoingBodyRanges(nil, nil); got != nil {
		t.Errorf("outgoingBodyRanges(nil, nil) = %+v, want nil", got)
	}
}

// TestOutgoingBodyRanges_DropsUnknownStyle checks that a span kind
// Signal has no style for, such as an underline, is dropped rather
// than sent as a malformed range.
func TestOutgoingBodyRanges_DropsUnknownStyle(t *testing.T) {
	t.Parallel()

	spans := []domain.Span{{Kind: domain.SpanUnderline, Start: 0, End: 3}}
	if got := outgoingBodyRanges(spans, nil); got != nil {
		t.Errorf("outgoingBodyRanges(underline) = %+v, want nil", got)
	}
}
