.pragma library
.import "Keymap.js" as Keymap
.import "KeyBindings.js" as KeyBindings
.import "Rail.js" as Rail
.import "Snooze.js" as Snooze
.import "Format.js" as Format
.import "Links.js" as Links

// Fuzzy matching for the command palette, in the style of Telescope or
// Alfred: the letters typed must appear in order, and matches at word
// starts or in unbroken runs rank first.
//
// modeFor's MODES table also says what each of the palette's modes
// ("commands", "conversations", "links", "snoozeCustom",
// "sendLaterCustom", "scheduledMessages", "keyBindings") matches
// against and how it turns a match into a row to show, so
// WindowController.qml never branches on the mode string itself; adding
// a mode is one entry in that table.

// search returns the items whose text matches query, best first. textOf
// picks the text to match from an item: a single string, or an array of
// candidate strings (a label plus its extra search keywords, see
// bestScore) when more than one text should count as a match for the
// same item. tieBreak, when given, rates an item for a tie that score
// alone cannot settle, higher ranking first; it defaults to leaving
// every item tied, so callers that have nothing to add here keep the
// original stable order (see DEFAULT_MODE's own tieBreak, which keeps a
// compound action from winning one). An empty query keeps every item in
// its original order.
function search(items, query, textOf, tieBreak) {
  const wanted = (query ?? '').trim().toLowerCase();
  if (!wanted) {
    return items.slice();
  }

  const rank = tieBreak || (() => 0);

  return items
    .map((item, index) => ({ item, index, score: bestScore(textOf(item), wanted) }))
    .filter((entry) => entry.score > 0)
    .sort((a, b) => b.score - a.score || rank(b.item) - rank(a.item) || a.index - b.index)
    .map((entry) => entry.item);
}

// bestScore returns the best of score()'s rating of wanted against
// candidates: a single string, or several (a label and its keywords),
// each scored on its own and the highest kept, so a command whose label
// alone would only score a scattered fuzzy match still ranks by its
// exact keyword instead (see chat.markUnread's "read" keyword). The
// first candidate is always the item's own primary text (a command's
// label, a conversation's title, ...; see DEFAULT_MODE's textOf), so
// labelBonus only ever rewards an exact or prefix match there, never a
// secondary keyword: typing a command's own name in full must always
// resolve to that command, not to another one that merely keeps the
// same words among its search keywords (see "Send later" vs the
// scheduled-message commands' own "send later" keyword).
function bestScore(candidates, wanted) {
  const texts = Array.isArray(candidates) ? candidates : [candidates];
  let best = 0;
  for (let i = 0; i < texts.length; i++) {
    const text = (texts[i] ?? '').toLowerCase();
    const bonus = i === 0 ? labelBonus(text, wanted) : 0;
    best = Math.max(best, bonus + score(text, wanted));
  }
  return best;
}

// conversationOrder sorts conversations the way Ctrl+K lists them before a
// query narrows them: every unread one first, most recently active within
// that group, then the rest by recency. search()'s own tie-break keeps the
// original index order for equally-scored matches, so sorting into this
// order first keeps unread chats grouped first among the matches too, not
// just in the unfiltered list.
function conversationOrder(conversations) {
  return (conversations ?? []).slice().sort((a, b) => {
    const unreadA = (a.unread ?? 0) > 0;
    const unreadB = (b.unread ?? 0) > 0;
    if (unreadA !== unreadB) return unreadA ? -1 : 1;

    return (b.lastActivity ?? 0) - (a.lastActivity ?? 0);
  });
}

// messageRows turns conversations.list's search results into the unified
// command palette's "Messages" section: one row per conversation whose
// newest message matching the query is known (matchMessageId), naming
// who sent it, which conversation it is in and a snippet to show, kept
// in the order the search already ranked them. A row with no
// matchMessageId only matched by its title, so it belongs in the
// "Conversations" section instead, not here. Format.previewText caps the
// snippet again as defence in depth against an oversized value.
function messageRows(conversations) {
  return (conversations ?? [])
    .filter((c) => c.matchMessageId)
    .map((c) => ({
      conversationId: c.id,
      messageId: c.matchMessageId,
      sender: c.matchSender || '',
      conversationTitle: c.title,
      service: c.service,
      snippet: Format.previewText(c.match || '')
    }));
}

