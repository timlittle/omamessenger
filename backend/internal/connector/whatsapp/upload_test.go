package whatsapp

// Send's attachment path is driven through a fake device and the
// in-memory media store connectedToWithMedia wires in, as send_test.go
// drives plain text, because the fake is the only way to see what
// Connector asked whatsmeow to upload and send without reaching
// WhatsApp's servers.

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// writeAttachment writes data to a new file under the test's temp
// directory and returns its path, as an outgoing message's Media.Path
// already points to a file the app layer copied into place.
func writeAttachment(t *testing.T, name string, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

// testPNG returns a small, valid PNG's bytes, for tests that need
// image data the standard library can actually decode.
func testPNG(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 32))); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func TestSend_UploadsAPhotoWithItsCaptionAndThumbnail(t *testing.T) {
	t.Parallel()

	dev, sink, c, _ := connectedMediaFixture(t)
	dev.nextMessageID = "wire-1"
	dev.uploadResp = whatsmeow.UploadResponse{
		DirectPath: "/v/new", MediaKey: []byte("key"), FileSHA256: []byte("sha"), FileEncSHA256: []byte("enc"), FileLength: 20,
	}

	path := writeAttachment(t, "photo.png", testPNG(t))
	m := domain.Message{ID: "local-1", Text: "look", Media: &domain.Media{Kind: domain.MediaPhoto, Path: path, FileName: "photo.png"}}

	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	if len(dev.uploadCalls) != 1 || dev.uploadCalls[0].kind != mediaKindImage {
		t.Fatalf("uploadCalls = %+v, want one image upload", dev.uploadCalls)
	}

	img := dev.sent[0].msg.GetImageMessage()
	if img == nil || img.GetCaption() != "look" || img.GetDirectPath() != "/v/new" {
		t.Fatalf("image message = %+v, want the uploaded reference and caption", img)
	}
	if img.GetWidth() != 64 || img.GetHeight() != 32 {
		t.Errorf("dimensions = %dx%d, want 64x32", img.GetWidth(), img.GetHeight())
	}
	if len(img.GetJPEGThumbnail()) == 0 {
		t.Error("image message carries no thumbnail")
	}

	if !sink.Has("outgoing local-1 wire-1 " + domain.StatusSent) {
		t.Errorf("events = %q, want local-1 reported sent", sink.Lines())
	}

	ref, ok, err := c.mediaFor().get(t.Context(), directChat.RemoteID, "wire-1")
	if err != nil || !ok || ref.DirectPath != "/v/new" || ref.Kind != mediaKindImage {
		t.Errorf("saved reference = %+v, %v, %v, want the uploaded reference saved under the wire id", ref, ok, err)
	}
}

// TestSend_SetsExpirationOnAnUploadedAttachmentInADisappearingChat
// checks that an attachment sent with no reply still carries
// ContextInfo.Expiration once the chat's disappearing timer is on,
// since whatsmeow's attachment submessages have no ContextInfo at all
// unless one is built for them.
func TestSend_SetsExpirationOnAnUploadedAttachmentInADisappearingChat(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)
	path := writeAttachment(t, "photo.png", testPNG(t))
	m := domain.Message{ID: "local-2", Media: &domain.Media{Kind: domain.MediaPhoto, Path: path}, ExpireAfter: 604800}

	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	img := dev.sent[0].msg.GetImageMessage()
	if img.GetContextInfo().GetExpiration() != 604800 {
		t.Errorf("expiration = %d, want 604800", img.GetContextInfo().GetExpiration())
	}
}

func TestSend_UploadsAVideoWithItsCaption(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)
	dev.nextMessageID = "wire-2"
	dev.uploadResp = whatsmeow.UploadResponse{DirectPath: "/v/video", FileLength: 99}

	path := writeAttachment(t, "clip.mp4", []byte("fake mp4 bytes"))
	m := domain.Message{
		ID: "local-2", Text: domain.MediaPlaceholder(domain.MediaVideo),
		Media: &domain.Media{Kind: domain.MediaVideo, Path: path, FileName: "clip.mp4"},
	}

	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	if len(dev.uploadCalls) != 1 || dev.uploadCalls[0].kind != mediaKindVideo {
		t.Fatalf("uploadCalls = %+v, want one video upload", dev.uploadCalls)
	}

	video := dev.sent[0].msg.GetVideoMessage()
	if video == nil || video.GetDirectPath() != "/v/video" {
		t.Fatalf("video message = %+v, want the uploaded reference", video)
	}
	if video.GetCaption() != "" {
		t.Errorf("caption = %q, want the placeholder stripped to no caption", video.GetCaption())
	}
}

