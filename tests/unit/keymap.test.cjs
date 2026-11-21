'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const Keymap = load('lib/Keymap.js');
const { KEY, MOD } = Keymap;

// letter returns the Qt key code for a letter or digit.
const letter = (ch) => ch.toUpperCase().charCodeAt(0);

// Each row: context, key, modifiers, typed text, expected action.
const cases = [
  ['list', KEY.Slash, MOD.Ctrl, '', 'palette.commands'],
  ['list', KEY.Question, MOD.Ctrl | MOD.Shift, '', 'palette.commands'],
  ['compose', letter('p'), MOD.Ctrl | MOD.Shift, '', 'palette.commands'],
  ['list', letter('k'), MOD.Ctrl, '', 'palette.conversations'],
  ['conversation', letter('t'), MOD.Ctrl, '', 'palette.conversations'],
  ['list', letter('g'), MOD.Ctrl, '', 'search.focus'],
  ['list', letter('n'), MOD.Ctrl, '', 'chat.new'],
  ['list', letter('k'), MOD.Ctrl | MOD.Shift, '', 'chat.new'],
  ['conversation', letter('j'), MOD.Ctrl, '', 'unread.next'],
  ['list', KEY.Down, MOD.Alt | MOD.Shift, '', 'unread.next'],
  ['list', KEY.Up, MOD.Alt | MOD.Shift, '', 'unread.prev'],
  ['compose', KEY.Down, MOD.Alt, '', 'chat.next'],
  ['compose', KEY.Up, MOD.Alt, '', 'chat.prev'],
  ['list', letter('0'), MOD.Ctrl, '', 'rail.all'],
  ['list', letter('1'), MOD.Ctrl, '', 'rail.whatsapp'],
  ['list', letter('2'), MOD.Ctrl, '', 'rail.telegram'],
  ['list', KEY.Tab, MOD.Ctrl, '', 'rail.next'],
  ['list', KEY.Backtab, MOD.Ctrl | MOD.Shift, '', 'rail.prev'],
  ['list', letter('w'), MOD.Ctrl, '', 'window.hide'],
  ['compose', letter('q'), MOD.Ctrl, '', 'app.quit'],
  ['compose', KEY.Escape, 0, '', 'escape'],

  ['list', letter('j'), 0, 'j', 'cursor.down'],
  ['list', KEY.Down, 0, '', 'cursor.down'],
  ['list', letter('k'), 0, 'k', 'cursor.up'],
  ['list', letter('g'), 0, 'g', 'cursor.top'],
  ['list', letter('g'), MOD.Shift, 'G', 'cursor.bottom'],
  ['list', KEY.Return, 0, '\r', 'chat.open'],
  ['list', KEY.Enter, 0, '\r', 'chat.open'],
  ['list', KEY.Tab, 0, '\t', 'pane.conversation'],
  ['list', letter('m'), 0, 'm', 'chat.mute'],
  ['list', KEY.Slash, 0, '/', 'list.focusSearch'],

  ['conversation', letter('j'), 0, 'j', 'message.highlightNewer'],
  ['conversation', letter('k'), 0, 'k', 'message.highlightOlder'],
  ['conversation', letter('d'), MOD.Ctrl, '', 'scroll.pageDown'],
  ['conversation', letter('g'), MOD.Shift, 'G', 'scroll.newest'],
  ['conversation', letter('i'), 0, 'i', 'compose.focus'],
  ['conversation', KEY.Return, 0, '\r', 'message.open'],
  ['conversation', letter('h'), 0, 'h', 'pane.list'],
  ['conversation', letter('r'), 0, 'r', 'message.reply'],
  ['conversation', letter('e'), 0, 'e', 'message.react'],
  ['conversation', letter('d'), 0, 'd', 'message.delete'],
  ['conversation', letter('t'), 0, 't', 'message.retry'],
  ['conversation', letter('r'), MOD.Shift, 'R', ''],
  ['conversation', letter('o'), 0, 'o', 'message.openLink'],
  ['conversation', letter('p'), 0, 'p', 'message.goToQuote'],
  ['conversation', letter('v'), 0, 'v', 'message.vote'],
  ['list', letter('a'), MOD.Ctrl | MOD.Shift, '', 'list.unread'],
  ['conversation', letter('a'), MOD.Ctrl | MOD.Shift, '', 'list.unread'],
  ['compose', letter('a'), MOD.Ctrl | MOD.Shift, '', 'list.unread'],
  ['list', letter('a'), MOD.Ctrl, '', ''],
  ['list', letter('r'), MOD.Ctrl, '', 'helper.retryInstall'],
  ['conversation', letter('r'), MOD.Ctrl, '', 'helper.retryInstall'],

  ['compose', KEY.Return, 0, '\r', 'message.send'],
  ['compose', KEY.Return, MOD.Shift, '\r', 'compose.newline'],
  // Ctrl+J inserts a newline while writing, the composer's own binding
  // winning over the global "next unread conversation" one for the same
  // key (see Keymap.js's compose.newline comment).
  ['compose', letter('j'), MOD.Ctrl, '', 'compose.newline'],
  // Outside the composer, Ctrl+J still means "next unread conversation",
  // unchanged: a list or conversation context has no binding of its own
  // for it, so the global one applies.
  ['list', letter('j'), MOD.Ctrl, '', 'unread.next'],
  // Alt+Shift+Down/Up keep jumping to the next/previous unread
  // conversation while writing: unlike Ctrl+J, compose claims no
  // binding of its own for them, so the global ones still apply.
  ['compose', KEY.Down, MOD.Alt | MOD.Shift, '', 'unread.next'],
  ['compose', KEY.Up, MOD.Alt | MOD.Shift, '', 'unread.prev'],
  ['compose', letter('j'), 0, 'j', ''],
  ['search', KEY.Return, 0, '\r', 'search.accept'],
  ['search', letter('j'), 0, 'j', ''],

  ['dialog', letter('k'), MOD.Ctrl, '', 'dialog.up'],
  ['dialog', KEY.Tab, MOD.Ctrl, '', 'dialog.nextAccount'],
  ['palette', letter('k'), MOD.Ctrl, '', 'palette.up'],
  ['palette', letter('j'), MOD.Ctrl, '', 'palette.down'],
  ['palette', letter('n'), MOD.Ctrl, '', 'palette.down'],
  ['palette', KEY.Return, 0, '\r', 'palette.accept'],
  ['palette', letter('j'), 0, 'j', ''],

  ['reactionPicker', KEY.Left, 0, '', 'reaction.left'],
  ['reactionPicker', KEY.Right, 0, '', 'reaction.right'],
  ['reactionPicker', KEY.Enter, 0, '\r', 'reaction.accept'],
  ['reactionPicker', KEY.Escape, 0, '', 'escape'],

  ['pollVote', letter('j'), 0, 'j', 'pollVote.down'],
  ['pollVote', KEY.Down, 0, '', 'pollVote.down'],
  ['pollVote', letter('k'), 0, 'k', 'pollVote.up'],
  ['pollVote', KEY.Up, 0, '', 'pollVote.up'],
  ['pollVote', KEY.Space, 0, ' ', 'pollVote.toggle'],
  ['pollVote', KEY.Enter, 0, '\r', 'pollVote.accept'],
  // Escape in the poll vote list cancels voting without leaving the
  // conversation, the same way mentionPicker's own Escape never falls
  // through to the global "escape" action.
  ['pollVote', KEY.Escape, 0, '', 'pollVote.cancel'],

  ['mentionPicker', KEY.Down, 0, '', 'mention.down'],
  ['mentionPicker', KEY.Up, 0, '', 'mention.up'],
  ['mentionPicker', KEY.Tab, 0, '\t', 'mention.accept'],
  ['mentionPicker', KEY.Enter, 0, '\r', 'mention.accept'],
  // Escape closes the picker without leaving the composer: it must never
  // fall through to the global "escape" action while the picker is open.
  ['mentionPicker', KEY.Escape, 0, '', 'mention.cancel'],

  ['compose', KEY.Period, MOD.Ctrl, '', 'compose.spellSuggestions'],

  ['spellPicker', KEY.Down, 0, '', 'spell.down'],
  ['spellPicker', KEY.Up, 0, '', 'spell.up'],
  ['spellPicker', KEY.Tab, 0, '\t', 'spell.accept'],
  ['spellPicker', KEY.Enter, 0, '\r', 'spell.accept'],
  ['spellPicker', letter('a'), 0, 'a', 'spell.addToDictionary'],
  ['spellPicker', letter('i'), 0, 'i', 'spell.ignore'],
  // Escape closes the picker without leaving the composer, the same way
  // mentionPicker's own Escape never falls through to the global
  // "escape" action.
  ['spellPicker', KEY.Escape, 0, '', 'spell.cancel'],

  // The viewer and the reaction picker share Left/Right physically, but
  // never open at once (see Navigation.keyContext); each context only
  // answers to its own binding.
  ['viewer', KEY.Right, 0, '', 'viewer.next'],
  ['viewer', KEY.Left, 0, '', 'viewer.prev'],
  ['viewer', letter('o'), 0, 'o', 'viewer.openExternal'],
  ['viewer', KEY.Escape, 0, '', 'escape'],
  ['viewer', KEY.Enter, 0, '\r', ''],
  ['list', KEY.Right, 0, '', ''],

  ['chooseService', letter('j'), 0, 'j', 'setup.down'],
  ['chooseService', KEY.Down, 0, '', 'setup.down'],
  ['chooseService', letter('k'), 0, 'k', 'setup.up'],
  ['chooseService', KEY.Return, 0, '\r', 'setup.accept'],
  ['chooseService', letter('t'), 0, 't', 'setup.chooseTelegram'],
  ['chooseService', letter('w'), 0, 'w', 'setup.chooseWhatsapp'],
  ['chooseService', KEY.Escape, 0, '', 'escape'],

  ['qr', letter('p'), 0, 'p', 'qr.usePhone'],
  ['qr', KEY.Escape, 0, '', 'escape'],
  ['phone', letter('q'), 0, 'q', 'phone.useQr'],
  ['phone', KEY.Escape, 0, '', 'phone.back'],

  ['removeAccount', letter('j'), 0, 'j', 'remove.down'],
  ['removeAccount', KEY.Down, 0, '', 'remove.down'],
  ['removeAccount', letter('k'), 0, 'k', 'remove.up'],
  ['removeAccount', letter('2'), 0, '2', 'remove.pick2'],
  ['removeAccount', letter('9'), 0, '9', 'remove.pick9'],
  ['removeAccount', KEY.Return, 0, '\r', 'remove.accept'],
  ['removeAccount', letter('y'), 0, 'y', 'remove.accept'],
  ['removeAccount', letter('n'), 0, 'n', 'remove.cancel'],
  ['removeAccount', KEY.Escape, 0, '', 'escape'],

  ['confirm', letter('h'), 0, 'h', 'close.left'],
  ['confirm', KEY.Left, 0, '', 'close.left'],
  ['confirm', letter('l'), 0, 'l', 'close.right'],
  ['confirm', KEY.Return, 0, '\r', 'close.accept'],
  ['confirm', letter('c'), 0, 'c', 'close.cancel'],
  ['confirm', letter('q'), 0, 'q', 'close.quit'],
  ['confirm', letter('k'), 0, 'k', 'close.keep'],

  ['deleteConfirm', letter('h'), 0, 'h', 'delete.left'],
  ['deleteConfirm', KEY.Left, 0, '', 'delete.left'],
  ['deleteConfirm', letter('l'), 0, 'l', 'delete.right'],
  ['deleteConfirm', KEY.Return, 0, '\r', 'delete.accept'],
  ['deleteConfirm', letter('e'), 0, 'e', 'delete.everyone'],
  ['deleteConfirm', letter('m'), 0, 'm', 'delete.forMe'],
  ['deleteConfirm', letter('n'), 0, 'n', 'delete.cancel'],
  ['deleteConfirm', KEY.Escape, 0, '', 'escape'],

  ['linkConfirm', KEY.Return, 0, '\r', 'linkConfirm.cancel'],
  ['linkConfirm', letter('n'), 0, 'n', 'linkConfirm.cancel'],
  ['linkConfirm', letter('c'), 0, 'c', 'linkConfirm.copy'],
  ['linkConfirm', letter('y'), 0, 'y', 'linkConfirm.accept'],
  ['linkConfirm', KEY.Escape, 0, '', 'escape'],
  // A highlighted message's own keys never fall through to it while
  // this dialog is open; see Navigation.js's keyContext.
  ['linkConfirm', letter('o'), 0, 'o', ''],
  ['linkConfirm', letter('d'), 0, 'd', ''],

  // Ctrl+V and Shift+Insert paste through the helper's bounded
  // clipboard.readText in every context with an editable field, except
  // the composer, whose own compose.attach binding (tried first, as a
  // context binding) keeps owning both keys there - an image paste
  // first, text only as its own fallback.
  ['search', letter('v'), MOD.Ctrl, '', 'field.paste'],
  ['search', KEY.Insert, MOD.Shift, '', 'field.paste'],
  ['palette', letter('v'), MOD.Ctrl, '', 'field.paste'],
  ['dialog', letter('v'), MOD.Ctrl, '', 'field.paste'],
  ['chooseService', letter('v'), MOD.Ctrl, '', 'field.paste'],
  ['removeAccount', letter('v'), MOD.Ctrl, '', 'field.paste'],
  ['compose', letter('v'), MOD.Ctrl, '', 'compose.attach'],
  ['compose', KEY.Insert, MOD.Shift, '', 'compose.attach']
];