// TIER_WEIGHT separates how well wanted sits in text from the finer
// letter-by-letter score below: it is comfortably larger than any
// plausible fuzzy accumulation for a real command label, so a tier
// always wins over the one below it, regardless of how long either
// label is. A whole-word match for wanted ranks above one that is only
// a word's prefix, which ranks above wanted appearing anywhere else in
// text (mid-word, or not as a substring at all) - exactly "exact word
// and prefix matches outrank fuzzy subsequence matches".
const TIER_WEIGHT = 1000;

// wordTier rates how wanted sits in text as a substring: 2 for a whole
// word (bounded by text's own start/end or a space on both sides), 1
// for a word's prefix (bounded on the left only), 0 for anywhere else,
// including not matching as a substring at all.
function wordTier(text, wanted) {
  const whole = text.indexOf(wanted);
  if (whole < 0) {
    return 0;
  }

  const startsWord = whole === 0 || text[whole - 1] === ' ';
  if (!startsWord) {
    return 0;
  }

  const endsWord = whole + wanted.length === text.length || text[whole + wanted.length] === ' ';

  return endsWord ? 2 : 1;
}

// score rates how well text matches wanted, or returns 0 when the letters
// do not all appear in order. The tier above (see wordTier) dominates the
// result; within the same tier, each matched letter adds 1, plus 3 at
// the start of a word and 2 when it follows the previous match directly,
// so a fuller or more contiguous match of the same tier still ranks
// higher.
function score(text, wanted) {
  let fuzzy = 0;
  let from = 0;
  let previous = -2;

  for (const ch of wanted) {
    const at = text.indexOf(ch, from);
    if (at < 0) {
      return 0;
    }

    fuzzy += 1 + (at === 0 || text[at - 1] === ' ' ? 3 : 0) + (at === previous + 1 ? 2 : 0);
    previous = at;
    from = at + 1;
  }

  return wordTier(text, wanted) * TIER_WEIGHT + fuzzy;
}

// LABEL_EXACT_BONUS and LABEL_PREFIX_BONUS sit comfortably above any
// score() can reach through wordTier's own top tier plus fuzzy credit,
// so an item whose own primary text exactly names, or starts with,
// what was typed always outranks another item that only ties it on an
// ordinary word-start or fuzzy match (see bestScore).
const LABEL_EXACT_BONUS = TIER_WEIGHT * 10;
const LABEL_PREFIX_BONUS = TIER_WEIGHT * 5;

// labelBonus adds LABEL_EXACT_BONUS when text equals wanted outright,
// or LABEL_PREFIX_BONUS when text merely starts with it, so typing a
// command's full name, or the start of it, always resolves to that
// command first (see bestScore).
function labelBonus(text, wanted) {
  if (text === wanted) {
    return LABEL_EXACT_BONUS;
  }
  if (text.startsWith(wanted)) {
    return LABEL_PREFIX_BONUS;
  }
  return 0;
}

