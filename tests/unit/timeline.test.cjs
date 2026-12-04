// Tests for ui/lib/Timeline.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const Timeline = load('lib/Timeline.js');

// Fixed nowMs for consistent day labels: 2026-10-06 12:00:00
const nowMs = new Date(2026, 9, 6, 12, 0).getTime();

function msg(id, created, senderId, outgoing) {
  return { id, senderId, created, outgoing };
}

test('annotate empty list', () => {
  const result = Timeline.annotate([], false, nowMs);
  assert.deepEqual(result, []);
});

test('annotate single message shows day', () => {
  const msgs = [msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false)];
  const result = Timeline.annotate(msgs, false, nowMs);
  assert.strictEqual(result.length, 1);
  assert.strictEqual(result[0].showDay, true);
  assert.match(result[0].dayLabel, /Today/);
  assert.strictEqual(result[0].groupedWithOlder, false);
});

test('annotate single message never shows sender in direct chat', () => {
  const msgs = [msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false)];
  const result = Timeline.annotate(msgs, false, nowMs);
  assert.strictEqual(result[0].showSender, false);
});

test('annotate single message does not show sender for outgoing in group', () => {
  const msgs = [msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'me', true)];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showSender, false);
});

test('annotate single incoming message shows sender in group', () => {
  const msgs = [msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false)];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showSender, true);
});

test('annotate day separator when dates differ', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 5, 10, 0).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, false, nowMs);
  assert.strictEqual(result[0].showDay, true);
  assert.match(result[0].dayLabel, /Today/);
  assert.strictEqual(result[1].showDay, true);
  assert.match(result[1].dayLabel, /Yesterday/);
});

test('annotate newer message in group shows sender when older has different sender', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 50).getTime(), 'bob', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showSender, true);
});

test('annotate newer message in group does not show sender when older has same sender', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 50).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showSender, false);
});

test('annotate newer message in group shows sender when older is outgoing', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 50).getTime(), 'alice', true)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showSender, true);
});

test('annotate never groups two messages that both carry an empty sender id', () => {
  // A connector bug could still send an empty sender id (see
  // normalize.go on the Telegram side); two such messages must never
  // read as the same author, or one sender's message could merge into
  // another's bubble group and lose its own header.
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), '', false),
    msg('m1', new Date(2026, 9, 6, 9, 57).getTime(), '', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].groupedWithOlder, false);
  assert.strictEqual(result[0].showSender, true);
});

test('annotate groups two of the user\'s own consecutive outgoing messages even with an empty sender id', () => {
  // Commands.Send stores an outgoing message with no SenderID (see
  // backend/internal/app/messages.go), so the empty-id rule above must
  // not apply to the user's own messages: two of them are always the
  // same author.
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), '', true),
    msg('m1', new Date(2026, 9, 6, 9, 57).getTime(), '', true)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].groupedWithOlder, true);
});

test('annotate messages grouped when same sender within 5 minutes', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 57).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].groupedWithOlder, true);
});

test('annotate messages not grouped when same sender but > 5 minutes apart', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 54).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].groupedWithOlder, false);
});

test('annotate messages not grouped when different senders', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 57).getTime(), 'bob', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].groupedWithOlder, false);
});

test('annotate messages not grouped when different outgoing status', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 57).getTime(), 'alice', true)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].groupedWithOlder, false);
});

test('annotate messages not grouped on day boundary', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 0, 1).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 5, 23, 59).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showDay, true);
  assert.strictEqual(result[0].groupedWithOlder, false);
});

test('annotate shows sender when day boundary crossed', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 0, 1).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 5, 23, 59).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  assert.strictEqual(result[0].showSender, true);
});

test('annotate 5 minute boundary exactly', () => {
  const now = new Date(2026, 9, 6, 10, 0, 0);
  const fiveMinBefore = new Date(2026, 9, 6, 9, 55, 0);
  const msgs = [
    msg('m2', now.getTime(), 'alice', false),
    msg('m1', fiveMinBefore.getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  // Exactly at 5 minutes should NOT be grouped (< 5 min, not <= 5 min)
  assert.strictEqual(result[0].groupedWithOlder, false, 'at exactly 5 min boundary');
});

test('annotate 4:59 within 5 minute boundary', () => {
  const now = new Date(2026, 9, 6, 10, 0);
  const almostFiveBefore = new Date(2026, 9, 6, 9, 55, 1);
  const msgs = [
    msg('m2', now.getTime(), 'alice', false),
    msg('m1', almostFiveBefore.getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, true, nowMs);
  // 4 min 59 sec is less than 5 min, should be grouped
  assert.strictEqual(result[0].groupedWithOlder, true);
});

test('annotate never shows sender in direct chat regardless of time', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 50).getTime(), 'bob', false)
  ];
  const result = Timeline.annotate(msgs, false, nowMs);
  assert.strictEqual(result[0].showSender, false);
  assert.strictEqual(result[1].showSender, false);
});

test('annotate day label empty when no day change', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 50).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, false, nowMs);
  assert.strictEqual(result[0].dayLabel, '');
  assert.match(result[1].dayLabel, /Today/);
});

test('annotateAt equals annotate for every index in a complex list', () => {
  const msgs = [
    msg('m4', new Date(2026, 9, 6, 14, 0).getTime(), 'alice', false),
    msg('m3', new Date(2026, 9, 6, 13, 55).getTime(), 'alice', false),
    msg('m2', new Date(2026, 9, 5, 20, 0).getTime(), 'bob', true),
    msg('m1', new Date(2026, 9, 5, 10, 0).getTime(), 'bob', true)
  ];

  const annotated = Timeline.annotate(msgs, true, nowMs);

  for (let i = 0; i < msgs.length; i++) {
    const single = Timeline.annotateAt(msgs, i, true, nowMs);
    assert.deepEqual(single, annotated[i], `Mismatch at index ${i}`);
  }
});

test('annotateAt first message has no older neighbour', () => {
  const msgs = [
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 6, 9, 50).getTime(), 'alice', false)
  ];
  const result = Timeline.annotateAt(msgs, 0, true, nowMs);
  assert.strictEqual(result.groupedWithOlder, false);
});

test('annotateAt incoming message shows sender in group when it is the first', () => {
  const msgs = [
    msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false)
  ];
  const result = Timeline.annotateAt(msgs, 0, true, nowMs);
  assert.strictEqual(result.showSender, true);
});

test('annotateAt outgoing message never shows sender in group', () => {
  const msgs = [
    msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', true)
  ];
  const result = Timeline.annotateAt(msgs, 0, true, nowMs);
  assert.strictEqual(result.showSender, false);
});

