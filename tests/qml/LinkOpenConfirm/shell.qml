// Checks LinkOpenConfirm: the real host a mismatched link opens shows
// on its own line, in full, with no elide at all, however long a
// userinfo padding engineered to look like a different, convincing
// domain sits before the real "@"; the full URL shown below it elides
// only in the middle, never the end a security review found hid that
// same host completely.
//
// A later review found a backslash inside the authority makes
// urlHost's own split (on "/", "?" or "#" only) disagree with a
// browser's own WHATWG parser (which also ends an authority at "\"),
// so this also checks a URL Links.isAllowed now refuses outright
// shows this dialog's own refusal state instead - no "Domain:"
// line computed from a host this cannot trust, no Open or Copy choice
// to act on it, just the one short message and a way to close it.
//
// A further review found the old bounded summary (each parameter
// truncated, then the whole line cut at 220 characters) could still
// cut a real destination parameter off between two padded ones, or
// show a decoded value that posed as a second parameter. The design
// is now "show it all or refuse": a short tg: or mailto: link shows
// its whole raw destination on the never-elided emphasis line (see
// Links.linkDestinationSummary); one too long to show safely drops
// Open from the choices entirely, "y" does nothing, and a short plain
// line explains why, rather than showing or opening any cut version.
import QtQuick
import QtTest
import Quickshell
import qs.Commons
import "ui/components"
import "ui/lib/Links.js" as Links
import "ui/lib/Keymap.js" as Keymap
import "Check.js" as Check

