// Tests for ui/lib/ScrollDate.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load } = require('./load.cjs');

const ScrollDate = load('lib/ScrollDate.js');

// Fixed "now" so Format.dayLabel's Today/Yesterday wording is stable.
const nowMs = new Date(2026, 9, 6, 12, 0).getTime();
const yesterdayMs = new Date(2026, 9, 5, 9, 30).getTime();

test('pillLabel returns the topmost message\'s day label while scrolling', () => {
  const label = ScrollDate.pillLabel({ created: yesterdayMs }, false, true, nowMs);
  assert.equal(label, 'Yesterday');
});

test('pillLabel returns empty when there is no topmost message', () => {
  assert.equal(ScrollDate.pillLabel(null, false, true, nowMs), '');
});

test('pillLabel returns empty when the list does not scroll', () => {
  const label = ScrollDate.pillLabel({ created: yesterdayMs }, false, false, nowMs);
  assert.equal(label, '');
});

test('pillLabel returns empty when the day separator is already visible at the top', () => {
  const label = ScrollDate.pillLabel({ created: yesterdayMs }, true, true, nowMs);
  assert.equal(label, '');
});

test('pillLabel names today for a message created today', () => {
  const label = ScrollDate.pillLabel({ created: nowMs }, false, true, nowMs);
  assert.equal(label, 'Today');
});
