// Tests for ui/lib/MediaRefetch.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const MediaRefetch = load('lib/MediaRefetch.js');

const PHOTO = { kind: 'photo', fileName: null, size: 1000, width: 400, height: 300, duration: null, thumb: null, url: null };
const VOICE = { kind: 'voice', fileName: null, size: null, width: null, height: null, duration: 3, thumb: null, url: null };

test('decide allows the first stale answer for a message and warns once', () => {
  const result = MediaRefetch.decide(undefined, PHOTO);
  assert.strictEqual(result.refetch, true);
  assert.strictEqual(result.warn, true);
  assert.deepEqual(result.state, { signature: PHOTO, count: 1 });
});

test('decide stops refetching once the bound is reached for the same signature, without warning again', () => {
  const first = MediaRefetch.decide(undefined, PHOTO);
  const second = MediaRefetch.decide(first.state, PHOTO);

  assert.strictEqual(second.refetch, false);
  assert.strictEqual(second.warn, false);
  assert.deepEqual(second.state, { signature: PHOTO, count: 1 });
});

test('decide keeps refusing further stale answers for the same signature once stopped', () => {
  const first = MediaRefetch.decide(undefined, PHOTO);
  const second = MediaRefetch.decide(first.state, PHOTO);
  const third = MediaRefetch.decide(second.state, PHOTO);

  assert.strictEqual(third.refetch, false);
  assert.strictEqual(third.warn, false);
});

test('decide starts a fresh count once the message updates to a different signature', () => {
  const first = MediaRefetch.decide(undefined, PHOTO);
  const second = MediaRefetch.decide(first.state, PHOTO);
  assert.strictEqual(second.refetch, false);

  const third = MediaRefetch.decide(second.state, VOICE);
  assert.strictEqual(third.refetch, true);
  assert.strictEqual(third.warn, true);
  assert.deepEqual(third.state, { signature: VOICE, count: 1 });
});

test('decide treats a null signature (no media) the same as any other signature', () => {
  const first = MediaRefetch.decide(undefined, null);
  assert.strictEqual(first.refetch, true);
  assert.strictEqual(first.warn, true);

  const second = MediaRefetch.decide(first.state, null);
  assert.strictEqual(second.refetch, false);
});
