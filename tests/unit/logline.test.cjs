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