// MODES says, for every palette mode but the default "commands" one,
// how to compute its matches (results) and how to turn those matches
// into rows ({label, detail, keys, unread, section}) for PaletteRow
// (items). ctx carries whatever a mode needs: query always, and
// otherwise whichever of listController, messageResults, linkChoices,
// bindings, keyBindingConflicts, keyBindingErrors, service and now
// WindowController.qml's _paletteContext fills in.
var MODES = {
  conversations: {
    results: (ctx) => search(ctx.listController ? conversationOrder(ctx.listController.all) : [], ctx.query, (c) => c.title),
    items: (results, ctx) => results.map((c) => ({
      label: c.title, detail: Rail.serviceLabel(c.service, ctx.service ? ctx.service.services : []),
      keys: '', unread: c.unread ?? 0, section: 'conversation'
    })).concat(ctx.messageResults.map((m) => ({
      label: (m.sender ? m.sender + ': ' : '') + m.snippet,
      detail: m.conversationTitle,
      keys: '', unread: 0, section: 'message'
    })))
  },
  // linkChoices is already {url, displayText} pairs, passed through
  // unchanged by results(); items() shows the real host first (the same
  // one LinkOpenConfirm would show), eliding from the left when it must
  // elide at all so the registrable domain at the host's own end always
  // stays visible - cutting the other way once hid exactly the part
  // that decides where the link really goes. The full url always goes
  // in the detail, never cut. A link with no host to show (a tg: or
  // mailto:, or one too long for Links.linkDestinationSummary to show
  // in full) falls back to showing the url itself as the label.
  links: {
    results: (ctx) => search(ctx.linkChoices, ctx.query, (c) => c.url),
    items: (results) => results.map((c) => {
      const summary = Links.linkDestinationSummary(c.url);
      const host = summary && !summary.tooLong ? summary.value : c.url;
      return { label: 'Open link: ' + host, detail: c.url, keys: '', labelElide: 'left' };
    })
  },
  snoozeCustom: {
    results: (ctx) => Snooze.preview(ctx.query, ctx.now),
    items: (results) => results.map((r) => ({ label: r.label, detail: '', keys: '' }))
  },
  // sendLaterCustom lists Snooze's named presets plus a preview row for a
  // typed custom time ("18:00", "2h", "mon 9:00").
  sendLaterCustom: {
    results: (ctx) => {
      const presets = search(Snooze.sendLaterPresets(ctx.now), ctx.query, (p) => p.label);
      const typed = Snooze.parse(ctx.query, ctx.now);
      return typed === null ? presets : presets.concat([{ at: typed }]);
    },
    items: (results, ctx) => results.map((r) => r.label
      ? { label: r.label, detail: Format.snoozeUntilLabel(r.at, ctx.now), keys: '' }
      : { label: Format.sendAtLabel(r.at, ctx.now), detail: '', keys: '' })
  },
  // scheduledMessages lists every queued message, best match first against
  // its text; id and text ride along so scheduledMessagesForChat can reuse
  // this shape for actions that need the message itself.
  scheduledMessages: {
    results: (ctx) => search(ctx.scheduledMessages || [], ctx.query, (m) => m.text),
    items: (results, ctx) => results.map((m) => ({
      label: `${Format.sendAtLabel(m.sendAt, ctx.now)}: ${Format.singleLine(m.text)}`,
      detail: '', keys: '', conversationId: m.conversationId, id: m.id, text: m.text
    }))
  },
  // scheduledMessagesForChat is scheduledMessages narrowed to the open chat.
  scheduledMessagesForChat: {
    results: (ctx) => search(
      (ctx.scheduledMessages || []).filter((m) => m.conversationId === ctx.conversationId),
      ctx.query, (m) => m.text
    ),
    items: (results, ctx) => MODES.scheduledMessages.items(results, ctx)
  },
  keyBindings: {
    results: (ctx) => search(KeyBindings.rows(ctx.bindings, ctx.keyBindingConflicts, ctx.keyBindingErrors), ctx.query, (r) => r.label),
    items: (results) => results
  }
};

// COMPOUND_ACTIONS are commands that do more than their query might ask
// for - archiving a chat as well as marking it read, or archiving every
// read chat at once - so a tie against a command that does only the one
// thing the query named must never go to one of these instead (see
// DEFAULT_MODE's tieBreak).
var COMPOUND_ACTIONS = new Set(['chat.archiveRead', 'list.archiveAllRead']);

// commandRank rates a command for a tie score alone cannot settle:
// lowest for a compound action (see COMPOUND_ACTIONS), since it does
// more than the query asked for; highest for one that is scoped to a
// particular chat ("list" or "conversation", see Keymap.commands),
// since the query is almost always about the chat someone has open or
// highlighted, not a global setting or toggle, which ranks in between.
function commandRank(c) {
  if (COMPOUND_ACTIONS.has(c.action)) return -1;
  return c.scoped ? 1 : 0;
}

// DEFAULT_MODE is "commands": every command binding, best match first,
// matched against its label and any extra keywords it declared (see
// chat.markUnread), shown as-is. Ties go by commandRank above.
var DEFAULT_MODE = {
  results: (ctx) => search(Keymap.commands(ctx.bindings), ctx.query, (c) => [c.label].concat(c.keywords || []), commandRank),
  items: (results) => results
};

// modeFor returns mode's MODES entry, or DEFAULT_MODE for "commands" or
// any mode without one, so results() and items() below never need to
// branch on the mode string themselves.
function modeFor(mode) {
  return MODES[mode] || DEFAULT_MODE;
}

// results returns paletteResults for mode: the matched commands,
// conversations, links, key-binding rows, or the one snoozeCustom
// preview row, best match first.
function results(mode, ctx) {
  return modeFor(mode).results(ctx);
}

// items turns results into the rows PaletteRow shows for mode, folding
// in anything mode-specific; "conversations" mode appends its separate
// "Messages" section from ctx.messageResults.
function items(mode, matches, ctx) {
  return modeFor(mode).items(matches, ctx);
}