for (const [context, key, modifiers, text, want] of cases) {
  test(`match in ${context}: key ${key.toString(16)} mods ${modifiers.toString(16)} → ${want || 'nothing'}`, () => {
    assert.strictEqual(Keymap.match(context, key, modifiers, text), want);
  });
}

test('every global binding uses Ctrl or Alt, or is Escape or Shift+Insert, so typing is never stolen', () => {
  // Shift+Insert is allowed alongside Escape: Insert has no printable
  // text of its own (see KEY_NAMES/keyCodes), so Shift+Insert can never
  // be mistaken for a character someone is actually typing, the same
  // reason Escape needs no Ctrl or Alt either.
  for (const binding of Keymap.BINDINGS.filter((b) => b.contexts.includes('global'))) {
    for (const spec of binding.keys) {
      assert.ok(/^(Ctrl|Alt)\+/.test(spec) || spec === 'Escape' || spec === 'Shift+Insert', `${binding.action}: ${spec}`);
    }
  }
});

test('display shows keys the way people read them', () => {
  assert.strictEqual(Keymap.display('Ctrl+Slash'), 'Ctrl+/');
  assert.strictEqual(Keymap.display('Alt+Shift+Down'), 'Alt+Shift+↓');
  assert.strictEqual(Keymap.display('Ctrl+K'), 'Ctrl+K');
  assert.strictEqual(Keymap.display('Left'), '←');
  assert.strictEqual(Keymap.display('Right'), '→');
  assert.strictEqual(Keymap.display('Ctrl+Period'), 'Ctrl+.');
});