test('annotate multi-day conversation with day separators', () => {
  const msgs = [
    msg('m5', new Date(2026, 9, 7, 10, 0).getTime(), 'alice', false),
    msg('m4', new Date(2026, 9, 7, 9, 0).getTime(), 'alice', false),
    msg('m3', new Date(2026, 9, 6, 20, 0).getTime(), 'alice', false),
    msg('m2', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false),
    msg('m1', new Date(2026, 9, 5, 10, 0).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, false, nowMs);

  // Index 0 (2026-10-07): differs from index 1 (2026-10-07)? No, so no separator
  assert.strictEqual(result[0].showDay, false);
  // Index 1 (2026-10-07): differs from index 2 (2026-10-06)? Yes, show separator
  assert.strictEqual(result[1].showDay, true);
  // Index 2 (2026-10-06): differs from index 3 (2026-10-06)? No, so no separator
  assert.strictEqual(result[2].showDay, false);
  // Index 3 (2026-10-06): differs from index 4 (2026-10-05)? Yes, show separator
  assert.strictEqual(result[3].showDay, true);
  // Index 4 (2026-10-05): is oldest (last index), show separator
  assert.strictEqual(result[4].showDay, true);
});

test('annotate respects different senders in direct chat labels', () => {
  const msgs = [
    msg('m1', new Date(2026, 9, 6, 10, 0).getTime(), 'alice', false)
  ];
  const result = Timeline.annotate(msgs, false, nowMs);
  // Direct chat: never show sender label regardless
  assert.strictEqual(result[0].showSender, false);
});

test('insertIndex places a message by time in a newest-first list', () => {
  const newestFirst = [{ created: 30 }, { created: 20 }, { created: 10 }];

  assert.strictEqual(Timeline.insertIndex(newestFirst, { created: 40 }), 0);
  assert.strictEqual(Timeline.insertIndex(newestFirst, { created: 25 }), 1);
  assert.strictEqual(Timeline.insertIndex(newestFirst, { created: 20 }), 1);
  assert.strictEqual(Timeline.insertIndex(newestFirst, { created: 5 }), 3);
  assert.strictEqual(Timeline.insertIndex([], { created: 5 }), 0);
});

test('row keeps media as a string, so every model row has the same shape', () => {
  const link = { kind: 'link', url: 'https://x.io', title: 'X' };

  assert.strictEqual(Timeline.row({ id: 'a', media: link }).media, JSON.stringify(link));
  assert.strictEqual(Timeline.row({ id: 'b' }).media, '');
  assert.strictEqual(Timeline.row({ id: 'c', media: link }).id, 'c');
});

test('readJsonField reads a string field as JSON, an object field as-is, and falls back when absent', () => {
  assert.deepEqual(Timeline.readJsonField({ media: '{"kind":"link"}' }, 'media', null), { kind: 'link' });
  assert.deepEqual(Timeline.readJsonField({ media: { kind: 'photo' } }, 'media', null), { kind: 'photo' });
  assert.strictEqual(Timeline.readJsonField({ media: '' }, 'media', null), null);
  assert.deepEqual(Timeline.readJsonField({}, 'reactions', []), []);
});

test('media reads a row\'s media back, or null', () => {
  assert.deepEqual(Timeline.media({ media: '{"kind":"link"}' }), { kind: 'link' });
  assert.strictEqual(Timeline.media({ media: '' }), null);
  assert.deepEqual(Timeline.media({ media: { kind: 'photo' } }), { kind: 'photo' });
});

test('row keeps a downloaded media path, and starts without one', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaPath, '');
  assert.strictEqual(Timeline.row({ id: 'a', mediaPath: '/m/a.jpg' }).mediaPath, '/m/a.jpg');
});

test('row keeps the in-window play copy a play fetch produced, and starts without one', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaPlayPath, '');
  assert.strictEqual(Timeline.row({ id: 'a', mediaPlayPath: '/m/a-play.mp4' }).mediaPlayPath, '/m/a-play.mp4');
});

test('row\'s mediaPlayable is always just whether mediaPlayPath is set, never a separate verdict', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaPlayable, false);
  assert.strictEqual(Timeline.row({ id: 'a', mediaPlayPath: '' }).mediaPlayable, false);
  assert.strictEqual(Timeline.row({ id: 'a', mediaPlayPath: '/m/a-play.mp4' }).mediaPlayable, true);
});

test('row keeps whether a play fetch has actually answered, and starts false', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaPlayKnown, false);
  assert.strictEqual(Timeline.row({ id: 'a', mediaPlayKnown: true }).mediaPlayKnown, true);
});

test('row keeps whether a play fetch is in flight, and starts false', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaPreparing, false);
  assert.strictEqual(Timeline.row({ id: 'a', mediaPreparing: true }).mediaPreparing, true);
});

test('row keeps the helper\'s own risky verdict, and starts not risky', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaRisky, false);
  assert.strictEqual(Timeline.row({ id: 'a', mediaRisky: true }).mediaRisky, true);
});

test('row keeps whether a media fetch failed, and starts not failed', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaFailed, false);
  assert.strictEqual(Timeline.row({ id: 'a', mediaFailed: true }).mediaFailed, true);
});

test('row keeps a failed fetch\'s safe reason category, and starts without one', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mediaFailedReason, '');
  assert.strictEqual(Timeline.row({ id: 'a', mediaFailedReason: 'decrypt' }).mediaFailedReason, 'decrypt');
});

test('row keeps replyTo as a string, so every model row has the same shape', () => {
  const reply = { remoteId: '1', senderName: 'Alex', text: 'original' };

  assert.strictEqual(Timeline.row({ id: 'a', replyTo: reply }).replyTo, JSON.stringify(reply));
  assert.strictEqual(Timeline.row({ id: 'b' }).replyTo, '');
});

test('replyTo reads a row\'s quoted message back, or null', () => {
  assert.deepEqual(Timeline.replyTo({ replyTo: '{"remoteId":"1"}' }), { remoteId: '1' });
  assert.strictEqual(Timeline.replyTo({ replyTo: '' }), null);
  assert.deepEqual(Timeline.replyTo({ replyTo: { remoteId: '2' } }), { remoteId: '2' });
});

test('row keeps reactions as a string, so updating them later does not silently drop them', () => {
  const reactions = [{ emoji: '👍', count: 1, mine: true }];

  assert.strictEqual(Timeline.row({ id: 'a' }).reactions, '[]');
  assert.strictEqual(Timeline.row({ id: 'a', reactions }).reactions, JSON.stringify(reactions));
});

test('reactions reads a row\'s reaction chips back, or an empty list', () => {
  assert.deepEqual(Timeline.reactions({ reactions: '[{"emoji":"👍","count":1,"mine":true}]' }), [{ emoji: '👍', count: 1, mine: true }]);
  assert.deepEqual(Timeline.reactions({ reactions: '' }), []);
  assert.deepEqual(Timeline.reactions({ reactions: [{ emoji: '❤️', count: 2, mine: false }] }), [{ emoji: '❤️', count: 2, mine: false }]);
  assert.deepEqual(Timeline.reactions({}), []);
});

