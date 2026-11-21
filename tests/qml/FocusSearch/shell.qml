// Drives "/" (list.focusSearch) with a real key event against the real
// demo helper, from the plain conversation list with nothing open and
// nothing selected, the same way a person reaching for search would
// press it. Checks the real search field gets keyboard focus, through
// Panel's own routeKey dispatch (Navigation, Keymap.match, then
// ListController.run), not a direct call to ListColumn.focusSearch()
// (already covered by tests/qml/FieldLifetime).
import QtQuick
import QtTest
import Quickshell
import "ui"
import "Check.js" as Check

ShellRoot {
  id: root

  Service {
    id: service
  }

  FakeShell {
    id: fakeShell
    panel: panel
    service: service
  }

  Panel {
    id: panel
    service: service
    shell: fakeShell
  }

  TestCase {
    id: t
    when: false
  }

  Stepper {
    id: stepper
    name: "FocusSearch"
    startFn: root.start
  }

  function start(): void {
    panel.open("{}");
    root.waitForConversations();
  }

  function waitForConversations(): void {
    const listView = Check.find(panel, "conversationListView");
    if (listView && listView.count > 0) return root.checkSlashFocusesSearch();

    stepper.attempts++;
    if (stepper.attempts >= 100)
      return Check.fail("got " + (listView ? listView.count : "no list view") + " conversations after retrying");

    stepper.retry(root.waitForConversations);
  }

  // checkSlashFocusesSearch presses "/" with the plain list focused and
  // checks the real search field - not just the placeholder - comes in
  // and takes keyboard focus, the same as a click on it would.
  function checkSlashFocusesSearch(): void {
    if (Check.find(panel, "searchField")) return Check.fail("setup: the search field already exists before \"/\" was pressed");

    t.keyClick("/");

    const field = Check.find(panel, "searchField");
    if (!field) return Check.fail("\"/\" did not bring in the search field");
    if (!field.activeFocus) return Check.fail("\"/\" brought in the search field but did not focus it");

    console.log("PASS FocusSearch");
    Qt.exit(0);
  }
}
