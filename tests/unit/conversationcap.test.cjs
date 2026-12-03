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
