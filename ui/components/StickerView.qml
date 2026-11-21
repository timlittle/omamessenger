import QtQuick
import qs.Commons
import "../theme"
import "../lib/ImageBounds.js" as ImageBounds
import "../lib/Links.js" as Links
import "../lib/Media.js" as Media

// A sticker in a message: a small, borderless static image, never
// animated. Falls back to the sticker's own emoji, in large type,
// when there is neither a thumbnail nor a downloaded image yet.
Item {
  id: root

  // sticker is the message's sticker media: kind, thumb (base64),
  // width, height and emoji.
  required property var sticker
  // path is where the full image was downloaded, or "" until then.
  property string path: ""
  // failedReason is a failed automatic fetch's safe reason category
  // (see server/errors.go), "" otherwise; "too-large" means it was
  // only over the automatic fetch's small cap (see _tooLargeAuto).
  property string failedReason: ""

  // wanted asks for the full sticker image to be downloaded.
  signal wanted()
  // retryRequested asks for the full image, bypassing the automatic-fetch cap.
  signal retryRequested()

  // _size is the sticker's fixed display size: small and square, with
  // no bubble around it, unlike a photo or file.
  readonly property real _size: Style.space(128)
  // _hasImage is true once there is something to draw: a downloaded
  // image or a thumbnail. False means only the emoji fallback applies.
  readonly property bool _hasImage: root.path !== "" || !!root.sticker.thumb

  // _haveFile is whether the full image, rather than the thumbnail, is shown right now.
  readonly property bool _haveFile: root.path !== ""
  // _verifiedWidth/_verifiedHeight are the decoder-confirmed size to
  // bound the decode by, never the sender's own claimed width/height.
  readonly property int _verifiedWidth: ImageBounds.verifiedDimensions(root.sticker, root._haveFile).width
  readonly property int _verifiedHeight: ImageBounds.verifiedDimensions(root.sticker, root._haveFile).height
  // _tooLargeAuto is true when the automatic fetch was refused only for being over its small cap.
  readonly property bool _tooLargeAuto: root.path === "" && root.failedReason === "too-large"

  implicitWidth: root._size
  implicitHeight: root._size

  // _fetchable is true only for a sticker the helper can actually
  // download (FileName set on the Go side, see domain.Media); a
  // Lottie or webm sticker this UI can only ever show as its emoji or
  // thumbnail carries no FileName at all, so asking media.fetch for
  // it every time it scrolls into view would be one pointless request
  // after another, forever.
  readonly property bool _fetchable: !!root.sticker.fileName

  // A fetchable sticker asks for its image as soon as it is shown, the
  // same as a photo.
  Component.onCompleted: if (root.visible && root._fetchable && !root.path) root.wanted()
  onVisibleChanged: if (root.visible && root._fetchable && !root.path) root.wanted()

  Image {
    id: image

    objectName: "stickerImage"
    anchors.fill: parent
    visible: root._hasImage
    // Always the helper's own downloaded file or an embedded base64
    // thumb; never a remote URL.
    source: root.path ? Links.fileURL(root.path) : (root.sticker.thumb ? "data:" + Media.thumbMime(root.sticker.thumb) + ";base64," + root.sticker.thumb : "")
    fillMode: Image.PreserveAspectFit
    // Fit inside this sticker's fixed box, using the verified size, never the sender's claim.
    sourceSize.width: ImageBounds.boundedSourceSize(root._size, root._size, root._verifiedWidth, root._verifiedHeight).width
    sourceSize.height: ImageBounds.boundedSourceSize(root._size, root._size, root._verifiedWidth, root._verifiedHeight).height
    asynchronous: true
    smooth: true
  }

  Text {
    objectName: "stickerEmoji"
    anchors.centerIn: parent
    width: root._size
    horizontalAlignment: Text.AlignHCenter
    visible: !root._hasImage
    text: root.sticker.emoji || "🏷️"
    // Sender-controlled: PlainText, wrapped and elided as defence in
    // depth against an uncapped value reaching here.
    textFormat: Text.PlainText
    wrapMode: Text.Wrap
    maximumLineCount: 2
    elide: Text.ElideRight
    font.pixelSize: root._size * 0.6
  }

  // tooLargeLabel marks a sticker refused only for being over the
  // automatic-fetch cap as tappable, rather than leaving it looking
  // the same as the emoji fallback forever.
  Text {
    objectName: "stickerTooLargeLabel"
    anchors { bottom: parent.bottom; left: parent.left; right: parent.right; margins: Theme.spacing.xxs }
    visible: root._tooLargeAuto
    horizontalAlignment: Text.AlignHCenter
    wrapMode: Text.Wrap
    text: "Tap to load"
    textFormat: Text.PlainText
    color: Theme.foreground
    font { family: Theme.font.family; pixelSize: Theme.font.caption }
  }

  MouseArea {
    objectName: "stickerTooLargeArea"
    anchors.fill: parent
    visible: root._tooLargeAuto
    cursorShape: Qt.PointingHandCursor
    onClicked: root.retryRequested()
  }
}
