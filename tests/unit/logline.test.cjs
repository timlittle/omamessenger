// Tests for ui/lib/LogLine.js
'use strict';

const { test } = require('node:test');
const assert = require('node:assert');
const { load } = require('./load.cjs');

const LogLine = load('lib/LogLine.js');

test('truncateLogLine leaves text at or under the limit unchanged', () => {
  assert.strictEqual(LogLine.truncateLogLine('short line', 2048), 'short line');
  assert.strictEqual(LogLine.truncateLogLine('x'.repeat(10), 10), 'x'.repeat(10));
});

test('truncateLogLine cuts text over the limit and marks it truncated', () => {
  const result = LogLine.truncateLogLine('x'.repeat(5000), 2048);
  assert.strictEqual(result.length, 2048 + ' …[truncated]'.length);
  assert.ok(result.startsWith('x'.repeat(2048)));
  assert.ok(result.endsWith('[truncated]'));
});

test('truncateLogLine handles an empty line', () => {
  assert.strictEqual(LogLine.truncateLogLine('', 2048), '');
});

test('newLineLimiterState starts with the full burst banked', () => {
  const state = LogLine.newLineLimiterState(5);
  assert.deepEqual(state, { tokens: 5, last: null });
});

test('limitLogLines allows up to burst lines arriving at once', () => {
  let state = LogLine.newLineLimiterState(3);
  const seen = [];
  for (let i = 0; i < 3; i++) {
    const result = LogLine.limitLogLines(state, 1000, 10, 3);
    seen.push(result.allow);
    state = result.state;
  }
  assert.deepEqual(seen, [true, true, true]);
});

test('limitLogLines drops lines past the burst', () => {
  let state = LogLine.newLineLimiterState(3);
  for (let i = 0; i < 3; i++) {
    state = LogLine.limitLogLines(state, 1000, 10, 3).state;
  }

  const result = LogLine.limitLogLines(state, 1000, 10, 3);
  assert.strictEqual(result.allow, false);
});

test('limitLogLines allows a line again once the bucket refills', () => {
  let state = LogLine.newLineLimiterState(1);
  state = LogLine.limitLogLines(state, 0, 10, 1).state; // spend the one token
  const dropped = LogLine.limitLogLines(state, 10, 10, 1); // 10ms later, not enough to refill
  assert.strictEqual(dropped.allow, false);

  const refilled = LogLine.limitLogLines(dropped.state, 1000, 10, 1); // a full second later
  assert.strictEqual(refilled.allow, true);
});