test('the palette offers the spelling suggestions shortcut', () => {
  assert.strictEqual(Keymap.keyFor('compose.spellSuggestions'), 'Ctrl+.');
  assert.ok(Keymap.commands().some((c) => c.action === 'compose.spellSuggestions'));
});

test('bindingsFor hints Send later in the compose context, so the clock button is not the only sign it exists', () => {
  const compose = Keymap.bindingsFor('compose');
  const sendLater = compose.find((b) => b.action === 'compose.sendLater');

  assert.ok(sendLater, 'compose.sendLater should be hinted in the compose context');
  assert.strictEqual(Keymap.display(sendLater.keys[0]) + ' ' + sendLater.label, 'Ctrl+L Send later');
});

test('bindingsFor hints the photo viewer steps without offering them as commands', () => {
  const actions = Keymap.bindingsFor('viewer').map((b) => b.action);

  assert.ok(actions.includes('viewer.next'));
  assert.ok(actions.includes('viewer.prev'));
  assert.ok(!Keymap.commands().some((c) => c.action === 'viewer.next'));
});

test('the palette offers commands with their first key', () => {
  const commands = Keymap.commands();

  const jump = commands.find((c) => c.action === 'palette.conversations');
  assert.deepEqual(jump, { action: 'palette.conversations', label: 'Jump to conversation', keys: 'Ctrl+K', keywords: [], scoped: false });
  assert.ok(!commands.some((c) => c.action === 'palette.commands' || c.action === 'cursor.down'));
});