test('row keeps mentions as a string, so updating them later does not silently drop them', () => {
  const mentions = [{ userId: 'u1', name: 'Nadia', offset: 3, length: 6 }];

  assert.strictEqual(Timeline.row({ id: 'a' }).mentions, '[]');
  assert.strictEqual(Timeline.row({ id: 'a', mentions }).mentions, JSON.stringify(mentions));
});

test('row keeps mentionsMe as a plain boolean, defaulting to false', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).mentionsMe, false);
  assert.strictEqual(Timeline.row({ id: 'a', mentionsMe: true }).mentionsMe, true);
});

test('mentions reads a row\'s @-mention tokens back, or an empty list', () => {
  const mentions = [{ userId: 'u1', name: 'Nadia', offset: 3, length: 6 }];
  assert.deepEqual(Timeline.mentions({ mentions: JSON.stringify(mentions) }), mentions);
  assert.deepEqual(Timeline.mentions({ mentions: '' }), []);
  assert.deepEqual(Timeline.mentions({ mentions }), mentions);
  assert.deepEqual(Timeline.mentions({}), []);
});

test('row keeps formatting as a string, so updating it later does not silently drop it', () => {
  const formatting = [{ kind: 'link', start: 0, end: 4, url: 'https://x.io' }];

  assert.strictEqual(Timeline.row({ id: 'a' }).formatting, '[]');
  assert.strictEqual(Timeline.row({ id: 'a', formatting }).formatting, JSON.stringify(formatting));
});

test('formatting reads a row\'s rich-text spans back, or an empty list', () => {
  const formatting = [{ kind: 'bold', start: 0, end: 4 }];
  assert.deepEqual(Timeline.formatting({ formatting: JSON.stringify(formatting) }), formatting);
  assert.deepEqual(Timeline.formatting({ formatting: '' }), []);
  assert.deepEqual(Timeline.formatting({ formatting }), formatting);
  assert.deepEqual(Timeline.formatting({}), []);
});

test('row keeps retryAt, defaulting to 0 while no automatic retry is scheduled', () => {
  assert.strictEqual(Timeline.row({ id: 'a' }).retryAt, 0);
  assert.strictEqual(Timeline.row({ id: 'a', retryAt: 1234 }).retryAt, 1234);
});

test('mediaJustRetired is true the first time an outgoing photo reaches sent', () => {
  const oldRow = { status: 'pending' };
  const update = { outgoing: true, media: { kind: 'photo' }, status: 'sent' };
  assert.strictEqual(Timeline.mediaJustRetired(oldRow, update), true);
});

test('mediaJustRetired is true moving straight from pending to read', () => {
  const oldRow = { status: 'pending' };
  const update = { outgoing: true, media: { kind: 'file' }, status: 'read' };
  assert.strictEqual(Timeline.mediaJustRetired(oldRow, update), true);
});

test('mediaJustRetired is false once already confirmed, such as a later read receipt', () => {
  const oldRow = { status: 'sent' };
  const update = { outgoing: true, media: { kind: 'photo' }, status: 'delivered' };
  assert.strictEqual(Timeline.mediaJustRetired(oldRow, update), false);
});

test('mediaJustRetired is false for a message with no media', () => {
  const oldRow = { status: 'pending' };
  const update = { outgoing: true, status: 'sent' };
  assert.strictEqual(Timeline.mediaJustRetired(oldRow, update), false);
});

test('mediaJustRetired is false for an incoming message', () => {
  const oldRow = { status: 'received' };
  const update = { outgoing: false, media: { kind: 'photo' }, status: 'received' };
  assert.strictEqual(Timeline.mediaJustRetired(oldRow, update), false);
});

test('mediaJustRetired is false for an unrelated update, such as a reaction, that leaves status alone', () => {
  const oldRow = { status: 'sent' };
  const update = { outgoing: true, media: { kind: 'photo' }, status: 'sent' };
  assert.strictEqual(Timeline.mediaJustRetired(oldRow, update), false);
});

test('mediaIdentityChanged is true when an edit changes the media kind, such as a voice note edited into a photo', () => {
  const oldRow = { media: JSON.stringify({ kind: 'voice', fileName: 'note.ogg', duration: 5 }) };
  const update = { media: { kind: 'photo', fileName: 'note.ogg', width: 800, height: 600 } };
  assert.strictEqual(Timeline.mediaIdentityChanged(oldRow, update), true);
});

test('mediaIdentityChanged is true when the same kind points at different bytes', () => {
  const oldRow = { media: JSON.stringify({ kind: 'photo', fileName: 'a.jpg', width: 100, height: 100, size: 1000 }) };
  const update = { media: { kind: 'photo', fileName: 'b.jpg', width: 400, height: 400, size: 9000 } };
  assert.strictEqual(Timeline.mediaIdentityChanged(oldRow, update), true);
});

test('mediaIdentityChanged is false for a caption-only edit that leaves the same media alone', () => {
  const sameMedia = { kind: 'photo', fileName: 'a.jpg', width: 100, height: 100, size: 1000 };
  const oldRow = { media: JSON.stringify(sameMedia) };
  const update = { text: 'new caption', media: { ...sameMedia } };
  assert.strictEqual(Timeline.mediaIdentityChanged(oldRow, update), false);
});

test('mediaIdentityChanged is false for an unrelated update with no media at all', () => {
  const oldRow = { media: '' };
  const update = { text: 'hello' };
  assert.strictEqual(Timeline.mediaIdentityChanged(oldRow, update), false);
});

test('mediaIdentityChanged is true when media is added where there was none, or removed entirely', () => {
  const oldRow = { media: '' };
  assert.strictEqual(Timeline.mediaIdentityChanged(oldRow, { media: { kind: 'photo', fileName: 'a.jpg' } }), true);

  const withMedia = { media: JSON.stringify({ kind: 'photo', fileName: 'a.jpg' }) };
  assert.strictEqual(Timeline.mediaIdentityChanged(withMedia, { media: null }), true);
});

test('mediaIdentityChanged is false for a poll update that only changes tallies, never media.kind', () => {
  const oldRow = { media: JSON.stringify({ kind: 'poll', poll: { question: 'q', options: [] } }) };
  const update = { media: { kind: 'poll', poll: { question: 'q', options: [{ id: 'o1', votes: 3 }] } } };
  assert.strictEqual(Timeline.mediaIdentityChanged(oldRow, update), false);
});

