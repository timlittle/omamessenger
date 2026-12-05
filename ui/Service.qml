import QtQuick
import Quickshell
import Quickshell.Io
import "lib/Settings.js" as Settings
import "lib/Keymap.js" as Keymap
import "lib/KeyBindings.js" as KeyBindings
import "lib/WhatsNew.js" as WhatsNew
import "lib/Links.js" as Links
import "lib/NotificationSound.js" as NotificationSound
import "lib/NotificationThrottle.js" as NotificationThrottle
import "service"

// Owns the helper process and everything that must survive the panel
// being destroyed when Omarchy hides it: the JSON-RPC connection, the
// accounts and unread total it reports, and the UI state the panel
// restores when it reopens.
//
// Quickshell refuses to load a service plugin that declares a required
// property, so nothing here is required.
//
// Item rather than QtObject: only a type with a default property can hold
// the AppState, HelperProcess and RpcClient children below without naming
// a property for them.
Item {
  id: root

  // status mirrors the helper process: starting, ready, stopped, error,
  // missing, installing or installFailed. See ui/service/HelperProcess.qml.
  readonly property string status: helperProcess.status

  // detail is the last diagnostic line from the helper, shown beside the
  // status.
  readonly property string detail: helperProcess.detail


  // unreadTotal is the unread count across every conversation.
  readonly property int unreadTotal: appState.unreadTotal

  // unreadByService is the unread count for each service that has any,
  // keyed by service id, for the bar tooltip's per-service breakdown.
  readonly property var unreadByService: appState.unreadByService

  // accounts is the signed-in accounts the helper reported.
  readonly property var accounts: appState.accounts

  // services are the messaging services the helper can add an account
  // for, from hello. Empty for a helper too old to report them.
  readonly property var services: appState.services

  // appVersion is the running helper's own release, used as this
  // plugin's version for the "What's new" overlay and update hint; see
  // AppState.helperVersion for why the helper's version stands in for
  // the plugin's own.
  readonly property string appVersion: appState.helperVersion

  // showUpdateHint is true for the one run after an update where the
  // quiet "Updated to vX" hint should show in the window.
  readonly property bool showUpdateHint: appState.showUpdateHint

  // whatsNewReleases are the committed whats-new.json's releases,
  // newest first, for the "What's new" palette command's overlay.
  readonly property var whatsNewReleases: appState.whatsNewReleases

  // pendingAuth is the sign-in step an account is waiting on, or null.
  readonly property var pendingAuth: appState.pendingAuth

  // accountNotice is the most recent account.notice message, or "" once dismissed.
  readonly property string accountNotice: appState.accountNotice

  // readReceipts mirrors the last readReceipts value sent to the helper,
  // true until applySettings or toggleReadReceipts says otherwise: off
  // means incognito mode, so the footer can show it quietly and the
  // palette's "Toggle read receipts" command knows which way to flip.
  property bool readReceipts: true

  // reopenAfterRestart mirrors the "Reopen after restart" setting.
  property bool reopenAfterRestart: true

  // _lastSettings is the plugin settings object last given to
  // applySettings, kept so toggleReadReceipts can resend every other
  // setting unchanged alongside the one it flips.
  property var _lastSettings: ({})

  // _defaultSound and _serviceSounds are the manifest notification sound
  // settings, keyed by service id for the per-service ones; a
  // conversation's own custom sound wins over these.
  property string _defaultSound: ""
  property var _serviceSounds: ({})

  // soundPlayer plays a notification sound's file:// URL; tests override it with a fake.
  property var soundPlayer: null

  // doNotDisturbCheck lets a test fake the do-not-disturb check; null uses doNotDisturb below.
  property var doNotDisturbCheck: null

  // _dndActive/_dndCheckedAt cache the last real do-not-disturb answer, so
  // a burst of arrivals within _dndCacheMs reuses it instead of starting
  // the isDnd process again for every message.
  property bool _dndActive: false
  property real _dndCheckedAt: 0
  property int _dndCacheMs: 5000

  // _lastSoundPlayedAt/_soundThrottleMs bound an arriving message's own
  // sound to at most one play per window, so a flood of notifications
  // cannot overlap sounds or queue up a pile of them.
  property real _lastSoundPlayedAt: 0
  property int _soundThrottleMs: 1000

  // _soundRuntimeSource is the sound effect engine to load; overridable so tests can
  // simulate a machine without QtMultimedia.
  property url _soundRuntimeSource: Qt.resolvedUrl("components/NotificationSoundRuntime.qml")

  // shell is the host facade Omarchy injects after creating this service,
  // used to summon the panel open on a conversation when a notification is
  // clicked. Never `required`: Quickshell refuses to load a service that
  // declares one, and the host sets it after construction anyway.
  property var shell: null

  // uiState is the panel's durable state: rail filter, selection, open
  // pane, search text and drafts. It is an alias onto AppState's own
  // property so the panel can read and write it directly and still have
  // it survive the panel being destroyed on hide.
  property alias uiState: appState.uiState

  // effectiveBindings are Keymap.BINDINGS with ~/.config/omamessenger/
  // keys.conf's overrides merged in; every key-aware view reads this
  // instead of the defaults directly. Starts as the plain defaults and
  // updates once the file's first read, or any later change, finishes.
  property var effectiveBindings: Keymap.BINDINGS

  // keyBindingConflicts/keyBindingErrors are keys.conf's own report: a
  // conflict is two actions that ended up wanting the same key, where
  // the default won; an error is a line that named an unknown action or
  // gave no valid key. Both are empty with no file, or while it is
  // still loading.
  property var keyBindingConflicts: []
  property var keyBindingErrors: []

  // _keyConfigPath is where keys.conf lives, following XDG_CONFIG_HOME.
  readonly property string _keyConfigPath: KeyBindings.configPath(Quickshell.env("HOME"), Quickshell.env("XDG_CONFIG_HOME"))

  // _whatsNewPath is the committed whats-new.json shipped alongside this
  // plugin's own files, resolved the same way HelperProcess resolves
  // the launcher and installer scripts.
  readonly property string _whatsNewPath: String(Qt.resolvedUrl("../whats-new.json")).replace("file://", "")

  // _keyConfigMissing is true once the first read has confirmed the
  // file does not exist yet, so openKeyConfigFile knows to seed it.
  property bool _keyConfigMissing: false

  // event is emitted for every notification the helper sends, after it
  // has been applied to the state above.
  signal event(string name, var data)

  // windowShown is whether the window is showing right now, used by
  // toggleFromBar to tell a closing click from an opening one.
  property bool windowShown: false

  // request sends method with params and calls callback(error, result)
  // once the helper replies.
  function request(method: string, params: var, callback: var): void {
    rpcClient.request(method, params, callback);
  }

  // installHelper downloads the pinned helper release and starts it. The
  // panel calls this itself the first time it opens with the helper
  // missing or out of date; it is also the Retry button's action after a
  // failed install.
  function installHelper(): void {
    helperProcess.install();
  }

  // start runs the helper again after quit().
  function start(): void {
    helperProcess.start();
  }

  // quit stops the helper, and with it every notification, until start().
  function quit(): void {
    helperProcess.stop();
  }

  // applySettings forwards the plugin's settings to the helper. The
  // fallback passed to Settings.withDefaults is root.readReceipts, its
  // own current value, not the manifest default: Omarchy only sends a
  // bar widget the settings the user has changed there, so an unrelated
  // change (a mute edit, a plugin reload) would otherwise re-forward
  // {} and silently undo a readReceipts flip the palette's own command
  // just made. An explicit readReceipts from Omarchy itself still wins.
  function applySettings(settings: var): void {
    root._lastSettings = settings ?? {};
    const merged = Settings.withDefaults(settings, root.readReceipts);
    root.readReceipts = merged.readReceipts;
    root._defaultSound = merged.defaultNotificationSound;
    root._serviceSounds = {
      whatsapp: merged.whatsappNotificationSound,
      telegram: merged.telegramNotificationSound,
      signal: merged.signalNotificationSound,
    };
    root.reopenAfterRestart = Settings.reopenAfterRestart(settings);
    root.request("settings.apply", merged, function() {});
  }

  // markWindowOpen records that the window is now open, so a later restart reopens it.
  function markWindowOpen(): void {
    root.windowShown = true;
    root.request("ui.setWindowOpen", { open: true }, function() {});
  }

  // noteWindowHidden records the window going away without saying whether the
  // user meant it, leaving the stored reopen state alone.
  function noteWindowHidden(): void {
    root.windowShown = false;
  }

  // toggleFromBar opens or closes the window for a bar icon click through shell.
  function toggleFromBar(shell: var, pluginId: string): void {
    if (root.windowShown) root.markWindowClosed();
    if (shell && typeof shell.toggle === "function") shell.toggle(pluginId, "{}");
  }

  // markWindowClosed records a deliberate close so the window stays shut after a restart.
  function markWindowClosed(): void {
    root.windowShown = false;
    root.request("ui.setWindowOpen", { open: false }, function() {});
  }

  // toggleReadReceipts flips incognito read receipts and tells the
  // helper at once, for the command palette's "Toggle read receipts".
  function toggleReadReceipts(): void {
    root.applySettings(Object.assign({}, root._lastSettings, { readReceipts: !root.readReceipts }));
  }

  // playNotificationSoundForConversation previews conversation's sound via the
  // same path a real arrival uses, for the "Play notification sound" command.
  // outcome, if given, gets "played", "silent" or "doNotDisturb".
  function playNotificationSoundForConversation(conversation: var, outcome: var): void {
    if (!conversation || typeof conversation.id !== "string") return;

    root._playNotificationSound({
      conversationId: conversation.id,
      service: conversation.service,
      hasCustomSound: conversation.notificationSound === "custom"
    }, outcome, false);
  }

  // openKeyConfigFile is the palette's "Open key bindings file" command: it seeds
  // keys.conf on first use, then opens it via the helper's files.open (see docs/decisions.md).
  function openKeyConfigFile(): void {
    if (root._keyConfigMissing) keysFile.setText(KeyBindings.template(Keymap.BINDINGS));

    root.request("files.open", { path: root._keyConfigPath }, function(error) {
      if (error) console.warn("files.open failed: code=" + error.code);
    });
  }

  // _applyKeyConfig re-merges keys.conf's text into effectiveBindings,
  // called on every load, whether the first one or a later reload.
  function _applyKeyConfig(text: string): void {
    const parsed = KeyBindings.parseConfig(text);
    const merged = KeyBindings.merge(Keymap.BINDINGS, parsed.overrides);

    root.effectiveBindings = merged.bindings;
    root.keyBindingConflicts = merged.conflicts;
    root.keyBindingErrors = parsed.errors;
  }

  // _sayHello greets the helper once it is ready and loads the accounts.
  function _sayHello(): void {
    root.request("hello", {}, function(error, result) {
      if (error) return;

      appState.applyHello(result);
      // The helper keeps settings in memory only, so a restarted one
      // runs on its defaults until the bar widget's settings change
      // again; resending them after every hello, including the first
      // one after a restart, keeps the helper in step with whatever
      // this run last knew, even before Omarchy forwards anything new.
      root.applySettings(root._lastSettings);
      root._checkWhatsNew();
      windowReopen.check();
      root.request("accounts.list", {}, function(listError, accounts) {
        if (listError) return;
        appState.setInitialAccounts(accounts);
      });
    });
  }

  // _checkWhatsNew asks the helper which "What's new" version the user
  // has already seen, decides whether the quiet update hint should show
  // this run, then records the running version as seen so it never
  // shows again for it. Asking the helper again after a reconnect within
  // the same Service lifetime is harmless: by then it already holds the
  // version this call itself just recorded, so shouldShowHint says no
  // the second time.
  function _checkWhatsNew(): void {
    root.request("whatsNew.getSeenVersion", {}, function(error, result) {
      if (error) return;

      // Never lowered once raised: a reconnect within the same run asks
      // again (see this function's own header comment) and must not
      // flip an already-showing hint back off for the rest of the run.
      appState.showUpdateHint = appState.showUpdateHint || WhatsNew.shouldShowHint(appState.helperVersion, result.version);
      root.request("whatsNew.setSeenVersion", { version: appState.helperVersion }, function() {});
    });
  }

  // _handleEvent applies a notification to the durable state before
  // forwarding it to the panel.
  function _handleEvent(name: string, data: var): void {
    if (name === "account.updated") appState.applyAccountUpdated(data);
    else if (name === "account.removed") appState.applyAccountRemoved(data);
    else if (name === "account.notice") appState.applyAccountNotice(data);
    else if (name === "auth.step") appState.applyAuthStep(data);
    else if (name === "unread.changed") appState.applyUnreadChanged(data);
    else if (name === "notification.clicked") root._openOnNotificationClick(data);
    else if (name === "notification.sound") root._playNotificationSound(data, null, true);

    root.event(name, data);
  }

  // clearAccountNotice forgets the current account notice so it does not reappear.
  function clearAccountNotice(): void {
    appState.accountNotice = "";
  }

  // _playNotificationSound decides whether anything would play before
  // touching do-not-disturb at all, so a silent decision (no sound
  // configured anywhere) never starts the isDnd check or its process.
  // fromEvent is true only for a real arrival: there, the do-not-disturb
  // answer is cached briefly and playback is throttled, so a message
  // flood cannot fork a process or pile up overlapping sounds per
  // message; a manual preview always checks fresh and always plays.
  // outcome is called the same way playNotificationSoundForConversation's is.
  function _playNotificationSound(data: var, outcome: var, fromEvent: bool): void {
    if (!data || typeof data.conversationId !== "string") return;

    const decision = root._resolveSoundDecision(data);
    if (decision.source === "silent") { if (outcome) outcome("silent"); return; }

    root._checkDoNotDisturb(fromEvent, function(active) {
      if (active) { if (outcome) outcome("doNotDisturb"); return; }
      root._playResolvedSound(data, decision, outcome, fromEvent);
    });
  }

  // _resolveSoundDecision applies lib/NotificationSound.js's precedence to
  // data's own sound settings.
  function _resolveSoundDecision(data: var): var {
    const serviceSound = root._serviceSounds[data.service] ?? "";
    return NotificationSound.resolve(!!data.hasCustomSound, serviceSound, root._defaultSound);
  }

  // _checkDoNotDisturb answers callback(active). useCache reuses the last
  // real answer within _dndCacheMs instead of asking Omarchy's shell again;
  // a fresh answer is always cached for the next call either way.
  function _checkDoNotDisturb(useCache: bool, callback: var): void {
    const now = Date.now();
    if (useCache && NotificationThrottle.isDndCacheValid(root._dndCheckedAt, now, root._dndCacheMs)) {
      callback(root._dndActive);
      return;
    }

    const check = root.doNotDisturbCheck ?? doNotDisturb.check;
    check(function(active) {
      root._dndActive = active;
      root._dndCheckedAt = Date.now();
      callback(active);
    });
  }

  // _playResolvedSound fetches and plays decision's sound, unless throttle
  // is set and a sound already played within _soundThrottleMs, in which
  // case this arrival is dropped silently.
  function _playResolvedSound(data: var, decision: var, outcome: var, throttle: bool): void {
    const now = Date.now();
    if (throttle && !NotificationThrottle.canPlaySound(root._lastSoundPlayedAt, now, root._soundThrottleMs)) return;

    root._lastSoundPlayedAt = now;
    root._fetchAndPlaySound(data, decision, outcome);
  }

  // _fetchAndPlaySound asks the helper for decision's sound file, then plays it.
  function _fetchAndPlaySound(data: var, decision: var, outcome: var): void {
    const params = decision.source === "conversation"
      ? { conversationId: data.conversationId }
      : { service: decision.source === "default" ? "default" : data.service, path: decision.path };

    root.request("sounds.fetch", params, function(error, result) {
      if (error || !result || !result.path) return;
      root._playSoundFile(result.path);
      if (outcome) outcome("played");
    });
  }

  // _playSoundFile hands path's file:// URL to soundPlayer or the loaded runtime engine.
  function _playSoundFile(path: string): void {
    const player = root.soundPlayer ?? (soundRuntime.status === Loader.Ready ? soundRuntime.item : null);
    if (!player) return;

    player.play(Links.fileURL(path));
  }

  // _openOnNotificationClick summons the panel open on the conversation a
  // clicked notification carried, the same way the bar widget summons it.
  // Without a shell facade (a host too old to inject one, or a test) this
  // does nothing; the event still reaches the panel through root.event.
  function _openOnNotificationClick(data: var): void {
    if (!root.shell || typeof root.shell.summon !== "function") return;
    if (!data || typeof data.conversationId !== "string" || !data.conversationId) return;

    root.shell.summon("io.github.omamessenger", JSON.stringify({ conversationId: data.conversationId }));
  }

  AppState {
    id: appState
  }

  WindowReopen {
    id: windowReopen
    request: root.request
    shell: root.shell
    reopenAfterRestart: root.reopenAfterRestart
  }

  HelperProcess {
    id: helperProcess

    onStatusChanged: {
      if (helperProcess.status === "ready") root._sayHello();
      else rpcClient.cancelPending();
    }
  }

  RpcClient {
    id: rpcClient
    transport: helperProcess

    onEvent: function(name, data) { root._handleEvent(name, data); }
  }

  // soundRuntime loads the sound effect engine from its own file, since it imports
  // the optional QtMultimedia module not every Omarchy install has.
  Loader {
    id: soundRuntime
    source: root._soundRuntimeSource
  }

  // doNotDisturb is the real, read-only check against Omarchy's shell.
  DoNotDisturb {
    id: doNotDisturb
  }

  // keysFile holds ~/.config/omamessenger/keys.conf's overrides. Watched
  // so editing it takes effect live, the same way Omarchy's own shell
  // watches a user config file; QS_DISABLE_FILE_WATCHER (set when
  // Omarchy launches the shell) only turns off reloading this plugin's
  // own QML on a source change, not a FileView's own file watch.
  FileView {
    id: keysFile
    path: root._keyConfigPath
    watchChanges: true
    printErrors: false

    onLoaded: {
      root._keyConfigMissing = false;
      root._applyKeyConfig(text());
    }
    onLoadFailed: function(error) {
      root._keyConfigMissing = error === FileViewError.FileNotFound;
      root._applyKeyConfig("");
    }
    // text() is stale inside fileChanged itself; reload() re-reads the
    // file fresh and reports back through onLoaded/onLoadFailed.
    onFileChanged: reload()
  }

  // whatsNewFile holds the committed whats-new.json shipped with the
  // plugin. WhatsNew.parse never throws, so malformed JSON just means
  // an empty "What's new" list rather than a broken overlay; no watch,
  // since it only ever changes with the plugin's own files, which is
  // already a full reload.
  FileView {
    id: whatsNewFile
    path: root._whatsNewPath
    printErrors: false

    onLoaded: appState.whatsNewReleases = WhatsNew.parse(text())
    onLoadFailed: appState.whatsNewReleases = []
  }
}