test('bindingsFor puts the context hints before the global ones', () => {
  const actions = Keymap.bindingsFor('list').map((b) => b.action);

  assert.strictEqual(actions[0], 'chat.open');
  assert.ok(actions.includes('palette.commands'));
  assert.ok(!actions.includes('message.send'));
});

test('the palette offers commands that have no key, with none shown', () => {
  const add = Keymap.commands().find((c) => c.action === 'account.add');

  assert.deepEqual(add, { action: 'account.add', label: 'Add an account', keys: '', keywords: [], scoped: false });
  assert.ok(Keymap.commands().some((c) => c.action === 'account.addOwnKeys'));
  assert.ok(Keymap.commands().some((c) => c.action === 'account.remove'));
  assert.ok(Keymap.commands().some((c) => c.action === 'list.showAll'));
});

test('composeHint names the mode from the real compose.focus and escape keys', () => {
  assert.strictEqual(Keymap.composeHint(false), 'i to write');
  assert.strictEqual(Keymap.composeHint(true), 'Writing · Esc to stop');
});

test('keyFor shows an action\'s own primary key, for a label that names its own shortcut', () => {
  assert.strictEqual(Keymap.keyFor('viewer.openExternal'), 'o');
  assert.strictEqual(Keymap.keyFor('helper.retryInstall'), 'Ctrl+R');
});