// mediaSignature and mediaSignaturesMatch: what MediaController's own
// downloadMedia compares before and after a media.fetch round trip, so
// a stale answer for a message whose media changed underneath it
// (an edit swapping kind, or the same kind's own bytes) is never
// mistaken for the one it was fetched for.
test('mediaSignature is null for no media', () => {
  assert.strictEqual(Timeline.mediaSignature(null), null);
});

test('mediaSignature carries every MEDIA_IDENTITY_KEYS field, defaulting a missing one to null', () => {
  assert.deepEqual(Timeline.mediaSignature({ kind: 'photo', fileName: 'a.jpg', width: 100 }), {
    kind: 'photo', fileName: 'a.jpg', size: null, width: 100, height: null, duration: null, thumb: null, url: null
  });
});

test('mediaSignaturesMatch is true for two nulls, and false when only one is null', () => {
  assert.strictEqual(Timeline.mediaSignaturesMatch(null, null), true);
  assert.strictEqual(Timeline.mediaSignaturesMatch(null, Timeline.mediaSignature({ kind: 'photo' })), false);
  assert.strictEqual(Timeline.mediaSignaturesMatch(Timeline.mediaSignature({ kind: 'photo' }), null), false);
});

test('mediaSignaturesMatch is true for the same attachment, false for a different kind or different bytes', () => {
  const photo = { kind: 'photo', fileName: 'a.jpg', width: 100, height: 100 };
  assert.strictEqual(Timeline.mediaSignaturesMatch(Timeline.mediaSignature(photo), Timeline.mediaSignature({ ...photo })), true);

  const voice = { kind: 'voice', fileName: 'a.jpg', duration: 3 };
  assert.strictEqual(Timeline.mediaSignaturesMatch(Timeline.mediaSignature(photo), Timeline.mediaSignature(voice)), false);

  const differentBytes = { ...photo, fileName: 'b.jpg' };
  assert.strictEqual(Timeline.mediaSignaturesMatch(Timeline.mediaSignature(photo), Timeline.mediaSignature(differentBytes)), false);
});

// windowNewest: capping how many loaded rows the shell keeps.

test('windowNewest leaves a list at or under the cap alone', () => {
  const rows = [{ id: 'a' }, { id: 'b' }];
  assert.strictEqual(Timeline.windowNewest(rows, 2), rows);
  assert.strictEqual(Timeline.windowNewest(rows, 5), rows);
});

// windowNewest's cap is absolute: an earlier version took a protectId
// and let it grow the window past cap without bound, which a flood
// could ride forever since the highlighted message it names never
// moves on its own (see docs/decisions.md). There is no longer
// anything for a caller to pass that would do that - the regression
// this guards is covered end to end by applyUpsert's own flood test
// below, with a fixed protectId, since that is the real shape the
// vulnerability took: one upsert call per live message, not a single
// windowNewest call on an already-built list.
test('windowNewest drops the oldest rows, at the back of a newest-first list, past the cap', () => {
  const rows = [{ id: 'a' }, { id: 'b' }, { id: 'c' }, { id: 'd' }];
  const result = Timeline.windowNewest(rows, 2);
  assert.deepEqual(result.map((r) => r.id), ['a', 'b']);
});

// windowNewest also evicts past a byte budget, on top of the row cap,
// so a handful of large messages can't hold open far more memory than
// the same count of ordinary ones.

test('windowNewest drops rows once their cumulative bytes pass maxBytes, even under the row cap', () => {
  const rows = [{ id: 'a', bytes: 10 }, { id: 'b', bytes: 10 }, { id: 'c', bytes: 10 }];
  const result = Timeline.windowNewest(rows, 100, 15);
  assert.deepEqual(result.map((r) => r.id), ['a']);
});

test('windowNewest always keeps at least one row, even one that alone exceeds maxBytes', () => {
  const rows = [{ id: 'a', bytes: 1000 }, { id: 'b', bytes: 10 }];
  const result = Timeline.windowNewest(rows, 100, 15);
  assert.deepEqual(result.map((r) => r.id), ['a']);
});

test('windowNewest ignores maxBytes when it is left out', () => {
  const rows = [{ id: 'a', bytes: 1000 }, { id: 'b', bytes: 1000 }];
  assert.strictEqual(Timeline.windowNewest(rows, 100), rows);
});

// totalBytes: the cumulative size windowNewest and atCapacity budget
// against.

test('totalBytes sums every row\'s own bytes', () => {
  const order = [{ id: 'a', bytes: 10 }, { id: 'b', bytes: 5 }, { id: 'c' }];
  assert.strictEqual(Timeline.totalBytes(order), 15);
});

test('totalBytes is zero for an empty order', () => {
  assert.strictEqual(Timeline.totalBytes([]), 0);
});

// atCapacity: whether the loaded window has room for an older page
// without discarding it right back out. A security finding found
// MessageTimeline re-opening hasMore on every eviction even while the
// window was pinned here, so each live message cost loadOlder a
// fetch it could only throw away (see docs/decisions.md).

test('atCapacity is false well under either cap', () => {
  assert.strictEqual(Timeline.atCapacity(10, 100, 2000, 1000), false);
});

test('atCapacity is true once the row count reaches the cap', () => {
  assert.strictEqual(Timeline.atCapacity(2000, 0, 2000, 1000), true);
});

test('atCapacity is true once the row count is past the cap', () => {
  assert.strictEqual(Timeline.atCapacity(2001, 0, 2000, 1000), true);
});

test('atCapacity is true once cumulative bytes reach maxBytes', () => {
  assert.strictEqual(Timeline.atCapacity(1, 1000, 2000, 1000), true);
});

test('atCapacity ignores maxBytes when it is left out', () => {
  assert.strictEqual(Timeline.atCapacity(1, 1_000_000_000, 2000, undefined), false);
});

// messageBytes: the size windowNewest and applyUpsert budget against.
// It counts every string field row() stores, not just text and media,
// since each one is sender-controlled and takes up real memory in the
// loaded window.

test('messageBytes counts a message\'s own text length on top of row()\'s fixed overhead', () => {
  const base = Timeline.messageBytes({ text: '' });
  assert.strictEqual(Timeline.messageBytes({ text: 'hello' }), base + 5);
});

test('messageBytes adds the media object\'s JSON length, including an inline thumb', () => {
  const withoutThumb = Timeline.messageBytes({ text: '', media: { kind: 'photo' } });
  const withThumb = Timeline.messageBytes({ text: '', media: { kind: 'photo', thumb: 'x'.repeat(1000) } });
  assert.ok(withThumb > withoutThumb + 900, `expected the thumb to dominate the size: ${withThumb} vs ${withoutThumb}`);
});

