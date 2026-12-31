// Checks MessageTimeline against a scripted service: a message that
// arrives as an event takes its place by time, older history at the bottom
// and new messages at the top; a page that arrives after older history
// already came in as events still puts its newer messages at the top; a
// page that repeats a message already shown does not show it twice; media()
// reads a loaded message's photo or video back; photoNeighbor() steps
// between the photos in the loaded history, skipping messages without one;
// ids() lists the loaded messages for moving a highlight; initialLoaded()
// fires once loadInitial's page has landed; loadOlder()'s reply is
// dropped, not applied, once its guard says the conversation it was for
// is no longer the one open; a flood of live messages past
// Timeline.MAX_LOADED_ROWS windows out the oldest loaded rows rather than
// growing without bound, even while every one of them names the same
// highlighted message as protectId - the cap is absolute, so that row
// falls out too, once the flood ages it past the cap, and upsert's
// return value says so - the wiring this test checks, not windowNewest's
// own decision, already proven in tests/unit/timeline.test.cjs; and that
// annotations stays aligned with the loaded rows by position through a
// live insert and remove landing around already-loaded rows, not only
// at either end - a security review found upsert and remove each only
// rewrote the one or two positions their own touched list named,
// without ever shifting every other row's own entry to match the rows
// actually moving around them in messagesModel; and that an edit or a
// reaction growing an already-loaded row's own size re-windows past
// Timeline.MAX_LOADED_BYTES the same way a new message arriving does,
// never evicting the row that just grew while it is still the newest
// loaded, but evicting it like any other once it is not - and that
// growing the oldest loaded row past budget, then inserting an even
// older message and loading an older page on top, never leaves
// messagesModel and _order out of step with each other; and that a
// window pinned at its row cap never lets a burst of live messages
// call messages.list through loadOlder, while a chat under the cap
// still pages back normally; and that the stop is sticky - once a
// byte-cap eviction has happened, a later eviction that leaves the
// loaded total well under the byte budget must not look like room
// has freed up and let loadOlder fetch again, until the conversation
// is reset.
import QtQuick
import Quickshell
import "ui/controllers"
import "ui/lib/Timeline.js" as Timeline
import "Check.js" as Check

