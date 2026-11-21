// Checks account setup end to end against a scripted service: adding
// sends accounts.add at once with OmaMessenger's keys, your own API id and
// hash are checked before they are sent, each auth.step shows
// its stage, answers go out as auth.submit, connecting closes setup,
// cancelling a half-added account removes it, and a step that arrived
// while the panel was gone is shown when it is created again, where
// cancelling keeps the saved account.
//
// The rest drives the service chooser, the QR/phone switch and the
// removal question with real key events only — no Tab, no arrows, no
// mouse — through the same routeKey dispatch Panel.qml uses: adding a
// Telegram account by pressing t, switching to the phone step and back
// out with Escape; adding WhatsApp with w then its own QR/phone switch
// down to the link-code step; adding Signal with s, which shows its QR
// code the same way; removing the second of two accounts with
// j then y, and cancelling a removal with n; and that typing letters
// into a field (even ones that are mnemonics elsewhere) only ever types,
// never fires a shortcut. No helper runs, so nothing reaches Telegram.
import QtQuick
import QtTest
import Quickshell
import "ui/components"
import "ui/controllers"
import "ui/lib/Keymap.js" as Keymap
import "ui/lib/Navigation.js" as Navigation
import "Check.js" as Check

ShellRoot {
  id: root

  // last returns the most recent request the service received.
  function last(): var {
    return service.requests[service.requests.length - 1] || {};
  }

  // waitForFocus holds until condition is true, then runs next; after
  // five seconds it fails, naming what should have had focus by then.
  function waitForFocus(condition: var, reason: string, next: var): void {
    if (condition()) return next();

    stepper.attempts++;
    if (stepper.attempts >= 100) return Check.fail(reason + " never got keyboard focus");
    stepper.retry(() => root.waitForFocus(condition, reason, next));
  }

  QtObject {
    id: service

    property string status: "ready"
    property var accounts: []
    property var pendingAuth: null
    property var requests: []
    property var services: []
    // holdAuthSubmit defers auth.submit's own reply until the test
    // fires pendingAuthSubmit by hand, to reproduce the helper's next
    // auth.step event arriving before this reply does.
    property bool holdAuthSubmit: false
    property var pendingAuthSubmit: null

    signal event(string name, var data)

    function request(method: string, params: var, callback: var): void {
      service.requests = service.requests.concat([{ method: method, params: params }]);
      const replies = { "accounts.add": { id: "tg-1", service: "telegram", name: "Telegram", status: "connecting" } };
      if (method === "auth.submit" && service.holdAuthSubmit) {
        service.pendingAuthSubmit = () => callback(null, replies[method] || {});
        return;
      }
      callback(null, replies[method] || {});
    }
  }

  AccountController {
    id: controller
    service: service
  }

  Component {
    id: controllerComponent
    AccountController {}
  }

  // routeKey is the same dispatch Panel.routeKey does: match the active
  // context, then hand the action to whichever controller owns it. Only
  // AccountController is wired up, since that is everything these two
  // dialogs ever reach.
  function routeKey(key: int, modifiers: int, text: string): bool {
    const context = Navigation.keyContext({
      setupOpen: controller.open || controller.removing,
      setupContext: controller.navContext,
      pane: "list"
    });
    const action = Keymap.match(context, key, modifiers, text);
    if (!action || !controller.handles(action)) return false;

    return controller.run(action) !== false;
  }

  FloatingWindow {
    implicitWidth: 800
    implicitHeight: 600
    visible: true

    AccountSetup {
      id: view
      visible: controller.open
      stage: controller.stage
      services: service.services
      serviceName: controller.serviceName
      chooseIndex: controller.chooseIndex
      qr: controller.qr
      hint: controller.hint
      passwordHint: controller.passwordHint
      error: controller.lastError
      busy: controller.busy
      routeKey: root.routeKey

      onServiceChosen: serviceId => controller.chooseService(serviceId)
      onCredentialsSubmitted: (apiId, apiHash) => controller.submitCredentials(apiId, apiHash)
      onPhoneRequested: controller.usePhone()
      onQrRequested: controller.useQr()
      onAnswered: value => controller.answer(value)
      onCancelled: controller.cancel()
    }

    RemoveAccount {
      id: removeView
      open: controller.removing
      accounts: service.accounts
      removeIndex: controller.removeIndex
      error: controller.lastError
      routeKey: root.routeKey

      onChosen: accountId => controller.remove(accountId)
      onCancelled: controller.cancel()
    }
  }

  TestCase {
    id: t
    when: false
  }

  Stepper {
    id: stepper
    name: "AccountSetup"
    intervalMs: 20
    deadlineMs: 20000
    startDelayMs: 0
    onTimeout: () => Check.fail("timed out before the checks finished")
    startFn: root.run
  }

  // run drives each scripted scenario in turn, then hands off to the
  // keyboard-driven ones, which poll instead of returning a plain bool
  // since they wait on deferred focus changes.
  function run(): void {
    if (!root.checkAddsWithoutKeys()) return;
    if (!root.checkFieldsDestroyedOutsideTheirOwnStep()) return;
    if (!root.checkCredentials()) return;
    if (!root.checkSignInByPhone()) return;
    if (!root.checkLateAuthSubmitReplyNeverOverwritesANewerStep()) return;
    if (!root.checkSignInToWhatsAppByLinkCode()) return;
    if (!root.checkCancelRemoves()) return;
    if (!root.checkResumesPendingStep()) return;
    if (!root.checkRemovesAnAccount()) return;
    if (!root.checkChoosesAServiceWhenThereAreSeveral()) return;

    stepper.attempts = 0;
    root.beginKeyboardChecks();
  }

  // checkAddsWithoutKeys adds the account straight away, with no keys.
  function checkAddsWithoutKeys(): bool {
    controller.run("account.add");
    const sent = root.last();
    if (sent.method !== "accounts.add" || sent.params.apiId !== undefined) return Check.fail("account.add sent " + JSON.stringify(sent));
    if (!controller.open || controller.stage !== "waiting") return Check.fail("account.add is not waiting: " + controller.stage);

    controller.cancel();
    service.requests = [];
    return true;
  }

  // noSetupFieldExists reports whether none of the three setup fields
  // (from any step) currently exist as objects at all - not merely
  // hidden - the check a security review found missing: a field once
  // only gated with `visible:` per step stayed alive, reading every
  // foreign Wayland clipboard offer, through every other step (see
  // docs/decisions.md).
  function noSetupFieldExists(): bool {
    return !Check.find(view, "apiIdField") && !Check.find(view, "apiHashField") && !Check.find(view, "answerField");
  }

  // checkFieldsDestroyedOutsideTheirOwnStep walks the chooseService,
  // waiting, qr and credentials steps and checks that only the field
  // each step actually asks for exists at all: the regression this
  // guards against left every setup field alive, merely invisible,
  // through every step but the one it belonged to.
  function checkFieldsDestroyedOutsideTheirOwnStep(): bool {
    service.services = [{ id: "telegram", name: "Telegram" }, { id: "whatsapp", name: "WhatsApp" }];
    service.requests = [];

    controller.run("account.add");
    if (controller.stage !== "chooseService") return Check.fail("expected the chooser, got " + controller.stage);
    if (!root.noSetupFieldExists()) return Check.fail("a setup field exists at the chooseService step");

    Check.find(view, "serviceButton-telegram").clicked();
    if (controller.stage !== "waiting") return Check.fail("expected waiting, got " + controller.stage);
    if (!root.noSetupFieldExists()) return Check.fail("a setup field exists at the waiting step");

    service.event("auth.step", { accountId: controller.accountId, kind: "qr", qr: "cG5n", hint: "Scan it" });
    if (controller.stage !== "qr") return Check.fail("expected the qr step, got " + controller.stage);
    if (!root.noSetupFieldExists()) return Check.fail("a setup field exists at the qr step");

    controller.cancel();
    service.services = [];
    service.requests = [];

    controller.run("account.addOwnKeys");
    if (controller.stage !== "credentials") return Check.fail("expected the credentials step, got " + controller.stage);
    if (!Check.find(view, "apiIdField") || !Check.find(view, "apiHashField")) {
      return Check.fail("the credentials fields do not exist at the credentials step");
    }
    if (Check.find(view, "answerField")) return Check.fail("the answer field exists at the credentials step");

    controller.cancel();
    service.requests = [];
    return true;
  }

  // checkCredentials refuses a non-numeric id, then adds the account with
  // the user's own keys.
  function checkCredentials(): bool {
    controller.run("account.addOwnKeys");
    if (!controller.open || controller.stage !== "credentials") return Check.fail("account.addOwnKeys did not open setup");

    Check.find(view, "apiIdField").text = "abc";
    Check.find(view, "apiHashField").text = "hash";
    view.submit();
    if (service.requests.length !== 0 || !controller.lastError) return Check.fail("a bad API id was sent");

    Check.find(view, "apiIdField").text = "123";
    view.submit();
    const sent = root.last();
    if (sent.method !== "accounts.add" || sent.params.apiId !== 123 || sent.params.apiHash !== "hash") {
      return Check.fail("accounts.add sent " + JSON.stringify(sent));
    }

    if (controller.accountId !== "tg-1" || controller.stage !== "waiting") return Check.fail("not waiting for tg-1");
    return true;
  }

  // checkSignInByPhone shows the QR code, switches to phone, sends the
  // phone and code, and closes once connected. A QR code refresh
  // arriving while the phone number is being typed must not throw the
  // user back to the QR step, and the two-step verification hint must
  // show under the password field once that step arrives.
  function checkSignInByPhone(): bool {
    service.event("auth.step", { accountId: "tg-1", kind: "qr", qr: "cG5n", hint: "Scan it" });
    if (controller.stage !== "qr" || !Check.find(view, "qrImage").visible) return Check.fail("QR code not shown");

    controller.usePhone();
    Check.find(view, "answerField").text = "+447700900000";

    // The QR login keeps refreshing in the background until a phone
    // number is actually submitted; a refresh here must only update the
    // cached code, not switch the screen back to it.
    service.event("auth.step", { accountId: "tg-1", kind: "qr", qr: "cmVmcmVzaGVk", hint: "Scan it" });
    if (controller.stage !== "phone") return Check.fail("a QR refresh switched away from the phone step");
    if (Check.find(view, "answerField").text !== "+447700900000") return Check.fail("a QR refresh cleared what was typed");
    if (controller.qr !== "cmVmcmVzaGVk") return Check.fail("the refreshed QR code was not cached for later");

    view.submit();
    if (root.last().method !== "auth.submit" || root.last().params.step !== "phone") return Check.fail("phone not sent");

    service.event("auth.step", { accountId: "tg-1", kind: "code", hint: "That code did not work. Check it and try again." });
    if (Check.find(view, "stepHint").text.indexOf("did not work") < 0) return Check.fail("wrong-code hint not shown");
    if (Check.find(view, "passwordHint").visible) return Check.fail("a password hint shown before the password step");

    service.event("auth.step", { accountId: "tg-1", kind: "password", hint: "Two-step", passwordHint: "my pet's name" });
    if (!Check.find(view, "answerField").password) return Check.fail("password not hidden");
    const hintLabel = Check.find(view, "passwordHint");
    if (!hintLabel.visible || hintLabel.text !== "Hint: my pet's name") return Check.fail("password hint not shown: " + hintLabel.text);

    service.event("account.updated", { id: "tg-1", status: "error", detail: "Wrong password" });
    if (controller.lastError !== "Wrong password") return Check.fail("error not shown: " + controller.lastError);

    service.event("account.updated", { id: "tg-1", status: "connected" });
    if (controller.open) return Check.fail("setup still open after connecting");
    return true;
  }

  // checkLateAuthSubmitReplyNeverOverwritesANewerStep reproduces
  // submitting the phone number, the helper's own next auth.step (the
  // code step) arriving as an event before auth.submit's own reply
  // does, then that reply finally landing: it must not move setup
  // back to "Connecting…" over the newer step that already showed.
  function checkLateAuthSubmitReplyNeverOverwritesANewerStep(): bool {
    service.event("auth.step", { accountId: "tg-1", kind: "qr", qr: "cG5n", hint: "Scan it" });
    controller.usePhone();
    Check.find(view, "answerField").text = "+447700900000";

    service.holdAuthSubmit = true;
    view.submit();
    if (!service.pendingAuthSubmit) return Check.fail("setup: auth.submit was not held back");

    service.event("auth.step", { accountId: "tg-1", kind: "code", hint: "Check your phone" });
    if (controller.stage !== "code") return Check.fail("setup: the code step did not show while the reply was still pending");

    service.pendingAuthSubmit();
    service.holdAuthSubmit = false;
    service.pendingAuthSubmit = null;
    if (controller.stage !== "code") {
      return Check.fail("a late auth.submit reply overwrote the newer code step: stage = " + controller.stage);
    }

    return true;
  }

  // checkSignInToWhatsAppByLinkCode shows WhatsApp's own QR code, then
  // switches to a phone number and shows the 8-character code to type
  // on the phone instead of asking for a typed answer.
  function checkSignInToWhatsAppByLinkCode(): bool {
    service.services = [{ id: "telegram", name: "Telegram" }, { id: "whatsapp", name: "WhatsApp" }];
    service.requests = [];

    controller.run("account.add");
    Check.find(view, "serviceButton-whatsapp").clicked();
    if (controller.stage !== "waiting" || controller.serviceName !== "WhatsApp") {
      return Check.fail("not waiting for whatsapp: " + controller.stage);
    }

    const accountId = controller.accountId;
    service.event("auth.step", { accountId: accountId, kind: "qr", qr: "cG5n", hint: "Scan it" });
    if (controller.stage !== "qr" || !Check.find(view, "qrImage").visible) return Check.fail("WhatsApp QR code not shown");

    controller.usePhone();
    Check.find(view, "answerField").text = "+15551234567";
    view.submit();
    if (root.last().method !== "auth.submit" || root.last().params.step !== "phone") return Check.fail("phone number not sent");

    service.event("auth.step", { accountId: accountId, kind: "linkcode", hint: "Enter this code on your phone: ABCD-1234" });
    if (controller.stage !== "linkcode") return Check.fail("linkcode step not shown: " + controller.stage);
    if (Check.find(view, "continueButton").visible) return Check.fail("Continue shown for a step with nothing to type");
    // The linkcode step has nothing to type, so answerField's own Loader
    // is not even active: it must not exist at all here, not merely be
    // invisible (see docs/decisions.md).
    if (Check.find(view, "answerField")) return Check.fail("a typed answer field exists for the linkcode step");
    if (Check.find(view, "stepHint").text.indexOf("ABCD-1234") < 0) return Check.fail("link code not shown in the hint");

    service.event("account.updated", { id: accountId, status: "connected" });
    if (controller.open) return Check.fail("setup still open after connecting");

    service.services = [];
    return true;
  }

  // checkCancelRemoves removes an account that never signed in.
  function checkCancelRemoves(): bool {
    controller.begin();
    controller.cancel();

    const sent = root.last();
    if (sent.method !== "accounts.remove" || sent.params.accountId !== "tg-1") return Check.fail("cancel sent " + JSON.stringify(sent));
    if (controller.open) return Check.fail("setup still open after cancel");
    return true;
  }

  // checkResumesPendingStep opens a new controller at a waiting step. The
  // controller it creates has no parent, so it is destroyed explicitly
  // once the check is done with it: left to the JS garbage collector, its
  // Connections to the shared fake service could still fire mid-teardown
  // during a later check, reading its own id as null.
  function checkResumesPendingStep(): bool {
    service.pendingAuth = { accountId: "tg-2", kind: "code", hint: "Check your app" };
    const resumed = controllerComponent.createObject(null, { service: service });
    if (!resumed.open || resumed.stage !== "code" || resumed.accountId !== "tg-2") {
      const failure = "pending step not resumed: " + resumed.stage;
      resumed.destroy();
      return Check.fail(failure);
    }

    const before = service.requests.length;
    resumed.cancel();
    const removedIt = service.requests.length !== before;
    resumed.destroy();
    if (removedIt) return Check.fail("cancelling a saved account's sign-in removed it");
    return true;
  }

  // checkRemovesAnAccount asks which account, removes the one chosen, and
  // closes once the helper reports it gone; cancelling removes nothing.
  function checkRemovesAnAccount(): bool {
    controller.run("account.remove");
    if (!controller.removing) return Check.fail("account.remove did not ask which account");

    let before = service.requests.length;
    controller.cancel();
    if (controller.removing || service.requests.length !== before) return Check.fail("cancelling removal removed something");

    controller.run("account.remove");
    controller.remove("tg-9");
    const sent = root.last();
    if (sent.method !== "accounts.remove" || sent.params.accountId !== "tg-9") return Check.fail("remove sent " + JSON.stringify(sent));

    service.event("account.removed", { accountId: "tg-9" });
    if (controller.removing) return Check.fail("removal still showing after the account was removed");
    return true;
  }

  // checkChoosesAServiceWhenThereAreSeveral shows a chooser when the
  // helper offers more than one service, and adds the account for
  // whichever is picked, naming it in setup's wording.
  function checkChoosesAServiceWhenThereAreSeveral(): bool {
    service.services = [{ id: "telegram", name: "Telegram" }, { id: "whatsapp", name: "WhatsApp" }];
    service.requests = [];

    controller.run("account.add");
    if (controller.stage !== "chooseService" || service.requests.length !== 0) {
      return Check.fail("account.add did not show a chooser: " + controller.stage);
    }

    const button = Check.find(view, "serviceButton-whatsapp");
    if (!button) return Check.fail("no chooser button for whatsapp");

    button.clicked();
    const sent = root.last();
    if (sent.method !== "accounts.add" || sent.params.service !== "whatsapp") return Check.fail("chooseService sent " + JSON.stringify(sent));
    if (controller.serviceName !== "WhatsApp" || controller.stage !== "waiting") return Check.fail("not waiting for whatsapp");

    controller.cancel();
    service.services = [];
    return true;
  }

  // anyFocused reports whether the setup Item itself or one of its text
  // fields currently holds real keyboard focus: whichever it is, a key
  // event reaches routeKey, so a wait only needs to know focus landed
  // somewhere in this step, not on a specific control. apiIdField and
  // answerField only exist at all while their own step is showing (see
  // docs/decisions.md), so each lookup is optional-chained rather than
  // assumed to find something.
  function anyFocused(): bool {
    return view.activeFocus || (Check.find(view, "apiIdField")?.activeFocus ?? false)
      || (Check.find(view, "answerField")?.activeFocus ?? false);
  }

  // beginKeyboardChecks opens the service chooser with two services and
  // waits for the setup Item itself to hold focus, with nothing clicked.
  function beginKeyboardChecks(): void {
    service.services = [{ id: "telegram", name: "Telegram" }, { id: "whatsapp", name: "WhatsApp" }];
    service.requests = [];
    controller.run("account.add");

    root.waitForFocus(() => view.activeFocus, "the service chooser", root.checkChooseServiceStartsOnCancel);
  }

  // checkChooseServiceStartsOnCancel checks the chooser starts with
  // nothing picked (Cancel, the safe default) highlighted.
  function checkChooseServiceStartsOnCancel(): void {
    if (controller.chooseIndex !== -1) return Check.fail("the chooser did not start on Cancel");

    root.checkChooseServiceSelectionFollowsJK();
  }

  // checkChooseServiceSelectionFollowsJK presses j then k and checks the
  // visible selection moves with it: a model-driven highlight, not just
  // an invisible Qt focus ring.
  function checkChooseServiceSelectionFollowsJK(): void {
    t.keyClick("j");
    if (controller.chooseIndex !== 0 || !Check.find(view, "serviceButton-telegram").selected)
      return Check.fail("j did not highlight the first service");

    t.keyClick("k");
    if (controller.chooseIndex !== -1) return Check.fail("k did not move the highlight back to Cancel");

    root.checkAddTelegramByLetter();
  }

  // checkAddTelegramByLetter presses t to add Telegram straight away,
  // without navigating to it first, then shows its QR code.
  function checkAddTelegramByLetter(): void {
    t.keyClick("t");
    if (controller.stage !== "waiting" || controller.serviceName !== "Telegram")
      return Check.fail("t did not add Telegram: " + controller.stage);

    service.event("auth.step", { accountId: controller.accountId, kind: "qr", qr: "cG5n", hint: "Scan it" });
    root.waitForFocus(() => controller.stage === "qr" && root.anyFocused(), "the QR step",
      root.checkPhoneStepByLetterP);
  }

  // checkPhoneStepByLetterP presses p to switch to the phone step once
  // the QR code is showing.
  function checkPhoneStepByLetterP(): void {
    t.keyClick("p");
    root.waitForFocus(() => controller.stage === "phone" && root.anyFocused(), "the phone step",
      root.checkEscapeBacksOutToQr);
  }

  // checkEscapeBacksOutToQr presses Escape at the phone step: it must
  // back out to the QR code it came from, not cancel the whole sign-in.
  function checkEscapeBacksOutToQr(): void {
    t.keyClick(Qt.Key_Escape);
    if (controller.stage !== "qr") return Check.fail("Escape at the phone step did not back out to the QR code");
    if (!controller.open) return Check.fail("Escape at the phone step cancelled setup instead of backing out");

    controller.cancel();
    service.services = [];
    stepper.attempts = 0;
    root.beginAddWhatsAppByLetter();
  }

  // beginAddWhatsAppByLetter reopens the chooser with two services again
  // and waits for it to take focus.
  function beginAddWhatsAppByLetter(): void {
    service.services = [{ id: "telegram", name: "Telegram" }, { id: "whatsapp", name: "WhatsApp" }];
    service.requests = [];
    controller.run("account.add");

    root.waitForFocus(() => view.activeFocus, "the service chooser", root.checkAddWhatsAppByLetterW);
  }

  // checkAddWhatsAppByLetterW presses w to add WhatsApp straight away,
  // then shows its QR code.
  function checkAddWhatsAppByLetterW(): void {
    t.keyClick("w");
    if (controller.stage !== "waiting" || controller.serviceName !== "WhatsApp")
      return Check.fail("w did not add WhatsApp: " + controller.stage);

    service.event("auth.step", { accountId: controller.accountId, kind: "qr", qr: "cG5n", hint: "Scan it" });
    root.waitForFocus(() => controller.stage === "qr" && root.anyFocused(), "WhatsApp's QR step",
      root.checkWhatsAppPhoneByP);
  }

  // checkWhatsAppPhoneByP presses p to switch to the phone step, then
  // waits for the phone number field itself to take focus so the typed
  // number below lands in it.
  function checkWhatsAppPhoneByP(): void {
    t.keyClick("p");
    root.waitForFocus(() => Check.find(view, "answerField")?.activeFocus ?? false, "the phone number field",
      root.checkWhatsAppTypesPhoneNumber);
  }

  // checkWhatsAppTypesPhoneNumber types a phone number and submits it
  // with Enter, then checks WhatsApp's link-code step shows.
  function checkWhatsAppTypesPhoneNumber(): void {
    for (const ch of "+15551234567") t.keyClick(ch);
    t.keyClick(Qt.Key_Return);

    const sent = root.last();
    if (sent.method !== "auth.submit" || sent.params.step !== "phone") return Check.fail("the phone number was not sent");

    service.event("auth.step", { accountId: controller.accountId, kind: "linkcode", hint: "Enter this code on your phone: ABCD-1234" });
    if (controller.stage !== "linkcode") return Check.fail("the link-code step did not show: " + controller.stage);

    controller.cancel();
    service.services = [];
    stepper.attempts = 0;
    root.beginAddSignalByLetter();
  }

  // beginAddSignalByLetter opens the chooser with three services and
  // waits for it to take focus, to check the s mnemonic adds Signal.
  function beginAddSignalByLetter(): void {
    service.services = [{ id: "telegram", name: "Telegram" }, { id: "whatsapp", name: "WhatsApp" }, { id: "signal", name: "Signal" }];
    service.requests = [];
    controller.run("account.add");

    root.waitForFocus(() => view.activeFocus, "the service chooser", root.checkAddSignalByLetterS);
  }

  // checkAddSignalByLetterS presses s to add Signal straight away, then
  // shows its QR code, the same flow WhatsApp and Telegram use.
  function checkAddSignalByLetterS(): void {
    t.keyClick("s");
    if (controller.stage !== "waiting" || controller.serviceName !== "Signal")
      return Check.fail("s did not add Signal: " + controller.stage);

    service.event("auth.step", { accountId: controller.accountId, kind: "qr", qr: "cG5n", hint: "Scan it" });
    root.waitForFocus(() => controller.stage === "qr" && root.anyFocused(), "Signal's QR step",
      root.checkSignalCancels);
  }

  // checkSignalCancels cancels Signal's own sign-in, then moves on to
  // the removal checks.
  function checkSignalCancels(): void {
    controller.cancel();
    service.services = [];
    stepper.attempts = 0;
    root.beginRemoveSecondOfTwo();
  }

  // beginRemoveSecondOfTwo opens the removal question with two accounts
  // and waits for it to take focus, with nothing picked yet.
  function beginRemoveSecondOfTwo(): void {
    service.accounts = [
      { id: "wa-1", service: "whatsapp", name: "Personal" },
      { id: "tg-1", service: "telegram", name: "Work" }
    ];
    service.requests = [];
    controller.run("account.remove");

    root.waitForFocus(() => removeView.activeFocus, "the removal question", root.checkRemoveStartsOnCancel);
  }

  // checkRemoveStartsOnCancel checks nothing is highlighted but the safe
  // default, Cancel.
  function checkRemoveStartsOnCancel(): void {
    if (controller.removeIndex !== -1 || !Check.find(removeView, "cancelButton").selected)
      return Check.fail("the removal question did not start on Cancel");

    root.checkRemoveSecondWithJThenY();
  }

  // checkRemoveSecondWithJThenY presses j twice to highlight the second
  // of the two accounts, checking the visible selection follows each
  // press, then y to remove it.
  function checkRemoveSecondWithJThenY(): void {
    t.keyClick("j");
    if (controller.removeIndex !== 0 || !Check.find(removeView, "removeButton-wa-1").selected)
      return Check.fail("j did not highlight the first account");

    t.keyClick("j");
    if (controller.removeIndex !== 1 || !Check.find(removeView, "removeButton-tg-1").selected)
      return Check.fail("a second j did not highlight the second account");

    t.keyClick("y");
    const sent = root.last();
    if (sent.method !== "accounts.remove" || sent.params.accountId !== "tg-1")
      return Check.fail("y on the highlighted account sent " + JSON.stringify(sent));

    service.event("account.removed", { accountId: "tg-1" });
    if (controller.removing) return Check.fail("removal still showing after the account was removed");

    stepper.attempts = 0;
    root.beginCancelRemovalWithN();
  }

  // beginCancelRemovalWithN reopens the removal question and waits for
  // it to take focus again.
  function beginCancelRemovalWithN(): void {
    service.requests = [];
    controller.run("account.remove");

    root.waitForFocus(() => removeView.activeFocus, "the removal question", root.checkCancelRemovalWithN);
  }

  // checkCancelRemovalWithN highlights an account with j, then cancels
  // with n: nothing should be removed, and the question should close.
  function checkCancelRemovalWithN(): void {
    t.keyClick("j");
    if (controller.removeIndex !== 0) return Check.fail("j did not highlight an account");

    const before = service.requests.length;
    t.keyClick("n");
    if (service.requests.length !== before) return Check.fail("n removed an account instead of cancelling");
    if (controller.removing) return Check.fail("n did not close the removal question");

    root.beginTypingLettersIntoFields();
  }

  // beginTypingLettersIntoFields opens the credentials step, whose
  // fields take arbitrary text (an API id and hash), and waits for the
  // first one to take focus.
  function beginTypingLettersIntoFields(): void {
    controller.run("account.addOwnKeys");
    root.waitForFocus(() => Check.find(view, "apiIdField")?.activeFocus ?? false, "the API id field",
      root.checkLettersTypeIntoFields);
  }

  // checkLettersTypeIntoFields types letters and digits that are
  // shortcuts elsewhere (t, w, p, q, y, n, j, k and digits) into both
  // credentials fields and checks every one landed as plain text, never
  // firing a shortcut or changing the step.
  function checkLettersTypeIntoFields(): void {
    const idField = Check.find(view, "apiIdField");
    idField.text = ""; // an earlier check already left "123" typed in here
    for (const ch of "tpqwyn") t.keyClick(ch);
    if (idField.text !== "tpqwyn") return Check.fail("the API id field got " + JSON.stringify(idField.text));

    t.keyClick(Qt.Key_Return);
    const hashField = Check.find(view, "apiHashField");
    hashField.text = "";
    for (const ch of "jk19") t.keyClick(ch);
    if (hashField.text !== "jk19") return Check.fail("the API hash field got " + JSON.stringify(hashField.text));
    if (controller.stage !== "credentials") return Check.fail("typing changed the step to " + controller.stage);

    root.beginWindowInactiveChecks();
  }

  // beginWindowInactiveChecks proves the fix for a follow-up security
  // review: every field here used to stay alive for as long as its own
  // step was showing, even with the window itself not the active one
  // (another window focused, or alt-tabbed away) - the exact "merely
  // visible" gap already closed for every other field in this UI (see
  // docs/decisions.md). The hash field (from checkLettersTypeIntoFields
  // above) holds real keyboard focus with "jk19" typed, and the id
  // field holds "tpqwyn": turning the window inactive must destroy
  // both, and turning it active again must bring both back with the
  // same text, restoring focus to the hash field specifically, not the
  // id field, since that is the one that actually had it.
  function beginWindowInactiveChecks(): void {
    if (!Check.find(view, "apiHashField").activeFocus) return Check.fail("the hash field was not the one focused before this check");

    view.windowActive = false;
    if (Check.find(view, "apiIdField") || Check.find(view, "apiHashField")) {
      return Check.fail("a credentials field still exists with the window inactive");
    }

    view.windowActive = true;
    // view's own onWindowActiveChanged restores focus through
    // Qt.callLater, exactly as the production code does, so the
    // deferred check below runs after the same callback this test is
    // proving has already had its turn.
    Qt.callLater(root.checkCredentialsFieldsRestoredWithText);
  }

  // checkCredentialsFieldsRestoredWithText confirms both fields came
  // back with exactly the text they held before the window went
  // inactive, and that the id field - which did not have focus - did
  // not steal it from the hash field.
  function checkCredentialsFieldsRestoredWithText(): void {
    const idField = Check.find(view, "apiIdField");
    const hashField = Check.find(view, "apiHashField");
    if (!idField || !hashField) return Check.fail("the credentials fields did not come back once the window was active again");
    if (idField.text !== "tpqwyn") return Check.fail("the id field's text did not survive: " + JSON.stringify(idField.text));
    if (hashField.text !== "jk19") return Check.fail("the hash field's text did not survive: " + JSON.stringify(hashField.text));
    if (!hashField.activeFocus) return Check.fail("the hash field did not get focus back once the window was active again");
    if (idField.activeFocus) return Check.fail("the id field wrongly took focus back instead of the hash field");

    root.checkWindowInactiveDoesNotStealFocusFromAnUnrelatedControl();
  }

  // checkWindowInactiveDoesNotStealFocusFromAnUnrelatedControl proves a
  // field is only restored when it is the one that actually had focus:
  // move focus to the dialog itself (away from both fields) first, then
  // toggle the window, and check focus stays exactly where the user had
  // put it rather than being pulled back into a field that never had it.
  function checkWindowInactiveDoesNotStealFocusFromAnUnrelatedControl(): void {
    view.forceActiveFocus();
    if (!view.activeFocus) return Check.fail("could not move focus to the dialog itself, away from both fields");

    view.windowActive = false;
    view.windowActive = true;
    Qt.callLater(() => {
      if (!view.activeFocus) return Check.fail("toggling the window did not leave focus where it was");
      if (Check.find(view, "apiIdField")?.activeFocus || Check.find(view, "apiHashField")?.activeFocus) {
        return Check.fail("toggling the window stole focus into a credentials field that never had it");
      }

      root.checkUnsolicitedAuthStepNamesItsOwnService();
    });
  }

  // checkUnsolicitedAuthStepNamesItsOwnService: setup is closed, and
  // chosenService still holds "telegram" from the Telegram sign-in
  // earlier in this file - an auth.step for a different account, with
  // no accounts.add or chooseService of its own first (a WhatsApp
  // account re-pairing on its own), must still open on WhatsApp's own
  // name, not whatever service was last set up.
  function checkUnsolicitedAuthStepNamesItsOwnService(): void {
    controller.cancel();
    if (controller.open) return Check.fail("setup: could not close it before this check");
    // Stands in for whatever an earlier sign-in (or the "telegram"
    // default) left chosenService holding.
    controller.chosenService = "telegram";

    service.accounts = service.accounts.concat([{ id: "wa-9", service: "whatsapp", name: "Personal", status: "needs-auth" }]);
    service.event("auth.step", { accountId: "wa-9", kind: "qr", qr: "cG5n", hint: "Scan it" });

    if (controller.serviceName !== "WhatsApp")
      return Check.fail("an unsolicited auth.step named the setup screen \"" + controller.serviceName + "\", want \"WhatsApp\"");

    console.log("PASS AccountSetup");
    Qt.exit(0);
  }
}