test('messageBytes is just row()\'s own fixed overhead for a message with nothing else set', () => {
  // row() always writes reactions, mentions and formatting as "[]"
  // when a message carries none; this is that floor, not zero.
  assert.strictEqual(Timeline.messageBytes({ text: '' }), Timeline.rowBytes(Timeline.row({ text: '' })));
  assert.ok(Timeline.messageBytes({ text: '' }) > 0);
});

test('messageBytes counts a reply-to quote\'s own JSON', () => {
  const base = Timeline.messageBytes({ text: '' });
  const withReply = Timeline.messageBytes({ text: '', replyTo: { id: 'm1', text: 'quoted', senderName: 'Alex' } });
  assert.ok(withReply > base + 20, `expected the reply quote to add real bytes: ${withReply} vs ${base}`);
});

test('messageBytes counts mentions and rich-text formatting spans', () => {
  const base = Timeline.messageBytes({ text: '@alex hi' });
  const withExtras = Timeline.messageBytes({
    text: '@alex hi',
    mentions: [{ userId: 'alex', start: 0, end: 5 }],
    formatting: [{ start: 0, end: 5, kind: 'bold' }]
  });
  assert.ok(withExtras > base, `expected mentions and formatting to add bytes: ${withExtras} vs ${base}`);
});

test('messageBytes counts the sender\'s own name, a plain field row() passes through unchanged', () => {
  const base = Timeline.messageBytes({ text: 'hi', senderId: 's1', senderName: '' });
  const withName = Timeline.messageBytes({ text: 'hi', senderId: 's1', senderName: 'x'.repeat(200) });
  assert.strictEqual(withName, base + 200);
});

// rowBytes: the same count, taken directly from an already-built row,
// for a caller (MessageTimeline.qml's setters) that only has the
// ListModel row, never the original message, to measure.

test('rowBytes sums only the row\'s string fields, ignoring booleans and numbers', () => {
  const bytes = Timeline.rowBytes({ text: 'hi', mediaPlayable: true, retryAt: 123456789, mediaPath: '' });
  assert.strictEqual(bytes, 2);
});

// reindex: building an id -> position map from a newest-first list.

test('reindex maps every id to its position', () => {
  const order = [{ id: 'a' }, { id: 'b' }, { id: 'c' }];
  assert.deepEqual(Timeline.reindex(order), { a: 0, b: 1, c: 2 });
});

test('reindex of an empty list is an empty map', () => {
  assert.deepEqual(Timeline.reindex([]), {});
});

// mergeRow: the media-field carry-over logic upsert applies to an
// existing row, pulled out of MessageTimeline.qml so it can be tested
// directly and reused for a flood of updates.

test('mergeRow keeps a resolved mediaPath and verdicts across an unrelated update', () => {
  const oldRow = { status: 'sent', mediaPath: '/m/a.jpg', mediaPlayPath: '/m/a-play.mp4', mediaPlayable: true, mediaPlayKnown: true };
  const merged = Timeline.mergeRow(oldRow, { id: 'a', status: 'sent', text: 'edited' });
  assert.strictEqual(merged.mediaPath, '/m/a.jpg');
  assert.strictEqual(merged.mediaPlayPath, '/m/a-play.mp4');
  assert.strictEqual(merged.mediaPlayable, true);
  assert.strictEqual(merged.mediaPlayKnown, true);
  assert.strictEqual(merged.text, 'edited');
});

test('mergeRow drops a stale mediaPath the moment an outgoing photo is first confirmed sent', () => {
  const oldRow = { status: 'pending', mediaPath: '/m/outgoing/a.jpg' };
  const merged = Timeline.mergeRow(oldRow, { outgoing: true, media: { kind: 'photo' }, status: 'sent' });
  assert.strictEqual(merged.mediaPath, '');
});

test('mergeRow keeps media.fetch\'s verified dimensions across an unrelated update, the same way mediaPath is kept', () => {
  // The known residual gap docs/decisions.md described: once
  // MediaController.setMedia records media.fetch's own verified size,
  // the next message.updated echo (a reaction, a status change, a
  // caption edit) used to rebuild the whole media field from the
  // server's own echo - the sender's unverified claim - silently
  // losing verifiedWidth/verifiedHeight even though the attachment
  // itself never changed.
  const oldRow = {
    status: 'sent',
    media: JSON.stringify({ kind: 'photo', width: 400, height: 300, verifiedWidth: 390, verifiedHeight: 290 })
  };
  const merged = Timeline.mergeRow(oldRow, {
    id: 'a',
    status: 'sent',
    reactions: [{ emoji: '👍', senderId: 'bob' }],
    media: { kind: 'photo', width: 400, height: 300 }
  });

  assert.deepEqual(merged.media, { kind: 'photo', width: 400, height: 300, verifiedWidth: 390, verifiedHeight: 290 });
});

test('mergeRow clears verified dimensions together with mediaPath when the media identity changes', () => {
  const oldRow = {
    status: 'sent',
    mediaPath: '/m/a.jpg',
    media: JSON.stringify({ kind: 'photo', width: 400, height: 300, verifiedWidth: 390, verifiedHeight: 290 })
  };
  const merged = Timeline.mergeRow(oldRow, {
    id: 'a',
    status: 'sent',
    media: { kind: 'photo', width: 10, height: 10, fileName: 'different.jpg' }
  });

  assert.strictEqual(merged.mediaPath, '');
  assert.deepEqual(merged.media, { kind: 'photo', width: 10, height: 10, fileName: 'different.jpg' });
});

test('mergeRow leaves an update with no media field at all untouched', () => {
  const oldRow = { status: 'sent', text: 'hi' };
  const merged = Timeline.mergeRow(oldRow, { id: 'a', status: 'read', text: 'hi' });
  assert.strictEqual(merged.media, undefined);
});

// applyUpsert and applyRemove: the decisions MessageTimeline.upsert and
// .remove apply to the model - placement, the id index and which rows
// an annotation must be recomputed for - kept pure so a flood can be
// proven fast without any QML involved.

test('applyUpsert updates an existing row in place and marks it and its newer neighbour touched', () => {
  let order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  let index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'a', created: 10, text: 'edited' }, 100, '');
  assert.strictEqual(result.update, true);
  assert.strictEqual(result.at, 1);
  assert.deepEqual(result.touched.slice().sort(), [0, 1]);
  assert.strictEqual(result.evicted, 0);
});

// An edit's own update branch used to never re-window at all: growing
// an already-loaded row's text or media could push the window past
// maxBytes with nothing ever evicted to bring it back under (see
// docs/decisions.md).

test('applyUpsert evicts older rows once an edit alone pushes cumulative bytes past maxBytes', () => {
  const order = [{ id: 'b', created: 20, bytes: 10 }, { id: 'a', created: 10, bytes: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'b', created: 20, text: 'x'.repeat(50) }, 100, '', 20);
  assert.strictEqual(result.update, true);
  assert.strictEqual(result.evicted, 1);
  assert.deepEqual(result.order.map((r) => r.id), ['b']);
});

