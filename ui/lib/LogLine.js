.pragma library

// LogLine.js bounds how much of one diagnostic line the shell keeps or
// logs, and how many of them it accepts per second, so a single huge
// line or a flood of many from a child process (the helper throttles
// its own stderr too, but this is defence in depth, not a line the
// shell should ever trust alone) cannot grow the shell's JS heap or
// its own console output without limit.

// MAX_LOG_LINE_LENGTH is the most of one line kept or logged, in
// characters: generous for any real diagnostic sentence, far short of
// anything that could matter for memory.
var MAX_LOG_LINE_LENGTH = 2048;

// TRUNCATED_MARKER is appended to a line cut short, so it reads as
// trimmed rather than as the line's own real ending.
var TRUNCATED_MARKER = ' …[truncated]';

// truncateLogLine bounds text to at most maxLength characters, cutting
// it short and marking it when it was.
function truncateLogLine(text, maxLength) {
  if (text.length <= maxLength) return text;

  return text.slice(0, maxLength) + TRUNCATED_MARKER;
}

// newLineLimiterState returns a fresh token bucket state for
// limitLogLines, banked at burst tokens so a line arriving right away
// is not refused for lack of history.
function newLineLimiterState(burst) {
  return { tokens: burst, last: null };
}

// limitLogLines decides whether one stderr line arriving at nowMs is
// accepted under a token bucket of ratePerSecond tokens refilling,
// capped at burst, given the bucket's state after the previous line.
// Returns the state to pass to the next call and whether this line
// should be handled (shown and logged) or dropped.
function limitLogLines(state, nowMs, ratePerSecond, burst) {
  const elapsedSeconds = state.last === null ? 0 : Math.max(0, nowMs - state.last) / 1000;
  const tokens = Math.min(burst, state.tokens + elapsedSeconds * ratePerSecond);

  if (tokens < 1) return { state: { tokens: tokens, last: nowMs }, allow: false };

  return { state: { tokens: tokens - 1, last: nowMs }, allow: true };
}
