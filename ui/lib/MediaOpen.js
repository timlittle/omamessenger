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

// riskyTarget describes what the risky-open question will really open:
// the sender's name for the file, then the type found in its content,
// since the two differ whenever a sender disguises a file.
function riskyTarget(claimedName, openedPath) {
  const dot = (openedPath || '').lastIndexOf('.');
  const slash = (openedPath || '').lastIndexOf('/');
  const ext = dot > slash ? openedPath.slice(dot + 1).toLowerCase() : '';
  const kind = openKinds[ext] || 'a file';

  return `Sent as: ${claimedName || 'a file with no name'}\nOpens as: ${ext ? `${kind} (.${ext})` : kind}`;
}
