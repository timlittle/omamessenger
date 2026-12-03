// Tests for ui/lib/ConversationCap.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load } = require('./load.cjs');

const ConversationCap = load('lib/ConversationCap.js');

function conversation(id, overrides) {
  return Object.assign({ id, pinned: false, unread: 0 }, overrides);
}

test('capConversations keeps a page already at or under the cap unchanged', () => {
  const page = [conversation('a'), conversation('b')];

  assert.deepEqual(ConversationCap.capConversations(page, 5), page);
  assert.deepEqual(ConversationCap.capConversations(page, 2), page);
});

test('capConversations drops the oldest plain conversations first', () => {
  const page = [conversation('newer'), conversation('older')];

  const kept = ConversationCap.capConversations(page, 1);

  assert.deepEqual(kept, [conversation('newer')]);
});

test('capConversations never drops a pinned or unread conversation while a plain one remains', () => {
  const page = [
    conversation('pinned', { pinned: true }),
    conversation('unread', { unread: 3 }),
    conversation('plain-newer'),
    conversation('plain-older')
  ];

  const kept = ConversationCap.capConversations(page, 2);
  const ids = kept.map((c) => c.id);

  assert.ok(ids.includes('pinned'), `kept = ${JSON.stringify(ids)}, want pinned kept`);
  assert.ok(ids.includes('unread'), `kept = ${JSON.stringify(ids)}, want unread kept`);
  assert.ok(!ids.includes('plain-older'), `kept = ${JSON.stringify(ids)}, want the oldest plain one dropped`);
});

test('capConversations preserves the original order of whatever it keeps', () => {
  const page = [conversation('a'), conversation('b', { pinned: true }), conversation('c')];

  const kept = ConversationCap.capConversations(page, 2);

  assert.deepEqual(kept.map((c) => c.id), ['a', 'b']);
});

test('MAX_ROWS is a positive whole number', () => {
  assert.equal(typeof ConversationCap.MAX_ROWS, 'number');
  assert.ok(Number.isInteger(ConversationCap.MAX_ROWS) && ConversationCap.MAX_ROWS > 0);
});

test('capConversations evicts the oldest unread conversations once no plain one remains', () => {
  // An all-unread flood: a hostile service reporting unlimited new,
  // active chats is exactly the case a flood of attacker-made
  // conversations would be, and it must still be capped.
  const page = [
    conversation('newest-unread', { unread: 1 }),
    conversation('middle-unread', { unread: 1 }),
    conversation('oldest-unread', { unread: 1 })
  ];

  const kept = ConversationCap.capConversations(page, 2).map((c) => c.id);

  assert.deepEqual(kept, ['newest-unread', 'middle-unread']);
});

test('capConversations evicts pinned conversations only once plain and unread ones are gone', () => {
  const page = [
    conversation('pinned-newer', { pinned: true }),
    conversation('pinned-older', { pinned: true }),
    conversation('unread', { unread: 1 })
  ];

  // Unread is dropped ahead of pinned even though pinned appears
  // first: both pinned chats survive, the lone unread one does not.
  const kept = ConversationCap.capConversations(page, 2).map((c) => c.id);

  assert.deepEqual(kept, ['pinned-newer', 'pinned-older']);
});

test('capConversations evicts the oldest pinned conversation only once nothing else remains', () => {
  const page = [
    conversation('pinned-newer', { pinned: true }),
    conversation('pinned-older', { pinned: true })
  ];

  const kept = ConversationCap.capConversations(page, 1).map((c) => c.id);

  assert.deepEqual(kept, ['pinned-newer']);
});

test('capConversations with a flood far over the cap still returns exactly maxRows', () => {
  const page = [];
  for (let i = 0; i < 6000; i++) page.push(conversation('flood-' + i, { unread: 1 }));

  const kept = ConversationCap.capConversations(page, 5000);

  assert.equal(kept.length, 5000);
  // The oldest (last) ones are dropped, the newest (first) ones kept.
  assert.ok(kept.some((c) => c.id === 'flood-0'));
  assert.ok(!kept.some((c) => c.id === 'flood-5999'));
});