func TestSend_UploadsADocumentWithItsFileName(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)
	dev.nextMessageID = "wire-3"
	dev.uploadResp = whatsmeow.UploadResponse{DirectPath: "/v/doc"}

	path := writeAttachment(t, "report.pdf", []byte("%PDF-1.4 fake"))
	m := domain.Message{ID: "local-3", Text: "see attached", Media: &domain.Media{Kind: domain.MediaFile, Path: path, FileName: "report.pdf"}}

	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	doc := dev.sent[0].msg.GetDocumentMessage()
	if doc == nil || doc.GetFileName() != "report.pdf" || doc.GetCaption() != "see attached" {
		t.Fatalf("document message = %+v, want the file name and caption kept", doc)
	}
	if len(dev.uploadCalls) != 1 || dev.uploadCalls[0].kind != mediaKindDocument {
		t.Errorf("uploadCalls = %+v, want one document upload", dev.uploadCalls)
	}
}

func TestSend_QuotesAReplyWhenSendingAnAttachment(t *testing.T) {
	t.Parallel()

	dev, _, c, _ := connectedMediaFixture(t)

	path := writeAttachment(t, "report.pdf", []byte("fake"))
	m := domain.Message{
		ID: "local-4", Text: "see attached", ReplyTo: &domain.Reply{RemoteID: "quoted-1", SenderName: "Nadia"},
		Media: &domain.Media{Kind: domain.MediaFile, Path: path, FileName: "report.pdf"},
	}

	if err := c.Send(t.Context(), directChat, m); err != nil {
		t.Fatal(err)
	}

	ctxInfo := dev.sent[0].msg.GetDocumentMessage().GetContextInfo()
	if ctxInfo.GetStanzaID() != "quoted-1" {
		t.Errorf("context = %+v, want it to quote quoted-1", ctxInfo)
	}
}

// TestSend_QuotesAnAttachmentReplyWithTheAppsSenderOverAPoisonedKey
// confirms the same preference reply_test.go checks for a plain text
// reply also holds for an attachment's own ContextInfo, since both
// build it through quoteContext (see reply.go).
func TestSend_QuotesAnAttachmentReplyWithTheAppsSenderOverAPoisonedKey(t *testing.T) {
	t.Parallel()

	dev, _, c, media := connectedMediaFixture(t)

	mallory := types.NewJID("15557654321", types.DefaultUserServer)
	alice := types.NewJID("15551112222", types.DefaultUserServer)
	if err := media.putMessageKey(t.Context(), groupChat.RemoteID, "quoted-9", messageKey{senderID: remoteID(mallory), fromMe: false, timestamp: 1000}); err != nil {
		t.Fatal(err)
	}

	path := writeAttachment(t, "report.pdf", []byte("fake"))
	m := domain.Message{
		ID: "local-9", Text: "see attached", ReplyTo: &domain.Reply{RemoteID: "quoted-9", SenderID: remoteID(alice)},
		Media: &domain.Media{Kind: domain.MediaFile, Path: path, FileName: "report.pdf"},
	}

	if err := c.Send(t.Context(), groupChat, m); err != nil {
		t.Fatal(err)
	}

	ctxInfo := dev.sent[0].msg.GetDocumentMessage().GetContextInfo()
	if ctxInfo.GetParticipant() != remoteID(alice) {
		t.Errorf("participant = %q, want the app's own sender %q, not the cached one", ctxInfo.GetParticipant(), remoteID(alice))
	}
}

func TestSend_FailsForAnUnreadableAttachment(t *testing.T) {
	t.Parallel()

	dev, _, c := connectedFixture(t)

	m := domain.Message{ID: "local-5", Media: &domain.Media{Kind: domain.MediaPhoto, Path: filepath.Join(t.TempDir(), "missing.jpg")}}
	if err := c.Send(t.Context(), directChat, m); err == nil {
		t.Error("Send with an unreadable attachment = nil error, want one")
	}
	if len(dev.sent) != 0 {
		t.Errorf("sent = %+v, want nothing sent when the file cannot be read", dev.sent)
	}
}

func TestAttachmentKind_MapsDomainKindsOrReportsUnsupported(t *testing.T) {
	t.Parallel()

	tests := map[string]mediaKind{
		domain.MediaPhoto: mediaKindImage,
		domain.MediaVideo: mediaKindVideo,
		domain.MediaFile:  mediaKindDocument,
	}
	for domainKind, want := range tests {
		got, err := attachmentKind(domainKind)
		if err != nil || got != want {
			t.Errorf("attachmentKind(%q) = %q, %v, want %q, nil", domainKind, got, err, want)
		}
	}

	if _, err := attachmentKind(domain.MediaLink); !errors.Is(err, errUnsupportedAttachment) {
		t.Errorf("attachmentKind(link) = %v, want errUnsupportedAttachment", err)
	}
}