ShellRoot {
  id: root

  QtObject {
    id: service

    property var firstPage: null

    // request holds the first page until the test answers it, and answers
    // the older page at once.
    function request(method: string, params: var, callback: var): void {
      if (!params.before) {
        service.firstPage = callback;
        return;
      }
      callback(null, { hasMore: false, messages: [root.message("m10", 10), root.message("m20", 20)] });
    }
  }

  property int initialLoadedCount: 0

  MessageTimeline {
    id: timeline
    onInitialLoaded: root.initialLoadedCount++
  }

  // staleService defers every request until the test fires it by hand,
  // to reproduce a loadOlder reply arriving after its conversation is no
  // longer the one open: scrolling up in one conversation, then switching
  // to another before the older page answers.
  QtObject {
    id: staleService

    property var pending: []

    function request(method: string, params: var, callback: var): void {
      staleService.pending.push(callback);
    }
  }

  // staleActiveId is whichever conversation is "open" for staleTimeline's
  // guards to check against, moved by hand to simulate switching.
  property string staleActiveId: "a"

  // windowTimeline is its own, empty MessageTimeline for the windowing
  // and id-stability checks below, so flooding it with thousands of
  // messages never disturbs timeline's own, already-asserted state.
  MessageTimeline {
    id: windowTimeline
  }

  // byteTimeline is its own, empty MessageTimeline for the byte-budget
  // eviction checks below (an edit, a reaction, a mediaPath update),
  // isolated from windowTimeline's own row-cap flood.
  MessageTimeline {
    id: byteTimeline
  }

  MessageTimeline {
    id: staleTimeline
  }

  // annotationService answers loadInitial the same way service does
  // above, held until the test answers it, for annotationTimeline's
  // own isolated alignment check below.
  QtObject {
    id: annotationService

    property var firstPage: null

    function request(method: string, params: var, callback: var): void {
      annotationService.firstPage = callback;
    }
  }

  // annotationTimeline is its own, empty MessageTimeline for the
  // annotation-alignment check below, so disturbing it with an insert
  // and a remove around already-loaded rows never touches timeline's
  // own, already-asserted state.
  MessageTimeline {
    id: annotationTimeline
  }

  // attackService answers attackTimeline's one loadOlder call with a
  // small older page, for checkGrowOldestThenInsertOlderKeepsRowsInStep.
  QtObject {
    id: attackService

    function request(method: string, params: var, callback: var): void {
      callback(null, { hasMore: false, messages: [root.photoMessage("atk-page1", 0), root.photoMessage("atk-page2", -1)] });
    }
  }

  // attackTimeline is its own, empty MessageTimeline for the attack
  // sequence below, isolated from every other check's own state.
  MessageTimeline {
    id: attackTimeline
  }

  // countingService counts every messages.list request it receives,
  // for checkFullWindowFloodNeverCallsLoadOlder below: fetching an
  // older page a full window can only discard is wasted work a
  // live-message flood must never be able to trigger (a security
  // finding - see docs/decisions.md).
  QtObject {
    id: countingService

    property int calls: 0

    function request(method: string, params: var, callback: var): void {
      countingService.calls++;
      callback(null, { hasMore: false, messages: [] });
    }
  }

  // fullTimeline and smallTimeline are their own, empty MessageTimelines
  // for checkFullWindowFloodNeverCallsLoadOlder, isolated from every
  // other check's own state.
  MessageTimeline {
    id: fullTimeline
  }

  MessageTimeline {
    id: smallTimeline
  }

  // stickyTimeline is its own, empty MessageTimeline for
  // checkByteCapEvictionStaysStickyEvenWhenTotalDropsUnderBudget,
  // isolated from every other check's own state.
  MessageTimeline {
    id: stickyTimeline
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.run()
  }

  // message is a minimal message with id and created time.
  function message(id: string, created: int): var {
    return { id: id, conversationId: "chat", senderId: "s", senderName: "S", text: id, outgoing: false, status: "received", created: created };
  }

  // photoMessage is a minimal message carrying a photo.
  function photoMessage(id: string, created: int): var {
    return Object.assign(root.message(id, created), { media: { kind: "photo", width: 400, height: 300, thumb: "" } });
  }

  // ids lists the timeline's message ids, newest first.
  function ids(): string {
    return root.idsOf(timeline);
  }

  // idsOf lists tl's message ids, newest first, for a test that needs a
  // second MessageTimeline of its own.
  function idsOf(tl: var): string {
    const out = [];
    for (let i = 0; i < tl.model.count; i++) out.push(tl.model.get(i).id);
    return out.join(",");
  }

  // run loads a page, receives an old and a new message, then the older page.
  function run(): void {
    timeline.loadInitial(service, "chat", () => true, false);
    timeline.upsert(root.message("m20", 20), false);
    service.firstPage(null, { hasMore: true, messages: [root.message("m50", 50), root.message("m60", 60)] });
    if (root.initialLoadedCount !== 1) {
      Check.fail("initialLoaded fired " + root.initialLoadedCount + " times, want 1");
      return;
    }
    timeline.upsert(root.message("m70", 70), false);
    if (root.ids() !== "m70,m60,m50,m20") {
      Check.fail("messages not placed by time: " + root.ids());
      return;
    }
    if (timeline.ids().join(",") !== "m70,m60,m50,m20") {
      Check.fail("ids() did not match the loaded messages: " + timeline.ids().join(","));
      return;
    }

    timeline.loadOlder(service, "chat", () => true, false);
    if (root.ids() !== "m70,m60,m50,m20,m10") {
      Check.fail("older page duplicated or misplaced a message: " + root.ids());
      return;
    }
    if (root.initialLoadedCount !== 1) {
      Check.fail("loadOlder fired initialLoaded, want only loadInitial to");
      return;
    }

    timeline.remove("m50", false);
    if (root.ids() !== "m70,m60,m20,m10") {
      Check.fail("remove did not drop the message: " + root.ids());
      return;
    }

    timeline.remove("m50", false);
    if (root.ids() !== "m70,m60,m20,m10") {
      Check.fail("removing an id twice changed the model: " + root.ids());
      return;
    }

    if (timeline.newestId() !== "m70") {
      Check.fail("newestId = " + timeline.newestId() + ", want m70");
      return;
    }

    const got = timeline.messageById("m60");
    if (!got || got.text !== "m60") {
      Check.fail("messageById did not return the loaded message");
      return;
    }
    if (timeline.messageById("missing") !== null) {
      Check.fail("messageById did not return null for an unloaded id");
      return;
    }

    timeline.upsert(Object.assign(root.message("m80", 80), { remoteId: "r80" }), false);
    if (timeline.localIdForQuote({ remoteId: "r80", senderId: "s" }) !== "m80") {
      Check.fail("localIdForQuote did not find the message by its remote id and author");
      return;
    }
    if (timeline.localIdForQuote({ remoteId: "missing", senderId: "s" }) !== "") {
      Check.fail("localIdForQuote did not return \"\" for an unknown remote id");
      return;
    }

    timeline.upsert(root.photoMessage("m65", 65), false);
    timeline.upsert(root.photoMessage("m15", 15), false);
    if (root.ids() !== "m80,m70,m65,m60,m20,m15,m10") {
      Check.fail("photo messages were not placed by time: " + root.ids());
      return;
    }

    if (timeline.media("m70") !== null) {
      Check.fail("media() returned a photo for a message that has none");
      return;
    }
    if (!timeline.media("m65") || timeline.media("m65").kind !== "photo") {
      Check.fail("media() did not read back m65's photo");
      return;
    }

    if (timeline.photoNeighbor("m65", 1) !== "") {
      Check.fail("photoNeighbor found a newer photo that does not exist: " + timeline.photoNeighbor("m65", 1));
      return;
    }
    if (timeline.photoNeighbor("m65", -1) !== "m15") {
      Check.fail("photoNeighbor(-1) from m65 gave " + timeline.photoNeighbor("m65", -1) + ", want m15");
      return;
    }
    if (timeline.photoNeighbor("m15", 1) !== "m65") {
      Check.fail("photoNeighbor(1) from m15 gave " + timeline.photoNeighbor("m15", 1) + ", want m65");
      return;
    }
    if (timeline.photoNeighbor("unknown", 1) !== "") {
      Check.fail("photoNeighbor for an id that is not loaded should be \"\"");
      return;
    }

    // setReactions updates an existing row, not a freshly inserted one,
    // which is exactly the case a QML ListModel role holding an array of
    // objects loses silently; row() and reactions() keep it as JSON to
    // avoid that.
    timeline.setReactions("m60", [{ emoji: "👍", count: 1, mine: true }]);
    const reactions = Timeline.reactions(timeline.find("m60"));
    if (reactions.length !== 1 || reactions[0].emoji !== "👍") {
      Check.fail("setReactions did not stick: " + JSON.stringify(reactions));
      return;
    }

    if (!root.checkUpsertDropsStaleMediaPathOnRetire()) return;
    if (!root.checkUpsertDropsMediaOnIdentityChange()) return;
    if (!root.checkUpsertKeepsVerifiedDimensionsAcrossUnrelatedUpdate()) return;
    if (!root.checkWindowingCapsLoadedRows()) return;
    if (!root.checkWindowingCapIsAbsoluteEvenWithHighlightedId()) return;
    if (!root.checkEditGrowthEvictsOldestRowsPastByteBudget()) return;
    if (!root.checkSetReactionsEvictsOldestRowsPastByteBudget()) return;
    if (!root.checkAnnotationsStayAlignedThroughInsertAndRemove()) return;
    if (!root.checkGrowOldestThenInsertOlderKeepsRowsInStep()) return;
    if (!root.checkFullWindowFloodNeverCallsLoadOlder()) return;
    if (!root.checkByteCapEvictionStaysStickyEvenWhenTotalDropsUnderBudget()) return;
    root.checkLoadOlderDropsStaleReply();
  }

  // checkByteCapEvictionStaysStickyEvenWhenTotalDropsUnderBudget
  // reproduces the review's own attack shape: a few large rows fill
  // Timeline.MAX_LOADED_BYTES, then a live message evicts the lot,
  // leaving the loaded total far under the budget again rather than
  // pinned right at it. An eviction check that only asked "is the
  // window full right now" would see room and let hasMore (and so
  // loadOlder) reopen, giving an attacker who keeps the total
  // oscillating under the cap the same repeated-fetch cost the row
  // cap fix closed. The stop must be sticky instead: once any
  // eviction has happened, hasMore stays false and loadOlder a
  // no-op, however the byte total moves afterwards, until reset()
  // clears it. Returns false, having already called Check.fail, on
  // the first thing that does not hold.
  function checkByteCapEvictionStaysStickyEvenWhenTotalDropsUnderBudget(): bool {
    const nearCapText = "x".repeat(Timeline.MAX_LOADED_BYTES - 5000);
    stickyTimeline.upsert(Object.assign(root.message("big0", 0), { text: nearCapText }), false, "");

    if (stickyTimeline._evictedPastCap) {
      return Check.fail("a single row under the byte budget must not mark the window as having evicted past its cap");
    }

    // A second, much smaller message tips the cumulative total over
    // the budget, evicting big0 entirely and leaving only this small
    // row loaded - the loaded total afterwards is nowhere near the
    // cap, exactly the state a moment-by-moment capacity check would
    // mistake for "room again".
    stickyTimeline.upsert(Object.assign(root.message("small0", 1), { text: "x".repeat(50000) }), false, "");

    if (!stickyTimeline._evictedPastCap) {
      return Check.fail("tipping over the byte budget must mark the window as having evicted past its cap");
    }
    if (stickyTimeline.hasMore) {
      return Check.fail("a byte-cap eviction must leave hasMore false even though the loaded total afterwards is far under the budget");
    }

    countingService.calls = 0;
    for (let i = 0; i < 20; i++) {
      stickyTimeline.upsert(Object.assign(root.message("small" + (i + 1), i + 2), { text: "x".repeat(100) }), false, "");
      stickyTimeline.loadOlder(countingService, "sticky-chat", () => true, false);
    }

    if (countingService.calls !== 0) {
      return Check.fail("a burst of small messages after a byte-cap eviction called messages.list " + countingService.calls + " times, want 0 - the stop must stay sticky, not re-check capacity each time");
    }
    if (stickyTimeline.hasMore) {
      return Check.fail("hasMore must still be false after the burst: a byte-cap eviction's stop never lifts on its own");
    }

    stickyTimeline.reset();
    if (stickyTimeline._evictedPastCap) {
      return Check.fail("reset() must clear the sticky eviction flag, so a freshly opened conversation can page back again");
    }
    if (!stickyTimeline.hasMore) {
      return Check.fail("reset() must leave hasMore true, so a freshly opened conversation can page back again");
    }

    return true;
  }

  // checkFullWindowFloodNeverCallsLoadOlder reproduces the security
  // finding end to end: once the loaded window is pinned at its row
  // cap, a burst of live messages - each evicting the oldest row the
  // same way message.added would - followed by the same loadOlder
  // call ConversationView's own _checkLoadOlder makes once
  // contentHeight shifts, must never reach messages.list: the window
  // has no room to keep an older page, so fetching one would only be
  // discarded right back out. A chat smaller than the cap must still
  // be able to page back through a real fetch, so the fix does not
  // regress ordinary paging. Returns false, having already called
  // Check.fail, on the first thing that does not hold.
  function checkFullWindowFloodNeverCallsLoadOlder(): bool {
    const cap = Timeline.MAX_LOADED_ROWS;
    for (let i = 0; i < cap; i++) fullTimeline.upsert(root.message("f" + i, i), false, "");

    countingService.calls = 0;
    for (let i = 0; i < 20; i++) {
      fullTimeline.upsert(root.message("f" + (cap + i), cap + i), false, "");
      fullTimeline.loadOlder(countingService, "full-chat", () => true, false);
    }

    if (countingService.calls !== 0) {
      return Check.fail("a burst of live messages against a full window called messages.list " + countingService.calls + " times, want 0");
    }

    for (let i = 0; i < 5; i++) smallTimeline.upsert(root.message("s" + i, 100 + i), false, "");
    smallTimeline.hasMore = true; // as the server's own initial page would report
    smallTimeline.loadOlder(countingService, "small-chat", () => true, false);

    if (countingService.calls !== 1) {
      return Check.fail("a chat under the cap must still be able to page back: messages.list was called " + countingService.calls + " times, want 1");
    }

    return true;
  }

  // checkGrowOldestThenInsertOlderKeepsRowsInStep reproduces the
  // security finding end to end, through the real controller: fill a
  // small window with photo messages, grow the oldest loaded row's
  // text past Timeline.MAX_LOADED_BYTES (an edit landing through
  // message.updated, resizeLoaded's own re-window), insert a message
  // older than everything still loaded (a live message arriving out
  // of order), then load an older page on top (_appendOlder). An
  // earlier version left the grown row stuck in messagesModel with no
  // entry in _order, so messagesModel.count and _order.length must
  // come out equal here, and media(id) for every row still loaded
  // must read back its own photo, never a neighbour's - the exact
  // corruption an off-by-one _index would cause. Returns false, having
  // already called Check.fail, on the first thing that does not hold.
  function checkGrowOldestThenInsertOlderKeepsRowsInStep(): bool {
    for (let i = 0; i < 5; i++) attackTimeline.upsert(root.photoMessage("atk" + i, 10 + i), false, "");

    // atk0 (created 10) is the oldest loaded row.
    const grown = Object.assign(root.photoMessage("atk0", 10), { text: "x".repeat(Timeline.MAX_LOADED_BYTES) });
    attackTimeline.upsert(grown, false, "");

    attackTimeline.upsert(root.photoMessage("atkOld", 1), false, "");
    attackTimeline.loadOlder(attackService, "attack-chat", () => true, false);

    if (attackTimeline.model.count !== attackTimeline._order.length) {
      return Check.fail("messagesModel has " + attackTimeline.model.count + " rows but _order has " + attackTimeline._order.length + " entries after the attack sequence");
    }

    const ids = attackTimeline.ids();
    for (const id of ids) {
      const row = attackTimeline.find(id);
      if (!row || row.id !== id) {
        return Check.fail("find(" + id + ") returned a different row's own data: " + JSON.stringify(row));
      }
      const media = attackTimeline.media(id);
      if (!media || media.kind !== "photo") {
        return Check.fail("media(" + id + ") did not return its own photo: " + JSON.stringify(media));
      }
    }

    return true;
  }

  // checkWindowingCapsLoadedRows floods windowTimeline with more live
  // messages than Timeline.MAX_LOADED_ROWS, one at a time through
  // upsert() exactly as a real message.added event would, and confirms
  // the model never grows past the cap and keeps the newest message on
  // top. hasMore must end up false: the window is pinned at the cap, so
  // any older page loadOlder fetched would only be discarded right back
  // out, and re-opening hasMore here is exactly the security finding
  // that let a live-message flood make every message cost a wasted
  // fetch (see docs/decisions.md). Returns false, having already called
  // Check.fail, on the first thing that does not hold.
  function checkWindowingCapsLoadedRows(): bool {
    const cap = Timeline.MAX_LOADED_ROWS;
    for (let i = 0; i < cap + 50; i++) {
      windowTimeline.upsert(root.message("w" + i, i), false, "");
    }

    if (windowTimeline.model.count !== cap) {
      return Check.fail("flooding past the cap left " + windowTimeline.model.count + " rows loaded, want " + cap);
    }
    if (windowTimeline.newestId() !== "w" + (cap + 49)) {
      return Check.fail("windowing lost the newest message: newestId() = " + windowTimeline.newestId());
    }
    if (windowTimeline.hasMore) {
      return Check.fail("the window is pinned at the cap - hasMore must stay false, or loadOlder would only fetch a page the window has no room to keep");
    }
    if (windowTimeline.find("w0") !== null) {
      return Check.fail("the oldest message should have been windowed out of the model");
    }

    return true;
  }

  // checkWindowingCapIsAbsoluteEvenWithHighlightedId reproduces a
  // user's highlight sitting on an old message while the chat keeps
  // receiving live messages in the background: an earlier version let
  // the protected id grow the window past the cap without bound, which
  // a flood could ride forever since the highlight never moves on its
  // own. The cap must hold regardless - the model must never grow past
  // it, however many live messages in a row name the same protectId -
  // and upsert must report back the one time it is forced to drop the
  // highlighted row itself, so the caller can move the highlight
  // somewhere still loaded instead of leaving it pointing at nothing
  // (qml.md: rows identified by id, never an index). Returns false,
  // having already called Check.fail, on the first thing that does not
  // hold.
  function checkWindowingCapIsAbsoluteEvenWithHighlightedId(): bool {
    const loadedIds = windowTimeline.ids();
    const protect = loadedIds[loadedIds.length - 1]; // the oldest row still loaded, and so the first windowing would otherwise drop
    const cap = Timeline.MAX_LOADED_ROWS;
    let evictedSignalled = 0;

    for (let i = 0; i < 50; i++) {
      if (windowTimeline.upsert(root.message("p" + i, cap + 1000 + i), false, protect)) evictedSignalled++;
      if (windowTimeline.model.count !== cap) {
        return Check.fail("the cap must hold even while a highlighted row keeps ageing past it: count = " + windowTimeline.model.count + " at i=" + i + ", want " + cap);
      }
    }

    if (windowTimeline.find(protect) !== null) {
      return Check.fail("the highlighted row should have fallen out of the capped window like any other once the flood aged it past the cap");
    }
    if (evictedSignalled !== 1) {
      return Check.fail("upsert should report the highlighted row's own eviction exactly once, got " + evictedSignalled);
    }

    return true;
  }

  // checkEditGrowthEvictsOldestRowsPastByteBudget reproduces the
  // security finding directly: upsert's own update branch (an edit
  // landing through message.updated) used to never re-window at all,
  // so growing an already-loaded message's text could push the window
  // past Timeline.MAX_LOADED_BYTES with nothing ever evicted to bring
  // it back under. Editing the newest message in a small, byte-capped
  // timeline to carry text the size of the whole budget must evict the
  // other, oldest rows - never the row just edited - and report the
  // highlighted row's own eviction when that is what the edit pushed
  // out. hasMore must end up false: the grown row alone already fills
  // the byte budget, so the window is pinned at its cap the same way a
  // row-capped one is, and loadOlder fetching another page there would
  // only be discarded (a security finding - see docs/decisions.md).
  // Returns false, having already called Check.fail, on the first
  // thing that does not hold.
  function checkEditGrowthEvictsOldestRowsPastByteBudget(): bool {
    for (let i = 0; i < 5; i++) byteTimeline.upsert(root.message("e" + i, i), false, "");

    const grown = Object.assign(root.message("e4", 4), { text: "x".repeat(Timeline.MAX_LOADED_BYTES) });
    const evictedHighlight = byteTimeline.upsert(grown, false, "e0");

    if (byteTimeline.find("e4") === null) {
      return Check.fail("the edited row itself must never be the one evicted by its own growth");
    }
    if (byteTimeline.find("e0") !== null) {
      return Check.fail("an edit that busts the byte budget must evict the oldest rows, not leave them all loaded");
    }
    if (byteTimeline.hasMore) {
      return Check.fail("the window is pinned at the byte cap - hasMore must stay false, or loadOlder would only fetch a page the window has no room to keep");
    }
    if (!evictedHighlight) {
      return Check.fail("upsert should report the highlighted row's own eviction when an edit elsewhere pushes it out");
    }

    return true;
  }

  // checkSetReactionsEvictsOldestRowsPastByteBudget reproduces the
  // same finding for setReactions, which changes a loaded row's own
  // size outside a full message upsert and used to never re-window
  // either. Returns false, having already called Check.fail, on the
  // first thing that does not hold.
  function checkSetReactionsEvictsOldestRowsPastByteBudget(): bool {
    byteTimeline.reset();
    for (let i = 0; i < 5; i++) byteTimeline.upsert(root.message("r" + i, i), false, "");

    const flood = [];
    for (let i = 0; i < Timeline.MAX_LOADED_BYTES / 20; i++) flood.push({ emoji: "👍", senderId: "s" + i });
    byteTimeline.setReactions("r4", flood);

    if (byteTimeline.find("r4") === null) {
      return Check.fail("the row whose own reactions just grew must never be the one evicted");
    }
    if (byteTimeline.find("r0") !== null) {
      return Check.fail("setReactions busting the byte budget must evict the oldest rows: r0 is still loaded");
    }

    return true;
  }

  // checkUpsertDropsStaleMediaPathOnRetire reproduces the helper
  // retiring a sent photo's attachment: upsert must drop the cached
  // mediaPath (resolved while the message was still pending, to its
  // now-removed outgoing copy) the moment the message's own update
  // first confirms delivery, so the bubble resolves it again instead of
  // pointing at a file that is gone forever. A later update once
  // already confirmed, or one for a message without media, must leave
  // whatever mediaPath is already there alone. Returns false, having
  // already called Check.fail, on the first thing that does not hold.
  function checkUpsertDropsStaleMediaPathOnRetire(): bool {
    timeline.upsert(Object.assign(root.photoMessage("mp1", 90), { outgoing: true, status: "pending" }), false);
    timeline.setMediaPath("mp1", "/data/omamessenger/media/outgoing/mp1-photo.jpg");

    timeline.upsert(Object.assign(root.photoMessage("mp1", 90), { outgoing: true, status: "sent" }), false);
    if (timeline.mediaPath("mp1") !== "") {
      return Check.fail("upsert kept a sent photo's stale outgoing mediaPath instead of dropping it: " + timeline.mediaPath("mp1"));
    }

    timeline.setMediaPath("mp1", "/data/omamessenger/media/mp1.jpg");
    timeline.upsert(Object.assign(root.photoMessage("mp1", 90), { outgoing: true, status: "delivered" }), false);
    if (timeline.mediaPath("mp1") !== "/data/omamessenger/media/mp1.jpg") {
      return Check.fail("upsert dropped an already-confirmed photo's resolved mediaPath on a later status update: " + timeline.mediaPath("mp1"));
    }
    // The update kept mediaPath on the row, so the row's byte count must
    // still include it, or the open chat's byte cap undercounts.
    const at = timeline._index["mp1"];
    const want = Timeline.rowBytes(timeline.model.get(at));
    if (timeline._order[at].bytes !== want) {
      return Check.fail("upsert counted " + timeline._order[at].bytes + " bytes for a row that holds " + want + ", missing the mediaPath it kept");
    }

    timeline.upsert(Object.assign(root.message("mt1", 91), { outgoing: true, status: "pending" }), false);
    timeline.setMediaPath("mt1", "/data/omamessenger/media/outgoing/mt1.txt");
    timeline.upsert(Object.assign(root.message("mt1", 91), { outgoing: true, status: "sent" }), false);
    if (timeline.mediaPath("mt1") !== "/data/omamessenger/media/outgoing/mt1.txt") {
      return Check.fail("upsert dropped mediaPath for a message with no media: " + timeline.mediaPath("mt1"));
    }

    return true;
  }

  // checkUpsertDropsMediaOnIdentityChange reproduces a service's own
  // end-to-end encrypted edit swapping a message's media for a
  // different kind, or for different bytes of the same kind: upsert
  // must drop the cached mediaPath and every verdict either way, since
  // they describe the bytes the edit just replaced, never the ones now
  // shown. A caption-only edit that leaves the same media alone must
  // keep whatever mediaPath is already there. Returns false, having
  // already called Check.fail, on the first thing that does not hold.
  function checkUpsertDropsMediaOnIdentityChange(): bool {
    timeline.upsert(Object.assign(root.message("me1", 95), { media: { kind: "voice", fileName: "note.ogg", duration: 5 } }), false);
    timeline.setMediaPath("me1", "/data/omamessenger/media/me1.ogg");
    timeline.setMediaPlayPath("me1", "/data/omamessenger/media/me1-play.wav");

    timeline.upsert(Object.assign(root.message("me1", 95), { edited: true, media: { kind: "photo", fileName: "note.ogg", width: 800, height: 600 } }), false);
    if (timeline.mediaPath("me1") !== "") {
      return Check.fail("upsert kept a stale mediaPath across an edit that changed the media kind: " + timeline.mediaPath("me1"));
    }
    if (timeline.mediaPlayKnown("me1")) {
      return Check.fail("upsert kept stale media verdicts across an edit that changed the media kind");
    }

    timeline.upsert(root.photoMessage("me2", 96), false);
    timeline.setMediaPath("me2", "/data/omamessenger/media/me2.jpg");

    timeline.upsert(Object.assign(root.photoMessage("me2", 96), { edited: true, text: "new caption" }), false);
    if (timeline.mediaPath("me2") !== "/data/omamessenger/media/me2.jpg") {
      return Check.fail("upsert dropped mediaPath for a caption-only edit that left the same media alone: " + timeline.mediaPath("me2"));
    }

    return true;
  }

  // checkUpsertKeepsVerifiedDimensionsAcrossUnrelatedUpdate reproduces
  // the gap docs/decisions.md described: MediaController.setMedia
  // records media.fetch's own verified size as verifiedWidth/
  // verifiedHeight on a loaded photo (see ui/lib/ImageBounds.js); an
  // unrelated message.updated echo - a reaction, in this test - must
  // not lose that verified size, since the attachment itself has not
  // changed, even though the service's own echo never carries these
  // UI-only fields at all. An edit that swaps in different media must
  // still clear them, exactly as it already clears mediaPath. Returns
  // false, having already called Check.fail, on the first thing that
  // does not hold.
  function checkUpsertKeepsVerifiedDimensionsAcrossUnrelatedUpdate(): bool {
    timeline.upsert(root.photoMessage("mv1", 97), false);
    timeline.setMedia("mv1", Object.assign({}, timeline.media("mv1"), { verifiedWidth: 390, verifiedHeight: 290 }));

    timeline.upsert(Object.assign(root.photoMessage("mv1", 97), { reactions: [{ emoji: "👍", count: 1, mine: true }] }), false);
    const afterReaction = timeline.media("mv1");
    if (!afterReaction || afterReaction.verifiedWidth !== 390 || afterReaction.verifiedHeight !== 290) {
      return Check.fail("upsert lost verified dimensions across an unrelated reaction update: " + JSON.stringify(afterReaction));
    }

    timeline.upsert(Object.assign(root.message("mv1", 97), { edited: true, media: { kind: "photo", width: 10, height: 10, fileName: "different.jpg" } }), false);
    const afterEdit = timeline.media("mv1");
    if (!afterEdit || afterEdit.verifiedWidth || afterEdit.verifiedHeight) {
      return Check.fail("upsert kept stale verified dimensions across an edit that changed the media: " + JSON.stringify(afterEdit));
    }

    return true;
  }

  // checkAnnotationsStayAlignedThroughInsertAndRemove reproduces a
  // group chat's annotations going out of step with its own rows: a
  // security review's exact Alice/Mallory sequence, posted oldest to
  // newest as Mallory's run of two then Alice's run of two, loaded as
  // the conversation's initial page so Timeline.annotate's own full
  // pass establishes a correct baseline to disturb. A live message
  // then arrives, through upsert exactly as message.added would
  // deliver it, between Alice's two messages rather than at the newest
  // end - and an already-loaded row is then deleted, through remove,
  // from the middle rather than either end - both "around existing
  // rows", never only at the front or back. Every row's own annotation
  // must still describe that same row afterwards: this compares
  // annotationTimeline's own annotations against a fresh, independent
  // Timeline.annotate() pass over the same final rows, rather than
  // hand-deriving the expected showSender/groupedWithOlder/showDay
  // values itself, since the annotation decision these must match is
  // already proven exhaustively in tests/unit/timeline.test.cjs - this
  // only checks that MessageTimeline's own bookkeeping kept every row
  // pointing at its own entry, never a neighbour's, through a
  // structural change. Returns false, having already called
  // Check.fail, on the first thing that does not hold.
  function checkAnnotationsStayAlignedThroughInsertAndRemove(): bool {
    const alice1 = Object.assign(root.message("alice1", 100), { senderId: "alice", senderName: "Alice" });
    const alice2 = Object.assign(root.message("alice2", 90), { senderId: "alice", senderName: "Alice" });
    const mallory1 = Object.assign(root.message("mallory1", 80), { senderId: "mallory", senderName: "Mallory" });
    const mallory2 = Object.assign(root.message("mallory2", 70), { senderId: "mallory", senderName: "Mallory" });

    annotationTimeline.loadInitial(annotationService, "g1", () => true, true);
    annotationService.firstPage(null, { hasMore: false, messages: [alice1, alice2, mallory1, mallory2] });

    // mallory1 (not either end) is revoked first, the way a delete
    // removes a message for everyone.
    annotationTimeline.remove("mallory1", true);

    // Then a message from Mallory arrives out of order, landing
    // between Alice's two messages rather than at the newest end -
    // still through upsert, exactly as a real message.added event for
    // a message whose own send time put it there would deliver it.
    // Removing before inserting, rather than after, means the insert's
    // own shift is the last thing to disturb alice2's position, so a
    // caller that fixed up only the remove's own touched row could not
    // accidentally also leave alice2's annotation correct by luck.
    const mallory3 = Object.assign(root.message("mallory3", 95), { senderId: "mallory", senderName: "Mallory" });
    annotationTimeline.upsert(mallory3, true, "");

    return root._checkAnnotationsMatchFreshRecompute(annotationTimeline, true);
  }

  // _checkAnnotationsMatchFreshRecompute compares tl's own annotations
  // against an independent Timeline.annotate() pass over its current
  // rows, so a caller can disturb tl with whatever inserts and removes
  // it likes and then confirm every row still carries its own
  // annotation, never one shifted over from a neighbour. Returns
  // false, having already called Check.fail, the first time a row's
  // annotation does not match.
  function _checkAnnotationsMatchFreshRecompute(tl: var, isGroup: bool): bool {
    const rows = tl.snapshot();
    const want = Timeline.annotate(rows, isGroup, Date.now());
    const got = tl.annotations;

    if (got.length !== want.length) {
      return Check.fail("annotations holds " + got.length + " entries for " + want.length + " loaded rows after inserting and removing around existing rows");
    }
    for (let i = 0; i < want.length; i++) {
      if (JSON.stringify(got[i]) !== JSON.stringify(want[i])) {
        return Check.fail("row " + i + " (" + rows[i].id + ") has annotation " + JSON.stringify(got[i]) + ", want its own " + JSON.stringify(want[i]) + " - it is reading a neighbour's annotation");
      }
    }
    return true;
  }

  // checkLoadOlderDropsStaleReply reproduces scrolling up in conversation
  // "a", switching to conversation "b" before the older page answers, and
  // then that stale page finally arriving: it must not splice "a"'s
  // messages into "b"'s timeline, or overwrite hasMore/historyUnavailable
  // with "a"'s values, the same staleness guard loadInitial already has.
  function checkLoadOlderDropsStaleReply(): void {
    staleTimeline.loadInitial(staleService, "a", () => "a" === root.staleActiveId, false);
    staleService.pending.shift()(null, { hasMore: true, messages: [root.message("a1", 1)] });

    staleTimeline.loadOlder(staleService, "a", () => "a" === root.staleActiveId, false);
    const staleReply = staleService.pending.shift();

    root.staleActiveId = "b";
    staleTimeline.loadInitial(staleService, "b", () => "b" === root.staleActiveId, false);
    staleService.pending.shift()(null, { hasMore: false, messages: [root.message("b1", 1)] });

    const idsBeforeStaleReply = root.idsOf(staleTimeline);
    staleReply(null, { hasMore: true, historyUnavailable: true, messages: [root.message("a0", 0)] });

    if (root.idsOf(staleTimeline) !== idsBeforeStaleReply) {
      Check.fail("a stale loadOlder reply for a closed conversation changed the messages of the one now open: " + root.idsOf(staleTimeline));
      return;
    }
    if (staleTimeline.hasMore !== false) {
      Check.fail("a stale loadOlder reply overwrote hasMore for the conversation actually open");
      return;
    }
    if (staleTimeline.historyUnavailable !== false) {
      Check.fail("a stale loadOlder reply overwrote historyUnavailable for the conversation actually open");
      return;
    }

    root.checkStaleLoadOlderReplyDoesNotUnlockOrError();
  }

  // checkStaleLoadOlderReplyDoesNotUnlockOrError is a fresh, standalone
  // two-conversation scenario ("x" then "y", neither related to the
  // "a"/"b" ones above): "x"'s own older-page request is still
  // unanswered when the conversation switches to "y", which starts
  // its own older-page request; "x"'s late reply - an error - must
  // not write into "y"'s lastError, and must not free the lock a
  // second, concurrent loadOlder("y") call would need to actually
  // start one of its own.
  function checkStaleLoadOlderReplyDoesNotUnlockOrError(): void {
    root.staleActiveId = "x";
    staleTimeline.loadInitial(staleService, "x", () => "x" === root.staleActiveId, false);
    staleService.pending.shift()(null, { hasMore: true, messages: [root.message("x1", 1)] });
    staleTimeline.loadOlder(staleService, "x", () => "x" === root.staleActiveId, false);
    const staleXReply = staleService.pending.shift();

    root.staleActiveId = "y";
    staleTimeline.loadInitial(staleService, "y", () => "y" === root.staleActiveId, false);
    staleService.pending.shift()(null, { hasMore: true, messages: [root.message("y1", 1)] });
    staleTimeline.loadOlder(staleService, "y", () => "y" === root.staleActiveId, false);
    if (staleService.pending.length !== 1) {
      Check.fail("setup: \"y\"'s own loadOlder did not start its own request, got " + staleService.pending.length + " pending");
      return;
    }

    staleXReply({ code: -32000, message: "unexpected" }, null);
    if (staleTimeline.lastError) {
      Check.fail("\"x\"'s stale loadOlder error reached lastError for the conversation actually open: " + staleTimeline.lastError);
      return;
    }

    staleTimeline.loadOlder(staleService, "y", () => "y" === root.staleActiveId, false);
    if (staleService.pending.length !== 1) {
      Check.fail("\"x\"'s stale reply freed the lock: a second, concurrent loadOlder(\"y\") call was allowed to start its own request");
      return;
    }

    root.checkLoadInitialDropsStaleError();
  }

  // checkLoadInitialDropsStaleError reproduces opening conversation "p",
  // switching away to "q" before the first page answers, then that stale
  // reply failing: the error must not reach lastError for the
  // conversation actually open now, the same guard loadOlder already has.
  function checkLoadInitialDropsStaleError(): void {
    staleService.pending = []; // drop "y"'s still-pending loadOlder left over above
    root.staleActiveId = "p";
    staleTimeline.loadInitial(staleService, "p", () => "p" === root.staleActiveId, false);
    const staleReply = staleService.pending.shift();

    root.staleActiveId = "q";
    staleTimeline.loadInitial(staleService, "q", () => "q" === root.staleActiveId, false);
    staleService.pending.shift()(null, { hasMore: false, messages: [root.message("q1", 1)] });

    staleReply({ code: -32000, message: "unexpected" }, null);
    if (staleTimeline.lastError) {
      Check.fail("a stale loadInitial reply's error reached lastError for the conversation actually open: " + staleTimeline.lastError);
      return;
    }

    console.log("PASS MessageTimeline");
    Qt.exit(0);
  }
}
