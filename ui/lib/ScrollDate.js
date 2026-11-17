.pragma library

// Floating date pill shown while scrolling a conversation: which day it
// should name, if any, while the message list's own day separators stay
// the source of truth for the label text (see Format.dayLabel).

.import "Format.js" as Format

// pillLabel returns the day label the floating pill should show for the
// topmost visible message, or '' when it should not show at all: there
// is no topmost message, the list has nothing to scroll, or that
// message's own day separator is already visible at the top (showing
// both would just repeat the same label).
function pillLabel(topMessage, topSeparatorVisible, scrollable, nowMs) {
  if (!scrollable || !topMessage || topSeparatorVisible) {
    return '';
  }

  return Format.dayLabel(topMessage.created, nowMs);
}
