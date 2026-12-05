import QtQuick
import QtQuick.Layouts
import qs.Commons
import "../theme"
import "../lib/ImageBounds.js" as ImageBounds
import "../lib/Media.js" as Media
import "../lib/Links.js" as Links

// A link's preview under a message: the real host the card opens, the
// page's title and the start of its description, with the small
// picture Telegram sent. All of it comes with the message; nothing is
// fetched from the site. A click opens the link.
Item {
  id: root

  // preview is the message's link media: url, title, description and
  // thumb, a base64 JPEG. siteName (the page's own og:site_name claim)
  // is never shown in the domain's place - see Links.previewHost.
  required property var preview

  // opened reports the link to open.
  signal opened(string url)

  implicitWidth: Style.space(360)
  implicitHeight: row.implicitHeight + Theme.spacing.xs * 2

  // A bar in the accent color marks the card as belonging to the link.
  Rectangle {
    width: Theme.spacing.xxs
    height: parent.height
    radius: width / 2
    color: Theme.accent
  }

  RowLayout {
    id: row

    spacing: Theme.spacing.sm
    anchors {
      left: parent.left
      right: parent.right
      verticalCenter: parent.verticalCenter
      leftMargin: Theme.spacing.sm
    }

    ColumnLayout {
      Layout.fillWidth: true
      spacing: Theme.spacing.xxs

      Text {
        objectName: "linkPreviewHost"
        Layout.fillWidth: true
        visible: text !== ""
        // The real host the card opens, never the page's own claimed
        // site name (see Links.previewHost): a sender cannot control
        // where this card opens, but the linked page's own owner can
        // set its site name to anything, including another site's
        // name, so that claim must never stand where a domain goes.
        text: Links.previewHost(root.preview.url || "")
        // The whole preview comes from the message's sender (or
        // whatever the link itself fed back to their client); none of
        // it is ever escaped, so every label here stays PlainText.
        textFormat: Text.PlainText
        // Elides from the left, so a long host's own end - the
        // registrable domain, the part that decides where it goes -
        // never gets cut (the same rule the link chooser uses).
        elide: Text.ElideLeft
        color: Theme.accent
        font { family: Theme.font.family; pixelSize: Theme.font.caption; weight: Font.DemiBold }
      }

      Text {
        Layout.fillWidth: true
        visible: text !== ""
        text: root.preview.title || ""
        textFormat: Text.PlainText
        wrapMode: Text.Wrap
        maximumLineCount: 2
        elide: Text.ElideRight
        color: Theme.foreground
        font { family: Theme.font.family; pixelSize: Theme.font.bodySmall; weight: Font.DemiBold }
      }

      Text {
        Layout.fillWidth: true
        visible: text !== ""
        text: root.preview.description || ""
        textFormat: Text.PlainText
        wrapMode: Text.Wrap
        maximumLineCount: 3
        elide: Text.ElideRight
        color: Util.alpha(Theme.foreground, 0.7)
        font { family: Theme.font.family; pixelSize: Theme.font.bodySmall }
      }
    }

    Image {
      Layout.preferredWidth: Style.space(56)
      Layout.preferredHeight: Style.space(56)
      Layout.alignment: Qt.AlignTop
      visible: !!root.preview.thumb
      // thumb is a base64 JPEG the connector already downloaded and
      // embedded in the message; this never fetches a remote URL.
      source: root.preview.thumb ? "data:" + Media.thumbMime(root.preview.thumb) + ";base64," + root.preview.thumb : ""
      fillMode: Image.PreserveAspectCrop
      // Decodes off the UI thread, so a heavy thumbnail cannot freeze
      // the shell (see docs/decisions.md).
      asynchronous: true
      // Falls back to the fixed box: a link preview carries no width
      // or height of its own, unlike a photo, video or sticker.
      sourceSize.width: ImageBounds.boundedSourceSize(Style.space(56), Style.space(56), root.preview.width, root.preview.height).width
      sourceSize.height: ImageBounds.boundedSourceSize(Style.space(56), Style.space(56), root.preview.width, root.preview.height).height
    }
  }

  MouseArea {
    anchors.fill: parent
    cursorShape: Qt.PointingHandCursor
    onClicked: root.opened(root.preview.url)
  }
}
