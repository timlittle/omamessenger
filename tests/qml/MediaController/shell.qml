// Checks MediaController's download-failure wiring against a scripted
// service: opening a video whose media.fetch fails with a reason that
// means the file is truly gone (not-found) reports a specific sentence
// naming the media's kind, rather than the helper's generic "something
// went wrong" text; a reason that is worth retrying (a plain timeout)
// keeps that generic text instead. The sentence's own wording is
// Format.mediaUnavailableMessage's job, proven exhaustively in
// tests/unit/format.test.cjs; this only checks the controller reaches it
// with the right media kind and reason.
//
// It also checks the fix for clicking a video or file repeatedly:
// opening the same id twice before media.fetch answers sends only one
// fetch and opens the result only once, and opening it again right
// after that open (or an already-cached id's, back to back) is ignored
// as a repeat rather than opening a second player — this is the
// cooldown MediaOpen.canOpen decides, proven exhaustively in
// tests/unit/mediaopen.test.cjs; this only checks the wiring: the
// cooldown is per message (a different message still opens at once)
// and it clears once mediaOpenCooldownMs has actually passed.
//
// Finally, it checks a race between a silent prefetch (ConversationController.
// fetchMedia, the same call a voice note's or photo's row makes the moment
// it becomes visible) and a deliberate open that follows before that
// prefetch has answered: the open must still open the file once the one
// shared fetch comes back, rather than being dropped because a fetch for
// that id was already in flight. This is the bug behind
// tests/qml/VoicePlayback's own intermittent failure - there the race
// shows up as the play button never flipping to pause, because a voice
// note's prefetch and its own open both call downloadMedia for the same id.
// openExternally stands in for the real Qt.openUrlExternally throughout,
// so "opens" here means this test's own recorder, never a real external
// application.
//
// Last, it checks that a video whose playback can actually work in the
// in-app viewer (a videoController reporting QtMultimedia available, or
// a real GIF file) opens into that viewer instead of falling through
// to the plain download-and-open path every other check here exercises,
// and that copying or saving a message's media sets a brief
// confirmation naming what happened, rather than doing it silently.
//
// It also checks a media.fetch result flagged risky opens the
// risky-open question instead of handing the file to openExternally,
// that cancelling leaves it unopened, and that clicking the same file
// again and confirming does open it, reusing the cached path and
// risky verdict rather than fetching it again; and that a late download
// for another file never swaps an open question's target.
//
// Finally, it reproduces a security review's own scenario: an edit
// changes a message's media kind - a voice note turned into a photo,
// say - while that message's own media.fetch is still in flight. The
// stale answer that follows must never write its path or verdicts
// back onto the row (MessageTimeline's own mergeRow already cleared
// them the moment the edit landed), and must start a fresh fetch for
// the row's current media instead, so whichever view is now showing
// it still gets a file media.fetch actually checked for that kind
// (see docs/decisions.md).
import QtQuick
import Quickshell
import "ui/controllers"
import "Check.js" as Check