test('keyFor returns "" for an action with no key', () => {
  assert.strictEqual(Keymap.keyFor('list.showAll'), '');
});

test('the palette offers opening a link and going to a quote, and retrying the helper install', () => {
  const commands = Keymap.commands();

  assert.ok(commands.some((c) => c.action === 'message.openLink'));
  assert.ok(commands.some((c) => c.action === 'message.goToQuote'));
  assert.ok(commands.some((c) => c.action === 'viewer.openExternal'));

  const retry = commands.find((c) => c.action === 'helper.retryInstall');
  assert.deepEqual(retry, { action: 'helper.retryInstall', label: 'Retry installing the helper', keys: 'Ctrl+R', keywords: [], scoped: false });
});

test('the palette offers running a health check, with no shortcut of its own', () => {
  const doctor = Keymap.commands().find((c) => c.action === 'helper.doctor');

  assert.deepEqual(doctor, { action: 'helper.doctor', label: 'Run health check', keys: '', keywords: [], scoped: false });
});

test('the palette offers showing unread conversations, with its shortcut', () => {
  const unread = Keymap.commands().find((c) => c.action === 'list.unread');

  assert.deepEqual(unread, { action: 'list.unread', label: 'Show unread conversations', keys: 'Ctrl+Shift+A', keywords: [], scoped: false });
  assert.strictEqual(Keymap.keyFor('list.unread'), 'Ctrl+Shift+A');
});

test('effectiveBindings reads a service\'s own merged bindings when it has them', () => {
  const merged = [{ action: 'chat.open', keys: ['Enter'], contexts: ['list'], label: 'Open chat' }];

  assert.strictEqual(Keymap.effectiveBindings({ effectiveBindings: merged }), merged);
});

test('effectiveBindings falls back to the defaults for a missing or too-old service', () => {
  assert.strictEqual(Keymap.effectiveBindings(null), Keymap.BINDINGS);
  assert.strictEqual(Keymap.effectiveBindings({}), Keymap.BINDINGS);
});