test('applyUpsert never evicts the row an edit just grew, even when it alone busts the budget', () => {
  // The edited row is the newest here, so a window that evicted it to
  // make room for its own growth would show nothing at all.
  const order = [{ id: 'a', created: 10, bytes: 5 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'a', created: 10, text: 'x'.repeat(50) }, 100, '', 20);
  assert.strictEqual(result.update, true);
  assert.deepEqual(result.order.map((r) => r.id), ['a']);
});

test('applyUpsert reports the protected id evicted when an edit elsewhere pushes it out', () => {
  const order = [{ id: 'b', created: 20, bytes: 10 }, { id: 'a', created: 10, bytes: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'b', created: 20, text: 'x'.repeat(50) }, 100, 'a', 20);
  assert.strictEqual(result.evicted, 1);
  assert.strictEqual(result.protectIdEvicted, true);
});

test('applyUpsert inserts a brand new message by time and marks the insertion point and its newer neighbour touched', () => {
  const order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'c', created: 30 }, 100, '');
  assert.strictEqual(result.update, false);
  assert.strictEqual(result.at, 0);
  assert.deepEqual(result.order.map((r) => r.id), ['c', 'b', 'a']);
  assert.deepEqual(result.index, { c: 0, b: 1, a: 2 });
  assert.deepEqual(result.touched, [0]);
  assert.strictEqual(result.evicted, 0);
});

test('applyUpsert evicts the oldest row once a new one pushes past the cap, and marks the new oldest touched too', () => {
  const order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'c', created: 30 }, 2, '');
  assert.strictEqual(result.evicted, 1);
  assert.deepEqual(result.order.map((r) => r.id), ['c', 'b']);
  assert.deepEqual(result.index, { c: 0, b: 1 });
  assert.ok(result.touched.includes(1), 'expected the new oldest row to be marked touched: ' + JSON.stringify(result.touched));
});

test('applyUpsert evicts the protected id too, once the cap is reached, and reports it', () => {
  // An earlier version let protectId (the highlighted message) grow the
  // window past cap instead of ever evicting it - exactly the
  // unbounded growth a message flood could exploit, since the
  // highlight never moves on its own as new messages arrive (see
  // docs/decisions.md). The cap must hold regardless of protectId.
  const order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'c', created: 30 }, 2, 'a');
  assert.strictEqual(result.evicted, 1);
  assert.strictEqual(result.protectIdEvicted, true);
  assert.deepEqual(result.order.map((r) => r.id), ['c', 'b']);
});

test('applyUpsert reports protectIdEvicted false while the protected id is still loaded', () => {
  const order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'c', created: 30 }, 2, 'b');
  assert.strictEqual(result.evicted, 1);
  assert.strictEqual(result.protectIdEvicted, false);
});

test('applyUpsert reports protectIdEvicted false when nothing is protected', () => {
  const order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'c', created: 30 }, 2, '');
  assert.strictEqual(result.evicted, 1);
  assert.strictEqual(result.protectIdEvicted, false);
});

test('applyUpsert evicts the oldest row once a new one pushes cumulative bytes past maxBytes, with the row cap left generous', () => {
  const order = [{ id: 'b', created: 20, bytes: 10 }, { id: 'a', created: 10, bytes: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'c', created: 30, text: 'x'.repeat(15) }, 100, '', 20);
  assert.strictEqual(result.evicted, 2);
  assert.deepEqual(result.order.map((r) => r.id), ['c']);
});

test('applyUpsert does not insert or touch anything when the new message is itself the one evicted from a full window', () => {
  // An old message inserted into an already-full window can land past
  // the cap and be evicted in the same step; at and touched must never
  // point past the returned, already-trimmed order.
  const order = [{ id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'z', created: 1 }, 2, '');
  assert.strictEqual(result.inserted, false);
  assert.strictEqual(result.at, -1);
  assert.deepEqual(result.touched, []);
  assert.strictEqual(result.evicted, 0);
  assert.deepEqual(result.order.map((r) => r.id), ['b', 'a']);
  assert.deepEqual(result.index, { b: 0, a: 1 });
});

