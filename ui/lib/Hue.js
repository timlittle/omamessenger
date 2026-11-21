.pragma library

// Hue.js: the hue-rotation math Theme.senderColor and Theme.accountColor
// share, pulled out so it can be tested with node rather than only
// through a real accent colour inside QML.

// rotate returns a hue in [0, 1) that is baseHue advanced by one of
// paletteSize evenly spaced steps for index, plus phase of one more
// step (accountColor uses 0.5 to land between senderColor's own
// slots). baseHue below 0 - Qt's own hslHue reads -1 for an
// achromatic, fully grey colour, which has no hue of its own - is
// treated as 0 before rotating; without that, and without the final
// wrap into [0, 1), a negative result stays negative through
// JavaScript's "%" (unlike Qt's own mod), and Qt.hsla then clamps a
// negative hue to 0, so every index landed on the same colour.
function rotate(baseHue, paletteSize, index, phase = 0) {
  const base = baseHue < 0 ? 0 : baseHue;
  const size = Math.max(1, Math.trunc(paletteSize));
  const steps = ((index % size) + size) % size;
  const step = 1 / (size + 1);
  const hue = base + step * (steps + 1) + step * phase;
  return ((hue % 1) + 1) % 1;
}
