// Checks a security review's finding: a link preview's card used to
// show the linked page's own claimed site name (its og:site_name) in
// the slot where a domain normally goes, so a page at a lookalike
// host (paypa1-login.example) could claim "paypal.com" as its site
// name and the card would show that instead of its real host, with no
// warning before a click opened the lookalike host. The card must
// always show the real host it opens there, never the page's own
// claim, and must elide a long host from the left so its own end -
// the registrable domain, the part that decides where it goes - never
// gets cut.
import QtQuick
import Quickshell
import "ui/components"
import "Check.js" as Check

ShellRoot {
  id: root

  // spoofedPreview claims to be "paypal.com" while its own url opens a
  // lookalike host instead.
  LinkPreview {
    id: spoofed
    width: 260
    preview: ({
      url: "https://paypa1-login.example/x",
      siteName: "paypal.com",
      title: "PayPal - Verify your account",
      description: "Your account needs attention."
    })
  }

  // longHostPreview's real host is long enough that eliding it from
  // the wrong end would hide the registrable domain at its own end.
  LinkPreview {
    id: longHost
    width: 260
    preview: ({
      url: "https://accounts.google.com" + ".aaaa".repeat(10) + ".evil.example/login",
      siteName: "Google",
      title: "Sign in"
    })
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.run()
  }

  // run drives both cards and checks the outcome.
  function run(): void {
    const host = Check.find(spoofed, "linkPreviewHost");
    if (!host || !host.visible) return Check.fail("no visible linkPreviewHost line on the card");
    if (host.text !== "paypa1-login.example")
      return Check.fail("the card's domain slot shows " + JSON.stringify(host.text) + ", want the real host paypa1-login.example");
    if (host.text.indexOf("paypal.com") >= 0)
      return Check.fail("the card's domain slot names the page's own claimed site, paypal.com, instead of its real host");

    const texts = Check.texts(spoofed).map((t) => t.text);
    if (texts.some((t) => t.indexOf("paypal.com") >= 0))
      return Check.fail("\"paypal.com\", the page's own claim, appears somewhere on the card: " + JSON.stringify(texts));

    const longHostLine = Check.find(longHost, "linkPreviewHost");
    if (!longHostLine) return Check.fail("no linkPreviewHost line on the long-host card");
    if (longHostLine.elide !== Text.ElideLeft)
      return Check.fail("the host line does not elide from the left: elide = " + longHostLine.elide);

    console.log("PASS LinkPreview");
    Qt.exit(0);
  }
}