func TestImageDimensions_ReportsZeroForUndecodableData(t *testing.T) {
	t.Parallel()

	if w, h := imageDimensions([]byte("not an image")); w != 0 || h != 0 {
		t.Errorf("imageDimensions = %d, %d, want 0, 0", w, h)
	}
}

// TestWithinThumbnailSourceCaps_AcceptsASizeOverFullImagesCap covers
// the consistency fix: a real camera photo's size - over
// imagesafe.FullImage's own 4096-pixel side, which app's own
// SanitizeOutgoingImageFile no longer refuses for an outgoing
// attachment - must not be refused here either, or Send would lose
// its thumbnail for exactly the photos the fix was about.
func TestWithinThumbnailSourceCaps_AcceptsASizeOverFullImagesCap(t *testing.T) {
	t.Parallel()

	if !withinThumbnailSourceCaps(5000, 4000) {
		t.Error("withinThumbnailSourceCaps(5000, 4000) = false, want true: within imagesafe.Outgoing's own cap")
	}
}

func TestJPEGThumbnail_ReturnsNilForUndecodableData(t *testing.T) {
	t.Parallel()

	if got := jpegThumbnail([]byte("not an image")); got != nil {
		t.Errorf("jpegThumbnail = %v, want nil", got)
	}
}

// TestJPEGThumbnail_RejectsOversizedDeclaredDimensions covers a JPEG
// whose header declares a width and height far past
// imagesafe.Outgoing's own cap: jpegThumbnail must refuse it by its
// header alone, the same way imagesafe.Sanitize does for a downloaded
// image, rather than calling image.Decode and letting Go's own JPEG
// decoder allocate a bitmap that size.
func TestJPEGThumbnail_RejectsOversizedDeclaredDimensions(t *testing.T) {
	t.Parallel()

	src := tinyJPEG(t)
	sof := bytes.Index(src, []byte{0xFF, 0xC0})
	if sof < 0 {
		t.Fatal("test JPEG has no baseline SOF0 marker")
	}

	// SOF0 payload: precision(1) height(2) width(2) ...; set both to
	// 60000, far past any sane photo and past imagesafe.Outgoing's cap.
	src[sof+5], src[sof+6] = 0xEA, 0x60
	src[sof+7], src[sof+8] = 0xEA, 0x60

	if got := jpegThumbnail(src); got != nil {
		t.Errorf("jpegThumbnail(60000x60000 header) = %v, want nil", got)
	}
}

func TestShrinkThumbnail_ScalesDownOnlyWhenLargerThanTheLimit(t *testing.T) {
	t.Parallel()

	small := image.NewRGBA(image.Rect(0, 0, 10, 10))
	if got := shrinkThumbnail(small, 48); got != small {
		t.Error("shrinkThumbnail resized an image already within the limit")
	}

	large := image.NewRGBA(image.Rect(0, 0, 200, 100))
	got := shrinkThumbnail(large, 48)
	b := got.Bounds()
	if b.Dx() != 48 || b.Dy() != 24 {
		t.Errorf("shrinkThumbnail size = %dx%d, want 48x24", b.Dx(), b.Dy())
	}
}

func TestScaledThumbSize_NeverGoesBelowOnePixel(t *testing.T) {
	t.Parallel()

	if got := scaledThumbSize(1, 0.001); got != 1 {
		t.Errorf("scaledThumbSize = %d, want 1", got)
	}
}

func TestSend_ReportsFailureWhenUploadFails(t *testing.T) {
	t.Parallel()

	dev, sink, c := connectedFixture(t)
	dev.uploadErr = errors.New("server rejected upload")

	path := writeAttachment(t, "photo.png", testPNG(t))
	m := domain.Message{ID: "local-6", Media: &domain.Media{Kind: domain.MediaPhoto, Path: path, FileName: "photo.png"}}

	if err := c.Send(t.Context(), directChat, m); !errors.Is(err, dev.uploadErr) {
		t.Errorf("Send = %v, want it to wrap the device's upload error", err)
	}
	if len(dev.sent) != 0 {
		t.Errorf("sent = %+v, want nothing sent when the upload fails", dev.sent)
	}
	if len(sink.Outgoing("local-6")) != 0 {
		t.Errorf("outgoing updates = %v, want none for a failed send", sink.Outgoing("local-6"))
	}
}
