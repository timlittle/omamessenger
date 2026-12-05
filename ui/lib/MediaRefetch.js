.pragma library

.import "Timeline.js" as Timeline

// MediaRefetch.js bounds how many times a stale media.fetch answer (the
// row's media no longer matches what was asked for, or what the helper
// actually served) may trigger an immediate refetch for one message, so
// a sender who edits a photo and then holds back the row's own update
// cannot make the shell and helper ping-pong media.fetch at pipe speed
// (see docs/decisions.md). MediaController keeps one {signature, count}
// per message id and passes it back in on every stale answer; a changed
// signature means the row itself changed, which is what clears the count.

// MAX_STALE_REFETCHES is how many stale answers in a row may still
// trigger another refetch for the same media before decide() stops and
// waits for the row's own next update instead.
var MAX_STALE_REFETCHES = 1;

// decide reports whether a stale media.fetch answer for currentSignature
// (see Timeline.mediaSignature) may trigger another refetch, given state
// (the prior {signature, count} this function returned for the message,
// or null/undefined the first time). Returns {refetch, warn, state}:
// refetch is whether to send another media.fetch; warn is whether to log
// the stale-answer warning, true only the first time for this signature,
// so a bounded run of retries logs once rather than once per attempt;
// state is what the caller must keep and pass back next time. A changed
// signature always restarts the count at zero.
function decide(state, currentSignature) {
  const prior = (state && Timeline.mediaSignaturesMatch(state.signature, currentSignature)) ? state.count : 0;

  if (prior >= MAX_STALE_REFETCHES) {
    return { refetch: false, warn: false, state: { signature: currentSignature, count: prior } };
  }

  return { refetch: true, warn: prior === 0, state: { signature: currentSignature, count: prior + 1 } };
}
