.pragma library

// NotificationThrottle.js decides when to reuse a cached do-not-disturb
// answer and when a notification sound may actually play, so a flood of
// arrivals checks Omarchy's shell at most once per cache window and
// never overlaps or piles up sounds faster than one per play window.
// Service.qml owns the timestamps and clock; these are pure comparisons.

// isDndCacheValid reports whether a do-not-disturb answer checked at
// checkedAt is still fresh enough, as of now, to reuse instead of asking
// again. checkedAt of 0 means "never checked", which is never valid.
function isDndCacheValid(checkedAt, now, ttlMs) {
  if (checkedAt <= 0) return false;

  return now - checkedAt < ttlMs;
}

// canPlaySound reports whether a sound may play now, given a sound last
// played at lastPlayedAt and a minimum gap of windowMs between plays.
// lastPlayedAt of 0 means "never played", which can always play.
function canPlaySound(lastPlayedAt, now, windowMs) {
  if (lastPlayedAt <= 0) return true;

  return now - lastPlayedAt >= windowMs;
}
