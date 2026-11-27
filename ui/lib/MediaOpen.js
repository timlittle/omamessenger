.pragma library

// Decides whether a click to open a video or file's media should
// actually hand it to the user's application, or be ignored as a
// repeat click still within its cooldown. Nothing tells MediaController
// when, or whether, the external player it handed a file to ever
// closes, so time since that message was last opened is the only
// signal left to tell a repeat click from a deliberate new one.

// canOpen reports whether the message that was last opened at
// lastOpenedAt (its entry in MediaController's per-message map, or
// undefined/null when it has never been opened) may be opened again
// now. True when it has never been opened, or its last open was at
// least cooldownMs ago.
function canOpen(lastOpenedAt, now, cooldownMs) {
  if (lastOpenedAt === undefined || lastOpenedAt === null) {
    return true;
  }

  return now - lastOpenedAt >= cooldownMs;
}

// openKinds names, in plain words, the risky types the helper detects
// from a file's content.
var openKinds = { html: 'a web page', htm: 'a web page', xhtml: 'a web page', mhtml: 'a saved web page', mht: 'a saved web page', svg: 'an image that can run scripts', svgz: 'an image that can run scripts', xml: 'an XML document', bin: 'a file of unknown type' };

// MAX_SENT_AS_NAME is how long a sender's claimed file name may read
// in the risky-open question before truncateMiddle shortens it. A
// security review found a long name (the helper only caps it at 255
// bytes; spaces survive) could fill the dialog's own 8 visible lines
// and push the real type and the warning sentence off the bottom; this
// keeps the name itself short enough that it never can, regardless of
// how the dialog elides or wraps it.
var MAX_SENT_AS_NAME = 60;

// truncateMiddle shortens name to at most maxLen characters, cutting
// out its middle and marking the cut with an ellipsis, so the part a
// person reads first and last - often the most telling, such as a
// real extension hiding at the end - survives rather than being cut
// from one end the way ElideRight would.
function truncateMiddle(name, maxLen) {
  if (name.length <= maxLen) {
    return name;
  }

  const keep = maxLen - 1;
  const head = Math.ceil(keep / 2);
  const tail = Math.floor(keep / 2);
  return name.slice(0, head) + '…' + name.slice(name.length - tail);
}

// riskySentAs is the line naming the sender's own claimed file name,
// bounded so it can never push anything else off the dialog (see
// MAX_SENT_AS_NAME and truncateMiddle).
function riskySentAs(claimedName) {
  const name = claimedName ? truncateMiddle(claimedName, MAX_SENT_AS_NAME) : 'a file with no name';
  return `Sent as: ${name}`;
}

// riskyOpensAs is the line naming what the risky-open question will
// really open: the type found in the file's own content, which can
// differ from its claimed name whenever a sender disguises a file.
// Shown in the dialog's emphasis line, which is never elided.
function riskyOpensAs(openedPath) {
  const dot = (openedPath || '').lastIndexOf('.');
  const slash = (openedPath || '').lastIndexOf('/');
  const ext = dot > slash ? openedPath.slice(dot + 1).toLowerCase() : '';
  const kind = openKinds[ext] || 'a file';

  return `Opens as: ${ext ? `${kind} (.${ext})` : kind}`;
}