ShellRoot {
  id: root

  // openCalls records every path controller.openExternally was asked to
  // open, standing in for the real Qt.openUrlExternally.
  property var openCalls: []

  QtObject {
    id: service

    property var uiState: ({})
    property var accounts: []
    // initialMessages seeds an undownloaded video and file for the
    // failure checks below, an already-cached video (v2) for the
    // repeated-click-on-cached-media check (a file, unlike a photo or
    // an available voice player, always falls through openMedia's plain
    // download-and-open path), and a third, never-clicked cached video
    // (v3) the cross-message cooldown check opens while v2 is on its
    // own cooldown, so that check never depends on another one's timing,
    // and a fourth, never-clicked undownloaded video (v4) the prefetch
    // race check uses, so it never depends on any id another check has
    // already fetched or cached, and a fifth, never-clicked undownloaded
    // video (v5) the sending service marked animated, for the check that
    // fetchMedia always sends media.fetch's auto flag, even for one.
    // v6 and v7, both never-clicked and undownloaded, are for the
    // toggleVideo checks below: one media.fetch answers unplayable, the
    // other playable.
    property var initialMessages: [
      { id: "v1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: 30, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "" },
      { id: "v2", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: 20, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "/tmp/v2.mp4" },
      { id: "f1", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]", outgoing: false, status: "received", created: 10, media: { kind: "file", fileName: "notes.pdf" }, mediaPath: "" },
      { id: "v3", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: 5, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "/tmp/v3.mp4" },
      { id: "v4", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: 1, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "" },
      { id: "v5", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: 0, media: { kind: "video", width: 800, height: 600, duration: 5, animated: true }, mediaPath: "" },
      { id: "v6", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: -1, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "" },
      { id: "v7", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: -2, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "" },
      // r1 is a never-clicked undownloaded file, for the risky-open
      // question check, which answers its media.fetch itself rather
      // than reusing another check's own fixture.
      { id: "r1", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]", outgoing: false, status: "received", created: -3, media: { kind: "file", fileName: "invoice.html" }, mediaPath: "" },
      // r2 is a never-clicked undownloaded file whose message list is
      // cleared while its download is still in flight.
      { id: "r2", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]", outgoing: false, status: "received", created: -4, media: { kind: "file", fileName: "invoice.pdf" }, mediaPath: "" },
      // race1 and race2 are undownloaded risky files for the late
      // download check.
      { id: "race1", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]", outgoing: false, status: "received", created: -4.5, media: { kind: "file", fileName: "race1.html" }, mediaPath: "" },
      { id: "race2", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]", outgoing: false, status: "received", created: -4.6, media: { kind: "file", fileName: "race2.pdf" }, mediaPath: "" },
      // r3 is a never-clicked undownloaded risky file for the
      // key-ignore-window check, which answers its media.fetch itself
      // rather than reusing r1's already-cached answer.
      { id: "r3", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]", outgoing: false, status: "received", created: -4.7, media: { kind: "file", fileName: "invoice3.html" }, mediaPath: "" },
      // v8 and a1 carry a mediaPath already set, the same as a row
      // loaded straight from messages.list would, but never fetched in
      // this session: no play fetch has answered for them yet, for the
      // checks that toggleVideo and openMedia's voice/audio path must
      // still ask media.fetch for a play copy before deciding, rather
      // than trust a cached mediaPlayPath that was never actually
      // checked.
      { id: "v8", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: -5, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "/tmp/v8-cached.mp4" },
      { id: "a1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Audio]", outgoing: false, status: "received", created: -6, media: { kind: "audio", duration: 9, fileName: "song.mp3" }, mediaPath: "/tmp/a1-cached.ogg" },
      // stale1 is a never-clicked undownloaded voice note, for the
      // security review's own scenario: an edit swaps its media for a
      // photo while its own media.fetch is still in flight.
      { id: "stale1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Voice note]", outgoing: false, status: "received", created: -7, media: { kind: "voice", duration: 3 }, mediaPath: "" },
      // rt1 is a never-clicked undownloaded photo, for the round-trip
      // scenario: its own media.fetch is still in flight when an edit
      // swaps it for a document and then straight back to this exact
      // same photo, so the row's own before-and-after signature
      // compares equal even though a document's own raw bytes were
      // the ones actually downloaded while it was in flight.
      { id: "rt1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Photo]", outgoing: false, status: "received", created: -7.5, media: { kind: "photo", width: 400, height: 300, size: 1000 }, mediaPath: "" },
      // v9 and vn1, both never-clicked and undownloaded, are for the
      // play-never-joins-a-download-only-fetch check: a video and a
      // voice note, each asked for with a silent, download-only
      // prefetch first, then a play click before that prefetch answers.
      { id: "v9", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: -8, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "" },
      { id: "vn1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Voice note]", outgoing: false, status: "received", created: -9, media: { kind: "voice", duration: 3 }, mediaPath: "" },
      // v10 is a never-clicked, never-fetched video with a mediaPath
      // already cached, used by exactly one check (the videoController
      // "unavailable" fallback) so its own cooldown and play-known
      // state never interact with another check's.
      { id: "v10", conversationId: "c1", senderId: "s", senderName: "S", text: "[Video]", outgoing: false, status: "received", created: -10, media: { kind: "video", width: 800, height: 600, duration: 5 }, mediaPath: "/tmp/v10.mp4" },
      // bound1 is a never-clicked undownloaded photo for the bounded
      // stale-refetch check: its own media.fetch keeps answering for a
      // different kind every time, with the row itself never updating,
      // the ping-pong scenario a security review found.
      { id: "bound1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Photo]", outgoing: false, status: "received", created: -11, media: { kind: "photo", width: 400, height: 300, size: 2000 }, mediaPath: "" }
    ];
    // pendingFetch holds each media.fetch callback until the test answers it.
    property var pendingFetch: ({})
    // fetchRequests records every message id media.fetch was called for,
    // in order, so a click that should have been suppressed shows up as
    // an extra entry rather than silently passing.
    property var fetchRequests: []
    // fetchParams records the full params object of the most recent
    // media.fetch call for each message id, so a check can confirm
    // whether auto was actually sent.
    property var fetchParams: ({})
    // copyRequests records every message id media.copy was called for,
    // in place of the removed wl-copy shell-out.
    property var copyRequests: []

    function request(method, params, callback) {
      if (method === "messages.list") { callback(null, { hasMore: false, messages: service.initialMessages }); return; }
      if (method === "media.fetch") {
        service.fetchRequests.push(params.messageId);
        service.fetchParams[params.messageId] = params;
        service.pendingFetch[params.messageId] = callback;
        return;
      }
      // A path deliberately outside any real home directory, so the
      // check below never depends on what $HOME happens to be on the
      // machine actually running this test.
      if (method === "media.save") { callback(null, { path: "/mnt/media-save-test/v2.mp4" }); return; }
      if (method === "media.copy") { service.copyRequests.push(params.messageId); callback(null, {}); return; }
      callback(null, {});
    }
  }

  ConversationController {
    id: controller
    service: service
    openExternally: (path) => root.openCalls.push(path)
    // Short enough that waiting it out in cooldownTimer below costs the
    // test run almost nothing, while still being a real, positive delay
    // rather than 0.
    mediaOpenCooldownMs: 80
    // Same reasoning as mediaOpenCooldownMs above, for riskyIgnoreTimer.
    riskyConfirmIgnoreMs: 80
  }

  // fakeVideoController stands in for the real VideoController's own
  // QtMultimedia probe, so checkOpenMediaPlaysAVideoInline can set it
  // available without needing QtMultimedia to actually be
  // loaded.
  QtObject {
    id: fakeVideoController
    property bool available: true
    property string playingId: ""
    // toggleCalls records every id toggleVideo actually selected for
    // in-window playback, so checkToggleVideoGatesOnPlayable can tell
    // a video the helper validated apart from one it refused.
    property var toggleCalls: []

    function toggle(id) {
      fakeVideoController.toggleCalls.push(id);
      fakeVideoController.playingId = fakeVideoController.playingId === id ? "" : id;
    }
    function select(id) { fakeVideoController.playingId = id; }
    function deselect(id) { if (fakeVideoController.playingId === id) fakeVideoController.playingId = ""; }
  }

  // fakeVoiceController stands in for the real VoiceNoteController, so
  // checkOpenMediaRefetchesACachedVoiceOrAudioPathWithAnUnknownVerdict
  // can tell a voice note or audio message that reached the in-window
  // player apart from one that fell through to opening externally.
  QtObject {
    id: fakeVoiceController
    property bool available: true
    // calls records every {id, path, durationHintMs} toggle actually
    // received.
    property var calls: []

    function toggle(id, path, durationHintMs) {
      fakeVoiceController.calls.push({ id: id, path: path, durationHintMs: durationHintMs });
    }
  }

  // viewer is wired up only for that one check: every other check above
  // intentionally leaves photoViewer and videoController unset, so a
  // video with neither falls all the way through to openExternally, the
  // way it always did.
  PhotoViewerController {
    id: viewer
    conversation: controller
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.run()
  }

  // cooldownTimer waits past controller's cooldown before
  // checkCooldownClearsAfterItPasses re-opens v2, so the check proves
  // the cooldown actually expires rather than only that it blocks.
  Timer {
    id: cooldownTimer
    interval: 150
    onTriggered: root.finishAfterCooldown()
  }

  // riskyIgnoreTimer waits past controller's risky-open key-ignore
  // window before finishAfterRiskyIgnoreWindow tries the same key
  // again, so the check proves the window actually clears rather than
  // only that it blocks.
  Timer {
    id: riskyIgnoreTimer
    interval: 150
    onTriggered: root.finishAfterRiskyIgnoreWindow()
  }

  // answerFetch resolves a held media.fetch call with error.
  function answerFetch(id, error) {
    const callback = service.pendingFetch[id];
    delete service.pendingFetch[id];
    callback(error, null);
  }

  // answerFetchSuccess resolves a held media.fetch call with path and,
  // for a check that cares, a play copy: playable true means
  // media.fetch answered with playPath set (to path itself, standing
  // in for whatever the transcoder would have produced), false means
  // no play copy at all, the same as play never being asked for or
  // the transcode failing.
  function answerFetchSuccess(id, path, playable) {
    const callback = service.pendingFetch[id];
    delete service.pendingFetch[id];
    callback(null, { path: path, playPath: playable ? path : "" });
  }

  // answerFetchSuccessServedAs resolves a held media.fetch call with
  // path, kind and mediaSize, the same as a real helper's result now
  // carries (see docs/api.md): kind and mediaSize report what the
  // fetch actually served, which can be a different kind from
  // whatever the row reads as by the time this answer arrives.
  function answerFetchSuccessServedAs(id, path, kind, mediaSize) {
    const callback = service.pendingFetch[id];
    delete service.pendingFetch[id];
    callback(null, { path: path, kind: kind, mediaSize: mediaSize });
  }

  // answerFetchSuccessRisky resolves a held media.fetch call with path,
  // flagged risky, the same as the helper does for active or
  // executable content (see app.MediaRisk and docs/decisions.md).
  function answerFetchSuccessRisky(id, path) {
    const callback = service.pendingFetch[id];
    delete service.pendingFetch[id];
    callback(null, { path: path, risky: true });
  }

  function run(): void {
    controller.open({ id: "c1", title: "Group" });

    if (!root.checkTrulyGoneReasonNamesTheKind()) return;
    if (!root.checkRetryableReasonKeepsTheGenericText()) return;
    if (!root.checkRapidClicksFetchAndOpenOnce()) return;
    if (!root.checkCachedMediaOpensOnceForBackToBackClicks()) return;
    if (!root.checkDifferentMessageStillOpensDuringAnothersCooldown()) return;
    if (!root.checkOpenDuringAnInFlightPrefetchStillOpensOnceAnswered()) return;
    if (!root.checkStaleMediaFetchNeverWritesBackAfterAnEditChangesKind()) return;
    if (!root.checkStaleMediaFetchNeverWritesBackAfterARoundTripEditRestoresTheSameSignature()) return;
    if (!root.checkStaleAnswersStopAfterABoundedNumberOfRefetchesAndAnUpdateReEnablesFetching()) return;

    cooldownTimer.start();
  }

  // finishAfterCooldown runs once cooldownTimer fires, after
  // mediaOpenCooldownMs has actually passed.
  function finishAfterCooldown(): void {
    if (!root.checkCooldownClearsAfterItPasses()) return;
    if (!root.checkOpenMediaPlaysAVideoInline()) return;
    if (!root.checkOpenMediaOpensVideoExternallyWithNoAvailablePlayer()) return;
    if (!root.checkCopyMediaShowsAConfirmation()) return;
    if (!root.checkSaveMediaShowsWhereItWentWithHomeFolded()) return;
    if (!root.checkFetchMediaAlwaysSendsAutoAndRetryMediaDoesNot()) return;
    if (!root.checkToggleVideoGatesOnPlayable()) return;
    if (!root.checkToggleVideoRefetchesACachedPathWithAnUnknownVerdict()) return;
    if (!root.checkOpenMediaRefetchesACachedVoiceOrAudioPathWithAnUnknownVerdict()) return;
    if (!root.checkRiskyMediaAsksBeforeOpeningAndRespectsTheAnswer()) return;
    if (!root.checkRiskyOpenIgnoresKeysRightAfterItAppears()) return;
  }

  // finishAfterRiskyIgnoreWindow runs once riskyIgnoreTimer fires, after
  // riskyConfirmIgnoreMs has actually passed.
  function finishAfterRiskyIgnoreWindow(): void {
    if (controller.run("openConfirm.accept") !== true || controller.riskyOpenConfirmOpen
        || root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/r3.html") {
      Check.fail("the same key, after the ignore window passed, did not open the file: " + JSON.stringify(root.openCalls));
      return;
    }

    if (!root.checkPlayRequestNeverJoinsADownloadOnlyFetch()) return;
    // Clears the whole timeline, so nothing after this may assume a
    // loaded row again.
    if (!root.checkRiskyVerdictSurvivesTheListBeingCleared()) return;

    console.log("PASS MediaController");
    Qt.exit(0);
  }

  // checkToggleVideoRefetchesACachedPathWithAnUnknownVerdict verifies
  // the fix for a row loaded with mediaPath already set (as a previous
  // session, or messages.list itself, could carry it) but no
  // media.fetch answer yet in this one: toggleVideo must still call
  // media.fetch before deciding, rather than trust mediaPlayable's
  // unset "false" default and fall through to opening externally.
  // Once that fetch answers playable, the video plays inline, never
  // also opening externally.
  function checkToggleVideoRefetchesACachedPathWithAnUnknownVerdict(): bool {
    root.openCalls = [];
    service.fetchRequests = [];
    fakeVideoController.toggleCalls = [];
    controller.videoController = fakeVideoController;

    controller.toggleVideo("v8");
    if (service.fetchRequests.length !== 1 || service.fetchRequests[0] !== "v8")
      return Check.fail("toggleVideo did not call media.fetch for a cached path with no known verdict: " + JSON.stringify(service.fetchRequests));
    if (root.openCalls.length !== 0)
      return Check.fail("toggleVideo opened the cached path externally before media.fetch even answered: " + JSON.stringify(root.openCalls));

    root.answerFetchSuccess("v8", "/tmp/v8-cached.mp4", true);

    if (!fakeVideoController.toggleCalls.includes("v8"))
      return Check.fail("a cached video did not play inline once media.fetch reported it playable");
    if (root.openCalls.length !== 0)
      return Check.fail("a cached, playable video also opened externally: " + JSON.stringify(root.openCalls));

    controller.videoController = null;
    return true;
  }

  // checkOpenMediaRefetchesACachedVoiceOrAudioPathWithAnUnknownVerdict
  // verifies the same fix for openMedia's voice/audio path
  // (_toggleVoice): an audio message (media.kind "audio") with a
  // cached mediaPath but no media.fetch answer yet still calls
  // media.fetch before deciding, and plays inline through the voice
  // controller once it answers playable, exactly like a real voice
  // note would.
  function checkOpenMediaRefetchesACachedVoiceOrAudioPathWithAnUnknownVerdict(): bool {
    root.openCalls = [];
    service.fetchRequests = [];
    fakeVoiceController.calls = [];
    controller.voiceController = fakeVoiceController;

    controller.openMedia("a1");
    if (service.fetchRequests.length !== 1 || service.fetchRequests[0] !== "a1")
      return Check.fail("opening a cached audio message with no known verdict did not call media.fetch: " + JSON.stringify(service.fetchRequests));

    root.answerFetchSuccess("a1", "/tmp/a1-cached.ogg", true);

    if (fakeVoiceController.calls.length !== 1 || fakeVoiceController.calls[0].id !== "a1")
      return Check.fail("a cached audio message did not play inline once media.fetch reported it playable: " + JSON.stringify(fakeVoiceController.calls));
    if (root.openCalls.length !== 0)
      return Check.fail("a cached, playable audio message also opened externally: " + JSON.stringify(root.openCalls));

    controller.voiceController = null;
    return true;
  }

  // checkToggleVideoGatesOnPlayable verifies toggleVideo never selects
  // a video for in-window playback until media.fetch has validated it:
  // an unvalidated one (v6) opens externally instead, exactly the
  // fallback a click already takes while in-window playback cannot
  // work on this machine at all; a validated one (v7) selects through
  // videoController.toggle instead, and never also opens externally.
  function checkToggleVideoGatesOnPlayable(): bool {
    root.openCalls = [];
    controller.videoController = fakeVideoController;

    controller.toggleVideo("v6");
    root.answerFetchSuccess("v6", "/tmp/v6.mp4", false);
    if (fakeVideoController.toggleCalls.includes("v6")) return Check.fail("an unvalidated video was selected for in-window playback anyway");
    if (!root.openCalls.includes("/tmp/v6.mp4")) return Check.fail("an unvalidated video did not fall back to opening externally");

    controller.toggleVideo("v7");
    root.answerFetchSuccess("v7", "/tmp/v7.mp4", true);
    if (!fakeVideoController.toggleCalls.includes("v7")) return Check.fail("a validated video was never selected for in-window playback");
    if (root.openCalls.includes("/tmp/v7.mp4")) return Check.fail("a validated video also opened externally");

    controller.videoController = null;
    return true;
  }

  // checkRiskyMediaAsksBeforeOpeningAndRespectsTheAnswer verifies a
  // media.fetch result flagged risky opens the risky-open question
  // instead of handing the file to openExternally; cancelling leaves it
  // unopened, and clicking again and confirming opens it, reusing the
  // cached path and risky verdict rather than fetching it again.
  function checkRiskyMediaAsksBeforeOpeningAndRespectsTheAnswer(): bool {
    root.openCalls = [];

    controller.openMedia("r1");
    root.answerFetchSuccessRisky("r1", "/tmp/r1.html");

    if (!controller.riskyOpenConfirmOpen)
      return Check.fail("riskyOpenConfirmOpen = false after a risky media.fetch result, want true");
    if (root.openCalls.length !== 0)
      return Check.fail("openCalls = " + JSON.stringify(root.openCalls) + ", want none before the question is answered");

    controller.cancelRiskyOpen();
    if (controller.riskyOpenConfirmOpen || root.openCalls.length !== 0)
      return Check.fail("cancelRiskyOpen left the question open, or opened the file anyway");

    // The same file, already cached and already known risky, asks
    // again on a second click rather than remembering a cancelled
    // answer; confirming this time actually opens it.
    controller.openMedia("r1");
    if (!controller.riskyOpenConfirmOpen)
      return Check.fail("a second click of the same risky file did not ask again");

    controller.confirmRiskyOpen();
    if (controller.riskyOpenConfirmOpen || root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/r1.html")
      return Check.fail("confirmRiskyOpen = " + JSON.stringify(root.openCalls) + ", want exactly one open of /tmp/r1.html");

    return root.checkLateDownloadNeverReplacesAnOpenRiskyQuestion();
  }

  // checkLateDownloadNeverReplacesAnOpenRiskyQuestion checks race1's
  // download, finishing after race2's question opened, leaves the
  // question naming and opening race2.
  function checkLateDownloadNeverReplacesAnOpenRiskyQuestion(): bool {
    root.openCalls = [];

    controller.openMedia("race1");
    controller.openMedia("race2");

    root.answerFetchSuccessRisky("race2", "/tmp/race2.html");
    // race2 claims to be a PDF; the question must name its real type.
    const wantSentAs = "Sent as: race2.pdf";
    const wantOpensAs = "Opens as: a web page (.html)";
    if (!controller.riskyOpenConfirmOpen || controller.riskyOpenTarget !== wantSentAs || controller.riskyOpenType !== wantOpensAs)
      return Check.fail("the risky question did not name race2's real type: " + JSON.stringify([controller.riskyOpenTarget, controller.riskyOpenType]));

    root.answerFetchSuccessRisky("race1", "/tmp/race1.html");
    if (!controller.riskyOpenConfirmOpen || controller.riskyOpenTarget !== wantSentAs || controller.riskyOpenType !== wantOpensAs)
      return Check.fail("race1's late answer changed the open question: " + JSON.stringify([controller.riskyOpenTarget, controller.riskyOpenType]));

    controller.confirmRiskyOpen();
    if (root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/race2.html")
      return Check.fail("confirming opened " + JSON.stringify(root.openCalls) + ", want exactly one open of /tmp/race2.html");

    return true;
  }

  // checkRiskyOpenIgnoresKeysRightAfterItAppears verifies the fix for a
  // keystroke landing the instant the risky-open question appears -
  // typing a reply ("yes…") just as its download finishes, say - which
  // must never reach the question's own accept: run("openConfirm.accept"),
  // the key-driven path (confirmRiskyOpen() above is the direct,
  // mouse-click path and is never delayed), does nothing right after
  // the question opens. finishAfterRiskyIgnoreWindow checks the same
  // key does open it once riskyConfirmIgnoreMs has actually passed,
  // using controller's own real Timer rather than a synchronous wait.
  function checkRiskyOpenIgnoresKeysRightAfterItAppears(): bool {
    root.openCalls = [];

    controller.openMedia("r3");
    root.answerFetchSuccessRisky("r3", "/tmp/r3.html");
    if (!controller.riskyOpenConfirmOpen)
      return Check.fail("riskyOpenConfirmOpen = false after a risky media.fetch result, want true");

    if (controller.run("openConfirm.accept") !== true)
      return Check.fail("a key routed to the risky-open question right after it appeared was not swallowed");
    if (!controller.riskyOpenConfirmOpen || root.openCalls.length !== 0)
      return Check.fail("a key sent the instant the risky-open question appeared opened the file anyway: " + JSON.stringify(root.openCalls));

    riskyIgnoreTimer.start();
    return true;
  }

  // checkRiskyVerdictSurvivesTheListBeingCleared verifies a risky file
  // still asks before opening when its message's row is gone by the
  // time its download finishes, as after switching chats or the helper
  // reconnecting mid-download: the helper's verdict comes with the
  // download, not from a row that may no longer exist.
  function checkRiskyVerdictSurvivesTheListBeingCleared(): bool {
    root.openCalls = [];

    controller.openMedia("r2");
    controller.timeline.reset();
    root.answerFetchSuccessRisky("r2", "/tmp/r2.svg");

    if (root.openCalls.length !== 0) return Check.fail("a risky file opened without asking once its row was cleared: " + JSON.stringify(root.openCalls));
    if (!controller.riskyOpenConfirmOpen) return Check.fail("riskyOpenConfirmOpen = false for a risky file whose row was cleared, want true");

    controller.cancelRiskyOpen();
    return true;
  }

  // checkPlayRequestNeverJoinsADownloadOnlyFetch verifies the fix for a
  // play click landing while a silent, download-only fetch for the same
  // id is already in flight - a voice note's own prefetch, say, or
  // PhotoViewerController's download-only call: the click must not join
  // that fetch and settle for its playPath-less answer, falling back to
  // opening the file externally instead of playing it in place. It
  // covers both toggleVideo and the voice/audio path openMedia reaches
  // through _toggleVoice, since both ask downloadMedia for play the
  // same way.
  function checkPlayRequestNeverJoinsADownloadOnlyFetch(): bool {
    root.openCalls = [];
    service.fetchRequests = [];
    fakeVideoController.toggleCalls = [];
    fakeVoiceController.calls = [];
    controller.videoController = fakeVideoController;
    controller.voiceController = fakeVoiceController;

    controller.fetchMedia("v9");
    controller.toggleVideo("v9");
    if (service.fetchRequests.filter((id) => id === "v9").length !== 1)
      return Check.fail("toggleVideo sent its own media.fetch instead of joining the in-flight prefetch for v9: " + JSON.stringify(service.fetchRequests));

    // The prefetch's own answer: no playPath, since it never asked for
    // one. Must not be treated as toggleVideo's own answer.
    root.answerFetchSuccess("v9", "/tmp/v9.mp4", false);
    if (fakeVideoController.toggleCalls.includes("v9") || root.openCalls.includes("/tmp/v9.mp4"))
      return Check.fail("v9 was played or opened from the download-only prefetch's own answer, before its own play request had even been sent");
    if (service.fetchRequests.filter((id) => id === "v9").length !== 2)
      return Check.fail("toggleVideo's own play request never followed once the prefetch answered: " + JSON.stringify(service.fetchRequests));

    root.answerFetchSuccess("v9", "/tmp/v9.mp4", true);
    if (!fakeVideoController.toggleCalls.includes("v9"))
      return Check.fail("a video whose play click joined a download-only fetch opened externally instead of playing in-window");
    if (root.openCalls.includes("/tmp/v9.mp4"))
      return Check.fail("v9 also opened externally after playing in-window");

    // The same race through openMedia's voice/audio path.
    controller.fetchMedia("vn1");
    controller.openMedia("vn1");
    if (service.fetchRequests.filter((id) => id === "vn1").length !== 1)
      return Check.fail("opening vn1 sent its own media.fetch instead of joining the in-flight prefetch: " + JSON.stringify(service.fetchRequests));

    root.answerFetchSuccess("vn1", "/tmp/vn1.ogg", false);
    if (service.fetchRequests.filter((id) => id === "vn1").length !== 2)
      return Check.fail("the voice note's own play request never followed once the prefetch answered: " + JSON.stringify(service.fetchRequests));

    root.answerFetchSuccess("vn1", "/tmp/vn1.ogg", true);
    if (fakeVoiceController.calls.length !== 1 || fakeVoiceController.calls[0].id !== "vn1")
      return Check.fail("a voice note whose play click joined a download-only fetch opened externally instead of playing in-window: " + JSON.stringify(fakeVoiceController.calls));
    if (root.openCalls.includes("/tmp/vn1.ogg"))
      return Check.fail("vn1 also opened externally after playing in-window");

    controller.videoController = null;
    controller.voiceController = null;
    return true;
  }

  // checkFetchMediaAlwaysSendsAutoAndRetryMediaDoesNot verifies
  // fetchMedia's own silent prefetch - the fetch a row's own
  // visibility asks for, with no click from the user - always sends
  // media.fetch's auto flag, so the helper applies its own small,
  // automatic-fetch size cap (see docs/api.md) rather than the far
  // larger one a deliberate click is trusted with; retryMedia, the
  // tap-to-load action offered once that cap refuses something, sends
  // no auto flag at all, the same deliberate fetch a click already
  // gets.
  function checkFetchMediaAlwaysSendsAutoAndRetryMediaDoesNot(): bool {
    controller.fetchMedia("v5");
    controller.fetchMedia("f1");

    for (const id of ["v5", "f1"]) {
      const params = service.fetchParams[id];
      if (!params || params.auto !== true)
        return Check.fail("params = " + JSON.stringify(params) + ", want auto: true for id " + id);
    }

    root.answerFetchSuccess("v5", "/tmp/v5.mp4");
    root.answerFetchSuccess("f1", "/tmp/f1-notes.pdf");

    controller.retryMedia("v5");
    const retried = service.fetchParams["v5"];
    if (!retried || retried.auto)
      return Check.fail("retryMedia params = " + JSON.stringify(retried) + ", want no auto flag");
    root.answerFetchSuccess("v5", "/tmp/v5.mp4");

    return true;
  }

  // checkCopyMediaShowsAConfirmation verifies copying v2's already-
  // cached video asks the helper's media.copy exactly once and sets a
  // brief confirmation, so Copy is never silent about having done
  // anything.
  function checkCopyMediaShowsAConfirmation(): bool {
    service.copyRequests = [];
    controller.timeline.lastError = "";
    controller.timeline.notice = "";

    controller.copyMedia("v2");

    if (service.copyRequests.length !== 1 || service.copyRequests[0] !== "v2")
      return Check.fail("copyRequests = " + JSON.stringify(service.copyRequests) + ", want exactly one media.copy for v2");
    if (controller.timeline.notice !== "Copied to clipboard")
      return Check.fail("notice = " + controller.timeline.notice + ", want \"Copied to clipboard\"");
    return true;
  }

  // checkSaveMediaShowsWhereItWentWithHomeFolded verifies saving v2
  // sets a confirmation naming where it ended up. The fixture's
  // media.save answers with a path outside any real home directory, so
  // this only checks the path reaches the notice unchanged; folding a
  // path actually under $HOME to "~" is Format.savedLocationLabel's own
  // job, proven exhaustively in tests/unit/format.test.cjs.
  function checkSaveMediaShowsWhereItWentWithHomeFolded(): bool {
    controller.timeline.notice = "";

    controller.saveMedia("v2");

    if (controller.timeline.notice !== "Saved to /mnt/media-save-test/v2.mp4")
      return Check.fail("notice = " + controller.timeline.notice + ", want \"Saved to /mnt/media-save-test/v2.mp4\"");
    return true;
  }

  // checkOpenMediaPlaysAVideoInline verifies opening a video (Enter on
  // a highlighted one) with a video controller present plays or pauses
  // it in the chat, through the same toggle a click on it uses, rather
  // than opening the full-size viewer or another application. v2
  // already has a cached path from this file's own fixtures, so this
  // needs no new media.fetch.
  function checkOpenMediaPlaysAVideoInline(): bool {
    root.openCalls = [];
    fakeVideoController.toggleCalls = [];
    controller.videoController = fakeVideoController;
    controller.photoViewer = viewer;
    controller.timeline.setMediaPlayPath("v2", "/tmp/v2-play.mp4");

    controller.openMedia("v2");

    if (!fakeVideoController.toggleCalls.includes("v2")) return Check.fail("opening a video did not play it in the chat");
    if (viewer.viewerId === "v2") return Check.fail("opening a video showed it in the full-size viewer, want it played in the chat");
    if (root.openCalls.length !== 0) return Check.fail("opening a video also opened it externally: " + JSON.stringify(root.openCalls));
    fakeVideoController.playingId = "";

    viewer.close();
    controller.videoController = null;
    controller.photoViewer = null;
    return true;
  }

  // checkOpenMediaOpensVideoExternallyWithNoAvailablePlayer verifies a
  // video with a real playPath but a videoController reporting
  // QtMultimedia unavailable falls back to opening externally,
  // instead of being wrongly selected for in-window playback (which
  // would then show nothing, and never fall back either) - the same
  // availability check _selectOrOpenVoice already makes.
  function checkOpenMediaOpensVideoExternallyWithNoAvailablePlayer(): bool {
    root.openCalls = [];
    fakeVideoController.toggleCalls = [];
    fakeVideoController.available = false;
    controller.videoController = fakeVideoController;
    controller.timeline.setMediaPlayPath("v10", "/tmp/v10-play.mp4");

    controller.openMedia("v10");

    if (fakeVideoController.toggleCalls.includes("v10"))
      return Check.fail("a video was selected for in-window playback although the player reported itself unavailable");
    if (!root.openCalls.includes("/tmp/v10.mp4"))
      return Check.fail("a video with no available player did not fall back to opening externally: " + JSON.stringify(root.openCalls));

    fakeVideoController.available = true;
    controller.videoController = null;
    return true;
  }

  // checkTrulyGoneReasonNamesTheKind verifies opening a video that
  // fails with reason "not-found" reports the specific sentence naming
  // it as a video, not the helper's generic error text.
  function checkTrulyGoneReasonNamesTheKind(): bool {
    controller.openMedia("v1");
    root.answerFetch("v1", { code: -32603, message: "internal error", data: { reason: "not-found" } });

    if (controller.lastError !== "This video is no longer available.") {
      return Check.fail("lastError = " + controller.lastError + ", want the video-specific sentence");
    }
    return true;
  }

  // checkRetryableReasonKeepsTheGenericText verifies a reason worth
  // retrying (a timeout) still shows the helper's own generic sentence,
  // rather than claiming the file is gone for good.
  function checkRetryableReasonKeepsTheGenericText(): bool {
    controller.openMedia("f1");
    root.answerFetch("f1", { code: -32603, message: "internal error", data: { reason: "timeout" } });

    if (controller.lastError !== "Something went wrong in the helper. Try again.") {
      return Check.fail("lastError = " + controller.lastError + ", want the helper's generic sentence");
    }
    return true;
  }

  // checkRapidClicksFetchAndOpenOnce verifies opening an undownloaded
  // video twice before its media.fetch answers sends only one fetch
  // request and opens the result only once, and that clicking it again
  // right after that open is ignored too: this is the issue the
  // cooldown fixes - repeatedly clicking a video kept opening more
  // players once the download finished.
  function checkRapidClicksFetchAndOpenOnce(): bool {
    root.openCalls = [];
    service.fetchRequests = [];

    controller.openMedia("v1");
    controller.openMedia("v1");

    if (service.fetchRequests.length !== 1) {
      return Check.fail("fetchRequests = " + JSON.stringify(service.fetchRequests) + ", want exactly one");
    }

    root.answerFetchSuccess("v1", "/tmp/v1.mp4");

    if (root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/v1.mp4") {
      return Check.fail("openCalls = " + JSON.stringify(root.openCalls) + ", want exactly one open of /tmp/v1.mp4");
    }

    // A click right after the one that just opened it is still within
    // the cooldown, so it is ignored rather than opening a second player.
    controller.openMedia("v1");
    if (root.openCalls.length !== 1) {
      return Check.fail("a click within the cooldown opened the video again");
    }
    return true;
  }

  // checkCachedMediaOpensOnceForBackToBackClicks verifies opening an
  // already-downloaded video twice with nothing in between (the same
  // way two clicks with no gap would reach this controller) opens it
  // only once: before this fix, the already-cached path had no guard
  // at all, so every click opened a fresh player.
  function checkCachedMediaOpensOnceForBackToBackClicks(): bool {
    root.openCalls = [];

    controller.openMedia("v2");
    controller.openMedia("v2");

    if (root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/v2.mp4") {
      return Check.fail("openCalls = " + JSON.stringify(root.openCalls) + ", want exactly one open of /tmp/v2.mp4");
    }
    return true;
  }

  // checkDifferentMessageStillOpensDuringAnothersCooldown verifies v2's
  // own cooldown (just started above) never blocks v3, a different,
  // never-clicked message: the cooldown is keyed by message id, not a
  // single global lock on "a media open just happened".
  function checkDifferentMessageStillOpensDuringAnothersCooldown(): bool {
    root.openCalls = [];

    controller.openMedia("v3");

    if (root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/v3.mp4") {
      return Check.fail("openCalls = " + JSON.stringify(root.openCalls) + ", want v3 to open while v2 is on cooldown");
    }
    return true;
  }

  // checkCooldownClearsAfterItPasses verifies that once
  // mediaOpenCooldownMs has actually passed, opening the same message
  // again opens it: the cooldown ignores a repeat click, it does not
  // lock the message out forever.
  function checkCooldownClearsAfterItPasses(): bool {
    root.openCalls = [];

    controller.openMedia("v2");

    if (root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/v2.mp4") {
      return Check.fail("openCalls = " + JSON.stringify(root.openCalls) + ", want v2 to open again once its cooldown passed");
    }
    return true;
  }

  // checkOpenDuringAnInFlightPrefetchStillOpensOnceAnswered verifies
  // that opening v4 while its own silent prefetch (controller.fetchMedia,
  // called the moment its row becomes visible) is still waiting on
  // media.fetch still opens the file once that one shared fetch answers,
  // rather than being dropped because downloadMedia saw a fetch for v4
  // already in flight and returned without ever queuing this open's own
  // callback.
  function checkOpenDuringAnInFlightPrefetchStillOpensOnceAnswered(): bool {
    root.openCalls = [];
    service.fetchRequests = [];

    controller.fetchMedia("v4");
    controller.openMedia("v4");

    if (service.fetchRequests.length !== 1) {
      return Check.fail("fetchRequests = " + JSON.stringify(service.fetchRequests) + ", want exactly one, not a second fetch while one is already in flight");
    }

    root.answerFetchSuccess("v4", "/tmp/v4.mp4");

    if (root.openCalls.length !== 1 || root.openCalls[0] !== "/tmp/v4.mp4") {
      return Check.fail("openCalls = " + JSON.stringify(root.openCalls) + ", want the open that arrived while the prefetch was in flight to open the file once answered");
    }
    return true;
  }

  // checkStaleMediaFetchNeverWritesBackAfterAnEditChangesKind
  // reproduces the security review's own scenario: stale1 starts as an
  // undownloaded voice note, its media.fetch still in flight when an
  // edit swaps its media for a photo entirely - the same way a
  // service's end-to-end encrypted edit can. The stale answer, scripted
  // here to come back as if it had validated the old voice bytes, must
  // never land on the now-photo row; a fresh fetch for the row's
  // current media must follow instead, and only its own answer may
  // ever reach the row.
  function checkStaleMediaFetchNeverWritesBackAfterAnEditChangesKind(): bool {
    service.fetchRequests = [];
    controller.downloadMedia("stale1", false, true, () => {});
    if (service.fetchRequests.filter((id) => id === "stale1").length !== 1) {
      return Check.fail("downloadMedia did not send exactly one media.fetch for stale1: " + JSON.stringify(service.fetchRequests));
    }

    controller.timeline.upsert({
      id: "stale1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Photo]",
      outgoing: false, status: "received", created: -7, edited: true,
      media: { kind: "photo", width: 400, height: 300 }
    }, false, "");
    if (controller.timeline.media("stale1").kind !== "photo") {
      return Check.fail("the edit did not land before the stale fetch answered");
    }

    root.answerFetchSuccess("stale1", "/tmp/stale1-voice.jpg", true);
    if (controller.timeline.mediaPath("stale1") !== "") {
      return Check.fail("a media.fetch answer for the message's old voice kind still set a path on the now-photo row: " + controller.timeline.mediaPath("stale1"));
    }
    if (controller.timeline.mediaPlayPath("stale1") !== "" || controller.timeline.mediaPlayKnown("stale1")) {
      return Check.fail("a stale media.fetch answer still wrote verdicts for the message's no-longer-current kind");
    }
    if (service.fetchRequests.filter((id) => id === "stale1").length !== 2) {
      return Check.fail("the stale answer did not trigger a fresh fetch for the row's current media: " + JSON.stringify(service.fetchRequests));
    }
    // auto is only ever set for the no-click thumbnail fetch, never
    // combined with a deliberate play request; the stale refetch must
    // keep the original request's own auto (false here), not force it
    // true and apply the smaller automatic size cap to this play.
    if (service.fetchParams["stale1"].auto === true) {
      return Check.fail("the stale refetch forced auto:true onto a deliberate play request: " + JSON.stringify(service.fetchParams["stale1"]));
    }
    if (service.fetchParams["stale1"].play !== true) {
      return Check.fail("the stale refetch dropped the original play request: " + JSON.stringify(service.fetchParams["stale1"]));
    }

    root.answerFetchSuccess("stale1", "/tmp/stale1-photo.jpg", true);
    if (controller.timeline.mediaPath("stale1") !== "/tmp/stale1-photo.jpg") {
      return Check.fail("the fresh fetch for the photo kind never landed once it answered: " + controller.timeline.mediaPath("stale1"));
    }
    return true;
  }

  // checkStaleMediaFetchNeverWritesBackAfterARoundTripEditRestoresTheSameSignature
  // reproduces the second security review scenario, which the plain
  // before-and-after signature check above does not catch on its own:
  // rt1's media.fetch is still in flight when an edit swaps it from
  // photo to document, then a second edit swaps it straight back to
  // this exact same photo - so by the time the in-flight answer
  // arrives, the row's own signature matches what downloadMedia
  // recorded before it ever asked, even though the bytes actually
  // downloaded in between were the document's, never the photo's.
  // media.fetch's own kind and mediaSize fields (see docs/api.md) are
  // what this fix checks instead: the answer reports it served the
  // document, which does not match the row's current photo, so it
  // must still be dropped and a fresh fetch started for the photo
  // actually showing now.
  function checkStaleMediaFetchNeverWritesBackAfterARoundTripEditRestoresTheSameSignature(): bool {
    service.fetchRequests = [];
    const originalPhoto = { kind: "photo", width: 400, height: 300, size: 1000 };

    controller.downloadMedia("rt1", false, true, () => {});
    if (service.fetchRequests.filter((id) => id === "rt1").length !== 1) {
      return Check.fail("downloadMedia did not send exactly one media.fetch for rt1: " + JSON.stringify(service.fetchRequests));
    }

    controller.timeline.upsert({
      id: "rt1", conversationId: "c1", senderId: "s", senderName: "S", text: "[File]",
      outgoing: false, status: "received", created: -7.5, edited: true,
      media: { kind: "document", fileName: "invoice.pdf", size: 50000 }
    }, false, "");

    controller.timeline.upsert({
      id: "rt1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Photo]",
      outgoing: false, status: "received", created: -7.5, edited: true,
      media: originalPhoto
    }, false, "");
    if (controller.timeline.media("rt1").kind !== "photo") {
      return Check.fail("the round-trip edit did not land before the stale fetch answered");
    }

    root.answerFetchSuccessServedAs("rt1", "/tmp/rt1-document.bin", "document", 50000);
    if (controller.timeline.mediaPath("rt1") !== "") {
      return Check.fail("a media.fetch answer served for the document kind still landed once the row read as a photo again: " + controller.timeline.mediaPath("rt1"));
    }
    if (service.fetchRequests.filter((id) => id === "rt1").length !== 2) {
      return Check.fail("the mismatched-kind answer did not trigger a fresh fetch for the row's current photo: " + JSON.stringify(service.fetchRequests));
    }

    root.answerFetchSuccessServedAs("rt1", "/tmp/rt1-photo.jpg", "photo", 1000);
    if (controller.timeline.mediaPath("rt1") !== "/tmp/rt1-photo.jpg") {
      return Check.fail("the fresh fetch for the photo kind never landed once it answered: " + controller.timeline.mediaPath("rt1"));
    }
    return true;
  }

  // checkStaleAnswersStopAfterABoundedNumberOfRefetchesAndAnUpdateReEnablesFetching
  // reproduces a security review's ping-pong scenario: bound1's own
  // media.fetch answer keeps disagreeing with the row - served as a
  // different kind every time - while the row's own media never
  // changes, the shape a sender's edit the helper has not yet reported
  // through message.updated produces. This must stop refetching after
  // MediaRefetch's own bound rather than sending media.fetch forever;
  // once the row's media actually changes (its own update, arriving
  // late), a fresh stale answer is allowed to refetch again.
  function checkStaleAnswersStopAfterABoundedNumberOfRefetchesAndAnUpdateReEnablesFetching(): bool {
    service.fetchRequests = [];

    controller.downloadMedia("bound1", false, true, () => {});
    if (service.fetchRequests.filter((id) => id === "bound1").length !== 1) {
      return Check.fail("downloadMedia did not send exactly one media.fetch for bound1: " + JSON.stringify(service.fetchRequests));
    }

    root.answerFetchSuccessServedAs("bound1", "/tmp/bound1-a.bin", "document", 2000);
    if (service.fetchRequests.filter((id) => id === "bound1").length !== 2) {
      return Check.fail("the first stale answer did not trigger one bounded refetch: " + JSON.stringify(service.fetchRequests));
    }

    root.answerFetchSuccessServedAs("bound1", "/tmp/bound1-b.bin", "document", 2000);
    if (service.fetchRequests.filter((id) => id === "bound1").length !== 2) {
      return Check.fail("a second stale answer for the same unchanged row sent another media.fetch past the bound: " + JSON.stringify(service.fetchRequests));
    }
    if (controller.timeline.mediaPath("bound1") !== "") {
      return Check.fail("a stale answer wrote a path onto the row even though it was never accepted: " + controller.timeline.mediaPath("bound1"));
    }

    // The row's own update finally arrives, swapping its media kind -
    // this must clear the bound rather than leave bound1 stuck
    // refusing every fetch from here on.
    controller.timeline.upsert({
      id: "bound1", conversationId: "c1", senderId: "s", senderName: "S", text: "[Document]",
      outgoing: false, status: "received", created: -11, edited: true,
      media: { kind: "document", fileName: "bound1.bin", size: 3000 }
    }, false, "");

    controller.downloadMedia("bound1", false, true, () => {});
    if (service.fetchRequests.filter((id) => id === "bound1").length !== 3) {
      return Check.fail("downloadMedia did not send a fresh media.fetch after the row's own update: " + JSON.stringify(service.fetchRequests));
    }

    root.answerFetchSuccessServedAs("bound1", "/tmp/bound1-c.bin", "photo", 3000);
    if (service.fetchRequests.filter((id) => id === "bound1").length !== 4) {
      return Check.fail("the update did not re-enable one more bounded refetch for a fresh stale answer: " + JSON.stringify(service.fetchRequests));
    }

    root.answerFetchSuccessServedAs("bound1", "/tmp/bound1-d.bin", "document", 3000);
    if (controller.timeline.mediaPath("bound1") !== "/tmp/bound1-d.bin") {
      return Check.fail("the matching answer after the bounded retries never landed on the row: " + controller.timeline.mediaPath("bound1"));
    }

    return true;
  }
}
