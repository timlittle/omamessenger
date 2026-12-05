.pragma library

// LogLine.js bounds how much of one diagnostic line the shell keeps or
// logs, so a single huge line from a child process (the helper writes
// nothing but short diagnostics today, but nothing stops a future bug,
// or whatever it is itself talking to, from writing one) cannot grow
// the shell's JS heap or its own console output without limit.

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