test('applyUpsert evicts an existing row too when an unloaded insert pushes cumulative bytes past budget before its own cut point', () => {
  // The new message does not survive (it is older than everything and
  // the window is already at its byte ceiling), but inserting it still
  // shifts the cumulative-bytes count for every row after it, which can
  // itself now cross the budget earlier than before. That existing row
  // must still be evicted from the model, not left loaded with nothing
  // in _order pointing at it.
  const order = [{ id: 'b', created: 20, bytes: 5 }, { id: 'a', created: 10, bytes: 5 }, { id: 'c', created: 0, bytes: 5 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyUpsert(order, index, { id: 'z', created: 5, text: 'x'.repeat(10) }, 100, '', 16);
  assert.strictEqual(result.inserted, false);
  assert.strictEqual(result.at, -1);
  assert.strictEqual(result.evicted, 1);
  assert.deepEqual(result.order.map((r) => r.id), ['b', 'a']);
  assert.deepEqual(result.touched, [1]);
});

// The security finding this guards directly: resizeLoaded's old
// minKeep protection let an edit grow the oldest loaded row past
// MAX_LOADED_BYTES and leave it there; the next insert of an even
// older message then landed past the already-oversized window,
// windowNewest cut at or before the grown row, and applyUpsert
// reported inserted=false/evicted=0 - so MessageTimeline.upsert
// removed nothing from the model even though the grown row (and the
// new one) had both fallen out of _order. Fixing resizeLoaded alone
// keeps _order within budget after the edit, so the following insert
// never sees an over-budget window to begin with.

test('an over-budget update followed by an older insert never leaves _order over budget or the new row silently stray', () => {
  const order = [{ id: 'b', created: 20, bytes: 5 }, { id: 'a', created: 10, bytes: 5 }];
  const index = Timeline.reindex(order);

  // Grow "a", the oldest loaded row, past the whole budget - the bug's
  // first step.
  const resized = Timeline.resizeLoaded(order, index, 'a', 1000, 100, 20);
  const total = resized.order.reduce((sum, r) => sum + (r.bytes || 0), 0);
  assert.ok(total <= 20, `_order held ${total} bytes after the resize, want <= 20`);

  // Insert a message older than everything still loaded - the bug's
  // second step.
  const result = Timeline.applyUpsert(resized.order, resized.index, { id: 'z', created: 1 }, 100, '', 20);
  const finalTotal = result.order.reduce((sum, r) => sum + (r.bytes || 0), 0);
  assert.ok(finalTotal <= 20, `_order held ${finalTotal} bytes after the insert, want <= 20`);

  // Whatever windowNewest decided to keep must be exactly what the
  // caller is told to reflect in the model: nothing dropped from
  // _order can be left loaded with no entry pointing at it.
  const keptIds = new Set(result.order.map((r) => r.id));
  if (result.inserted) assert.ok(keptIds.has('z'));
});

// Property test: a long, randomised mix of inserts, updates, resizes
// and append-older pages, driving a plain array standing in for
// messagesModel exactly the way MessageTimeline.qml's own upsert/
// _resizeBy/_appendOlder drive the real ListModel from applyUpsert,
// resizeLoaded and windowNewest's results. After every single step,
// the simulated model's ids must equal _order's ids, in the same
// order, and _order's total bytes must never exceed MAX_LOADED_BYTES.

// mulberry32 is a small, deterministic PRNG so a failure is
// reproducible without needing to print and replay a seed by hand.
function mulberry32(seed) {
  let a = seed;
  return function random() {
    a |= 0; a = (a + 0x6D2B79F5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// simulateUpsert mirrors MessageTimeline.upsert's own sequence of
// model edits, but against a plain array of ids instead of a real
// ListModel.
function simulateUpsert(model, order, index, message, cap, maxBytes) {
  const result = Timeline.applyUpsert(order, index, message, cap, '', maxBytes);
  if (result.update) {
    model[result.at] = message.id;
  } else if (result.inserted) {
    model.splice(result.at, 0, message.id);
  }
  if (result.evicted > 0) model.splice(result.order.length, result.evicted);
  return { order: result.order, index: result.index };
}

// simulateResize mirrors MessageTimeline._resizeBy.
function simulateResize(model, order, index, id, bytes, cap, maxBytes) {
  const result = Timeline.resizeLoaded(order, index, id, bytes, cap, maxBytes, '');
  if (result.evicted > 0) model.splice(result.order.length, result.evicted);
  return { order: result.order, index: result.index };
}

// simulateAppendOlder mirrors MessageTimeline._appendOlder: each page
// row is spliced into both the model and order at its time-ordered
// position, then the combined result is windowed down together.
function simulateAppendOlder(model, order, page, cap, maxBytes) {
  const shown = new Set(order.map((o) => o.id));
  const next = order.slice();
  for (const m of page) {
    if (shown.has(m.id)) continue;

    const at = Timeline.insertIndex(next, m);
    next.splice(at, 0, m);
    model.splice(at, 0, m.id);
    shown.add(m.id);
  }

  const windowed = Timeline.windowNewest(next, cap, maxBytes);
  const evicted = next.length - windowed.length;
  if (evicted > 0) model.splice(windowed.length, evicted);
  return windowed;
}

test('a random mix of insert, update, resize and append-older keeps the model and _order in lockstep, within budget', () => {
  const cap = 40;
  const maxBytes = 2000;
  const random = mulberry32(12345);

  let model = [];
  let order = [];
  let index = {};
  let nextId = 0;
  let nextCreated = 1_000_000;

  for (let step = 0; step < 3000; step++) {
    const pick = random();

    if (pick < 0.4 || order.length === 0) {
      // Insert a brand new message, newest so far.
      const id = `m${nextId++}`;
      const created = nextCreated++;
      const message = { id, created, text: 'x'.repeat(Math.floor(random() * 300)) };
      ({ order, index } = simulateUpsert(model, order, index, message, cap, maxBytes));
    } else if (pick < 0.7) {
      // Update an already-loaded row, growing or shrinking it.
      const target = order[Math.floor(random() * order.length)];
      const message = { id: target.id, created: target.created, text: 'x'.repeat(Math.floor(random() * 500)) };
      ({ order, index } = simulateUpsert(model, order, index, message, cap, maxBytes));
    } else if (pick < 0.85) {
      // Resize an already-loaded row outside a full upsert, such as a
      // reaction or a mediaPath change.
      const target = order[Math.floor(random() * order.length)];
      const bytes = Math.floor(random() * 500);
      ({ order, index } = simulateResize(model, order, index, target.id, bytes, cap, maxBytes));
    } else {
      // Load an older page, some of it possibly already loaded.
      const oldestCreated = order.length > 0 ? order[order.length - 1].created : nextCreated;
      const page = [];
      for (let i = 0; i < 5; i++) {
        const created = oldestCreated - 1 - i;
        page.push({ id: `m${nextId++}`, created, bytes: Math.floor(random() * 300) });
      }
      order = simulateAppendOlder(model, order, page, cap, maxBytes);
      index = Timeline.reindex(order);
    }

    assert.deepEqual(model, order.map((r) => r.id), `model drifted from _order after step ${step}`);
    const total = order.reduce((sum, r) => sum + (r.bytes || 0), 0);
    assert.ok(total <= maxBytes, `step ${step}: loaded bytes ${total} exceeded maxBytes ${maxBytes}`);
    assert.ok(order.length <= cap, `step ${step}: loaded rows ${order.length} exceeded cap ${cap}`);
  }
});

test('applyRemove drops a loaded row and marks its newer neighbour touched', () => {
  const order = [{ id: 'c', created: 30 }, { id: 'b', created: 20 }, { id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyRemove(order, index, 'b');
  assert.strictEqual(result.removed, true);
  assert.strictEqual(result.at, 1);
  assert.deepEqual(result.order.map((r) => r.id), ['c', 'a']);
  assert.deepEqual(result.touched, [0]);
});

test('applyRemove does nothing for an id that is not loaded', () => {
  const order = [{ id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyRemove(order, index, 'missing');
  assert.strictEqual(result.removed, false);
  assert.strictEqual(result.order, order);
  assert.deepEqual(result.touched, []);
});

test('applyRemove of the only loaded row touches nothing, since it had no newer neighbour', () => {
  const order = [{ id: 'a', created: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.applyRemove(order, index, 'a');
  assert.deepEqual(result.order, []);
  assert.deepEqual(result.touched, []);
});

// resizeLoaded: re-windowing after a loaded row's own bytes changed
// outside a full message upsert (a reaction, a media update, a
// mediaPath or verdict change). MessageTimeline.qml's setters call
// this directly, since they only ever touch one field at a time.

test('resizeLoaded evicts the oldest rows once a resize pushes cumulative bytes past maxBytes', () => {
  const order = [{ id: 'b', created: 20, bytes: 10 }, { id: 'a', created: 10, bytes: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.resizeLoaded(order, index, 'b', 50, 100, 20);
  assert.strictEqual(result.evicted, 1);
  assert.deepEqual(result.order.map((r) => r.id), ['b']);
});

test('resizeLoaded evicts the row whose own size just changed too, once it alone busts the budget and it is not the newest', () => {
  // The oldest-row-grows-without-eviction bug: resizeLoaded used to
  // protect the row that just changed by position, no matter how far
  // over budget it left the window. It now re-windows exactly like
  // any other insert - the row that grew can fall out with everything
  // older than it if it is not the newest row loaded.
  const order = [{ id: 'b', created: 20, bytes: 5 }, { id: 'a', created: 10, bytes: 5 }, { id: 'c', created: 5, bytes: 5 }];
  const index = Timeline.reindex(order);

  const result = Timeline.resizeLoaded(order, index, 'a', 1000, 100, 20);
  assert.strictEqual(result.evicted, 2);
  assert.deepEqual(result.order.map((r) => r.id), ['b']);
});

test('resizeLoaded never evicts the newest row, even when its own growth alone busts the budget', () => {
  const order = [{ id: 'b', created: 20, bytes: 5 }, { id: 'a', created: 10, bytes: 5 }];
  const index = Timeline.reindex(order);

  const result = Timeline.resizeLoaded(order, index, 'b', 1000, 100, 20);
  assert.strictEqual(result.evicted, 1);
  assert.deepEqual(result.order.map((r) => r.id), ['b']);
});

test('resizeLoaded does nothing for an id that is not loaded', () => {
  const order = [{ id: 'a', created: 10, bytes: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.resizeLoaded(order, index, 'missing', 1000, 100, 20);
  assert.strictEqual(result.evicted, 0);
  assert.strictEqual(result.order, order);
});

test('resizeLoaded reports the protected id evicted when it is the one pushed out', () => {
  const order = [{ id: 'b', created: 20, bytes: 10 }, { id: 'a', created: 10, bytes: 10 }];
  const index = Timeline.reindex(order);

  const result = Timeline.resizeLoaded(order, index, 'b', 50, 100, 20, 'a');
  assert.strictEqual(result.protectIdEvicted, true);
});

// The security finding this guards directly: many small rows, each
// later edited to grow well past its own starting size, must still
// keep the loaded window's total under MAX_LOADED_BYTES throughout,
// not just at the moment each one first arrives.

test('a flood of edits growing many loaded rows keeps the total under MAX_LOADED_BYTES', () => {
  let order = [];
  let index = {};

  for (let i = 0; i < 200; i++) {
    const result = Timeline.applyUpsert(order, index, { id: `m${i}`, created: i, text: 'x' }, 2000, '', Timeline.MAX_LOADED_BYTES);
    order = result.order;
    index = result.index;
  }

  for (let i = 0; i < 200; i++) {
    const result = Timeline.applyUpsert(order, index, { id: `m${i}`, created: i, text: 'x'.repeat(500_000) }, 2000, '', Timeline.MAX_LOADED_BYTES);
    order = result.order;
    index = result.index;

    const total = order.reduce((sum, row) => sum + (row.bytes || 0), 0);
    assert.ok(total <= Timeline.MAX_LOADED_BYTES, `row ${i}: loaded bytes ${total} exceeded the cap after its own edit`);
  }
});

// annotateForPair: the per-row half of annotate(), so a caller that
// only touched one or two rows need not walk every loaded message.

test('annotateForPair matches annotateAt for every row of a mixed list', () => {
  const msgs = [
    { id: 'm3', created: new Date(2026, 9, 6, 14, 0).getTime(), senderId: 'alice', outgoing: false },
    { id: 'm2', created: new Date(2026, 9, 6, 13, 55).getTime(), senderId: 'alice', outgoing: false },
    { id: 'm1', created: new Date(2026, 9, 5, 10, 0).getTime(), senderId: 'bob', outgoing: true }
  ];
  for (let i = 0; i < msgs.length; i++) {
    const viaPair = Timeline.annotateForPair(msgs[i], msgs[i + 1] ?? null, true, nowMs);
    const viaAt = Timeline.annotateAt(msgs, i, true, nowMs);
    assert.deepEqual(viaPair, viaAt, `mismatch at index ${i}`);
  }
});

// A flood of live messages must cost roughly the same per message
// however many have already arrived: MAX_LOADED_ROWS keeps the index
// rebuild applyUpsert does on every insert bounded by a small constant,
// not by how many of the 50,000 have already landed.

test('applyUpsert handles a flood of 50000 new messages within a generous time bound', () => {
  let order = [];
  let index = {};
  const start = Date.now();

  for (let i = 0; i < 50000; i++) {
    const result = Timeline.applyUpsert(order, index, { id: `m${i}`, created: i }, Timeline.MAX_LOADED_ROWS, '');
    order = result.order;
    index = result.index;
  }

  const elapsedMs = Date.now() - start;
  assert.ok(elapsedMs < 8000, `50000 upserts took ${elapsedMs}ms, want well under 8000ms`);
  assert.strictEqual(order.length, Timeline.MAX_LOADED_ROWS);
  assert.strictEqual(order[0].id, 'm49999');
  assert.strictEqual(order[order.length - 1].id, `m${50000 - Timeline.MAX_LOADED_ROWS}`);
  assert.strictEqual(Object.keys(index).length, Timeline.MAX_LOADED_ROWS);
  assert.strictEqual(index['m49999'], 0);
});

// Regression: a user's highlight sitting on the very first loaded
// message must not let a flood grow the timeline without bound. An
// earlier version passed that message's id as protectId on every
// upsert and let it keep the window open forever, since the id never
// changes on its own - this is the shape the real vulnerability took
// (one upsert per live message, every single one naming the same
// still-unmoved highlight), not a single oversized windowNewest call.
// 100,000 is 50x the cap, so a single leftover unbounded-growth path
// would both blow well past Timeline.MAX_LOADED_ROWS and take long
// enough to fail the time bound too.
test('applyUpsert caps a 100000-message flood even while every upsert protects the same, never-moving id', () => {
  let order = [];
  let index = {};
  const protectId = 'm0';
  const start = Date.now();

  for (let i = 0; i < 100000; i++) {
    const result = Timeline.applyUpsert(order, index, { id: `m${i}`, created: i }, Timeline.MAX_LOADED_ROWS, protectId);
    order = result.order;
    index = result.index;
    assert.ok(order.length <= Timeline.MAX_LOADED_ROWS, `order grew to ${order.length} rows at insert ${i}, want <= ${Timeline.MAX_LOADED_ROWS}`);
  }

  const elapsedMs = Date.now() - start;
  assert.ok(elapsedMs < 16000, `100000 upserts took ${elapsedMs}ms, want well under 16000ms`);
  assert.strictEqual(order.length, Timeline.MAX_LOADED_ROWS);
  assert.strictEqual(order[0].id, 'm99999');
  assert.strictEqual(Object.keys(index).length, Timeline.MAX_LOADED_ROWS);
  assert.strictEqual(index[protectId], undefined, 'the protected row should have fallen out of the index once the flood aged it past the cap');
});