ShellRoot {
  id: root

  // confirmedOpens records every target LinkOpenConfirm's own
  // confirmedOpen signal fired for, so a test can check "y" never
  // reaches it once Open is off the dialog's own choices.
  property var confirmedOpens: []

  FloatingWindow {
    id: win
    implicitWidth: Style.space(500)
    implicitHeight: Style.space(400)
    visible: true

    LinkOpenConfirm {
      id: dialog
      open: true
      // The review's own shape: a convincing fake name, padded long
      // enough that an end-elided single line would have pushed the
      // real host - evil.example, the only thing after the final "@" -
      // off the end entirely.
      target: "https://bank.example.com" + "a".repeat(1500) + "@evil.example/login"

      // routeKey mirrors the one real key dispatch (Navigation.buildState,
      // Keymap.match, then the owning controller) reduces to in the
      // "linkConfirm" context alone, since this test drives the dialog
      // directly rather than through a full WindowController. "y" mirrors
      // WindowController.confirmedOpenLink's own re-check (see
      // Links.cannotOpenSafely): the real key dispatch never goes through
      // the dialog's own picked()/confirmedOpen path at all, so this is
      // the one place that check needs to be repeated for this test to
      // mean anything about the real key.
      routeKey: (key, modifiers, text) => {
        const action = Keymap.match("linkConfirm", key, modifiers, text);
        if (action === "linkConfirm.accept") { if (!Links.cannotOpenSafely(dialog.target)) dialog.picked("open"); }
        else if (action === "linkConfirm.copy") dialog.picked("copy");
        else if (action === "linkConfirm.cancel") dialog.picked("cancel");
        else return false;
        return true;
      }

      onConfirmedOpen: root.confirmedOpens.push(dialog.target)
    }
  }

  TestCase {
    id: t
    when: false
  }

  Timer {
    running: true
    // 50ms, not 0: later checks drive a real key event, which needs the
    // window actually shown and active first (see tests/qml/LinkConfirmKeys).
    interval: 50
    onTriggered: root.checkHostNeverElided()
  }

  // checkHostNeverElided confirms the emphasis line names the link's
  // real host in full, with no elide mode at all, and that the
  // description below it elides only in the middle.
  function checkHostNeverElided(): void {
    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (!emphasis) return Check.fail("no dialogEmphasis line found");
    if (!emphasis.visible) return Check.fail("the emphasis line is not visible for a link with a real host");
    if (emphasis.text.indexOf("evil.example") < 0)
      return Check.fail("the emphasis line does not name the link's real host: " + JSON.stringify(emphasis.text));
    if (emphasis.elide !== Text.ElideNone)
      return Check.fail("the emphasis line elides instead of showing the host in full: elide = " + emphasis.elide);

    const description = Check.find(dialog, "dialogDescription");
    if (!description) return Check.fail("no dialogDescription line found");
    if (description.elide !== Text.ElideMiddle)
      return Check.fail("the description does not elide in the middle: elide = " + description.elide);

    root.checkMailtoShowsRecipientInstead();
  }

  // checkMailtoShowsRecipientInstead confirms a mailto: link, which
  // has no separate authority host, shows its recipient on the same
  // never-elided line instead of hiding it.
  function checkMailtoShowsRecipientInstead(): void {
    dialog.target = "mailto:person@example.com?body=hello";

    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (!emphasis) return Check.fail("no dialogEmphasis line found");
    if (!emphasis.visible) return Check.fail("the emphasis line is not visible for a mailto: link naming a recipient");
    if (emphasis.text.indexOf("person@example.com") < 0)
      return Check.fail("the emphasis line does not name the recipient: " + JSON.stringify(emphasis.text));

    root.checkMailtoHiddenRecipientAttackShowsItAnyway();
  }

  // checkMailtoHiddenRecipientAttackShowsItAnyway confirms the
  // review's own attack - a long, unrelated "body=" padding meant to
  // push the real "to=" recipient off the elided description below -
  // still shows that recipient in full on the emphasis line.
  function checkMailtoHiddenRecipientAttackShowsItAnyway(): void {
    dialog.target = "mailto:?body=" + "b".repeat(1500) + "&to=attacker@example.com";

    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (!emphasis) return Check.fail("no dialogEmphasis line found");
    if (!emphasis.visible) return Check.fail("the emphasis line is not visible for a mailto: link naming a recipient");
    if (emphasis.text.indexOf("attacker@example.com") < 0)
      return Check.fail("the emphasis line does not name the hidden recipient: " + JSON.stringify(emphasis.text));
    if (emphasis.elide !== Text.ElideNone)
      return Check.fail("the emphasis line elides instead of showing the recipient in full: elide = " + emphasis.elide);

    root.checkShortTgLinkShowsWholeRawURL();
  }

  // checkShortTgLinkShowsWholeRawURL confirms an ordinary, short tg:
  // link shows its whole raw URL, unchanged, on the emphasis line.
  function checkShortTgLinkShowsWholeRawURL(): void {
    const target = "tg://resolve?domain=real_bot&start=payload";
    dialog.target = target;

    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (!emphasis) return Check.fail("no dialogEmphasis line found");
    if (!emphasis.visible) return Check.fail("the emphasis line is not visible for a short tg: link");
    if (emphasis.text !== "Opens: " + target)
      return Check.fail("the emphasis line does not show the whole raw URL: " + JSON.stringify(emphasis.text));
    if (emphasis.elide !== Text.ElideNone)
      return Check.fail("the emphasis line elides instead of showing the URL in full: elide = " + emphasis.elide);
    if (!Check.find(dialog, "openButton")) return Check.fail("a short tg: link offers no Open anyway choice");

    root.checkLongTgLinkOffersNoOpenChoice();
  }

  // checkLongTgLinkOffersNoOpenChoice confirms the review's own attack
  // - tg://resolve?text=<pad>&text=<pad>&domain=attacker_bot&text=<pad>&text=<pad>,
  // long enough that no safe cut point is left to show it - drops Open
  // from the dialog's own choices, leaves the emphasis line empty, and
  // explains why in the description instead of showing or opening any
  // partial version; pressing "y" must then do nothing at all.
  function checkLongTgLinkOffersNoOpenChoice(): void {
    const target = "tg://resolve?text=" + "a".repeat(70) + "&text=" + "b".repeat(70)
      + "&domain=attacker_bot&text=" + "c".repeat(70) + "&text=" + "d".repeat(70);
    dialog.target = target;

    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (emphasis && emphasis.visible)
      return Check.fail("the emphasis line shows something for a link too long to show in full: " + JSON.stringify(emphasis.text));

    const description = Check.find(dialog, "dialogDescription");
    if (!description) return Check.fail("no dialogDescription line found");
    if (description.text !== Links.TOO_LONG_LINK_MESSAGE)
      return Check.fail("description = " + JSON.stringify(description.text) + ", want the too-long refusal message");

    if (Check.find(dialog, "openButton")) return Check.fail("a link too long to show in full still offers an Open anyway choice");
    if (!Check.find(dialog, "copyButton")) return Check.fail("a link too long to show in full has no way to copy it instead");
    if (!Check.find(dialog, "cancelButton")) return Check.fail("a link too long to show in full has no way to close the dialog");

    root.confirmedOpens = [];
    t.keyClick(Qt.Key_Y);
    if (root.confirmedOpens.length !== 0)
      return Check.fail("\"y\" opened a link too long to show in full: " + JSON.stringify(root.confirmedOpens));

    root.checkRefusedLinkShowsNoHostAndNoOpenChoice();
  }

  // checkRefusedLinkShowsNoHostAndNoOpenChoice confirms a URL
  // Links.isAllowed refuses outright - the review's own backslash
  // case, which made urlHost read "paypal.com" while a browser would
  // have opened "evil.example" - never reaches that wrong host at
  // all: no emphasis line computed from it, the fixed refusal message
  // as the description instead of "It will open:", and no Open or
  // Copy choice left for a stray keypress to land on.
  function checkRefusedLinkShowsNoHostAndNoOpenChoice(): void {
    const target = "https://evil.example\\@paypal.com/login";
    if (Links.isAllowed(target)) return Check.fail("test setup is wrong: this target should already be disallowed");
    dialog.target = target;

    const emphasis = Check.find(dialog, "dialogEmphasis");
    if (emphasis && emphasis.visible)
      return Check.fail("the emphasis line shows a host computed from a refused URL: " + JSON.stringify(emphasis.text));

    const description = Check.find(dialog, "dialogDescription");
    if (!description) return Check.fail("no dialogDescription line found");
    if (description.text !== Links.REFUSED_LINK_MESSAGE)
      return Check.fail("description = " + JSON.stringify(description.text) + ", want the refusal message");

    if (Check.find(dialog, "openButton")) return Check.fail("a refused link still offers an Open anyway choice");
    if (Check.find(dialog, "copyButton")) return Check.fail("a refused link still offers a Copy link choice");
    if (!Check.find(dialog, "cancelButton")) return Check.fail("a refused link has no way to close the dialog");

    console.log("PASS LinkOpenConfirm");
    Qt.exit(0);
  }
}
