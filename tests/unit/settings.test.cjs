'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const Settings = load('lib/Settings.js');

const DEFAULT_SETTINGS = {
  notifications: true, notificationDetail: 'none', readReceipts: true,
  spellCheck: true, spellLanguage: 'auto',
  defaultNotificationSound: '', whatsappNotificationSound: '', telegramNotificationSound: '',
  signalNotificationSound: '',
};

test('withDefaults uses the manifest defaults when nothing was changed', () => {
  // Omarchy passes only the settings the user changed, so an untouched
  // widget sends {} and must not switch notifications off, or turn
  // incognito read receipts on.
  assert.deepEqual(Settings.withDefaults({}), DEFAULT_SETTINGS);
  assert.deepEqual(Settings.withDefaults(undefined), DEFAULT_SETTINGS);
});

test('withDefaults keeps the values the user changed', () => {
  const got = Settings.withDefaults({
    notifications: false, notificationDetail: 'Name only', readReceipts: false,
    spellCheck: false, spellLanguage: 'British English', unrelated: 'x',
    defaultNotificationSound: '/sounds/default.ogg', whatsappNotificationSound: 'none', telegramNotificationSound: '/sounds/telegram.ogg',
    signalNotificationSound: '/sounds/signal.ogg',
  });

  assert.deepEqual(got, {
    notifications: false, notificationDetail: 'nameOnly', readReceipts: false,
    spellCheck: false, spellLanguage: 'en_GB',
    defaultNotificationSound: '/sounds/default.ogg', whatsappNotificationSound: 'none', telegramNotificationSound: '/sounds/telegram.ogg',
    signalNotificationSound: '/sounds/signal.ogg',
  });
});

test('withDefaults falls back to "" for a notification sound setting that is not a string', () => {
  const got = Settings.withDefaults({ defaultNotificationSound: true, whatsappNotificationSound: 42, signalNotificationSound: 42 });

  assert.strictEqual(got.defaultNotificationSound, '');
  assert.strictEqual(got.whatsappNotificationSound, '');
  assert.strictEqual(got.telegramNotificationSound, '');
  assert.strictEqual(got.signalNotificationSound, '');
});

test('withDefaults falls back to the current readReceipts value, not the manifest default, when the caller passes one', () => {
  // Service.qml passes its own current value here so the palette's
  // "Toggle read receipts" command survives Omarchy re-forwarding the
  // bar widget's settings afterwards; see ui/Service.qml.
  assert.strictEqual(Settings.withDefaults({}, false).readReceipts, false);
  assert.strictEqual(Settings.withDefaults({}, true).readReceipts, true);
  // An explicit value from Omarchy itself still wins over that fallback.
  assert.strictEqual(Settings.withDefaults({ readReceipts: true }, false).readReceipts, true);
});

test('withDefaults translates every manifest label to the helper value', () => {
  assert.strictEqual(Settings.withDefaults({ notificationDetail: 'Name and message' }).notificationDetail, 'nameAndMessage');
  assert.strictEqual(Settings.withDefaults({ notificationDetail: 'Name only' }).notificationDetail, 'nameOnly');
  assert.strictEqual(Settings.withDefaults({ notificationDetail: 'Nothing' }).notificationDetail, 'none');
});

test('withDefaults passes through a helper value already in that form', () => {
  assert.strictEqual(Settings.withDefaults({ notificationDetail: 'none' }).notificationDetail, 'none');
});

test('withDefaults migrates the older notificationPreview boolean when no detail was sent', () => {
  assert.strictEqual(Settings.withDefaults({ notificationPreview: true }).notificationDetail, 'nameAndMessage');
  assert.strictEqual(Settings.withDefaults({ notificationPreview: false }).notificationDetail, 'nameOnly');
});

test('withDefaults prefers notificationDetail over notificationPreview when both are sent', () => {
  const got = Settings.withDefaults({ notificationPreview: false, notificationDetail: 'Nothing' });
  assert.strictEqual(got.notificationDetail, 'none');
});

test('withDefaults translates every manifest spellLanguage label to the helper value', () => {
  assert.strictEqual(Settings.withDefaults({ spellLanguage: 'Automatic' }).spellLanguage, 'auto');
  assert.strictEqual(Settings.withDefaults({ spellLanguage: 'British English' }).spellLanguage, 'en_GB');
  assert.strictEqual(Settings.withDefaults({ spellLanguage: 'American English' }).spellLanguage, 'en_US');
});

test('withDefaults passes through a spellLanguage helper value already in that form', () => {
  assert.strictEqual(Settings.withDefaults({ spellLanguage: 'en_GB' }).spellLanguage, 'en_GB');
});

test('withDefaults falls back to the manifest default for an unknown spellLanguage', () => {
  assert.strictEqual(Settings.withDefaults({ spellLanguage: 'Klingon' }).spellLanguage, 'auto');
});

test('withDefaults falls back to the manifest default for an inherited object name, never returning a function', () => {
  // DETAIL_LABELS and LANGUAGE_LABELS are plain objects, so a value such
  // as "toString" or "constructor" names something every object
  // inherits rather than a key of its own; a lookup that does not tell
  // the two apart would send that inherited function to the helper.
  const detail = Settings.withDefaults({ notificationDetail: 'toString' }).notificationDetail;
  assert.strictEqual(typeof detail, 'string');
  assert.strictEqual(detail, 'none');

  const language = Settings.withDefaults({ spellLanguage: 'constructor' }).spellLanguage;
  assert.strictEqual(typeof language, 'string');
  assert.strictEqual(language, 'auto');
});

test('reopenAfterRestart defaults to true when nothing was changed', () => {
  assert.strictEqual(Settings.reopenAfterRestart({}), true);
  assert.strictEqual(Settings.reopenAfterRestart(undefined), true);
});

test('reopenAfterRestart keeps the value the user changed', () => {
  assert.strictEqual(Settings.reopenAfterRestart({ reopenAfterRestart: false }), false);
  assert.strictEqual(Settings.reopenAfterRestart({ reopenAfterRestart: true }), true);
});

test('reopenAfterRestart is never one of withDefaults own fields, since it never reaches settings.apply', () => {
  const merged = Settings.withDefaults({ reopenAfterRestart: false });
  assert.strictEqual('reopenAfterRestart' in merged, false);
});
