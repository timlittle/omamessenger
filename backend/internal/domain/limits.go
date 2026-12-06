package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// limits.go bounds every sender-controlled collection a message or its
// media carries, so a hostile sender can never grow one message past
// what the UI can safely render. SanitizeIncoming applies every cap
// here, for both a newly arrived message and an edit.

// MaxFormattingSpans bounds how many rich-text spans one message's
// Formatting carries.
const MaxFormattingSpans = 256

// MaxMentions bounds how many "@name" tokens one message's Mentions
// carries.
const MaxMentions = 64

// MaxReactions bounds how many distinct emoji chips one message's
// Reactions carries.
const MaxReactions = 64

// MaxReactionEmojiLength bounds one reaction chip's own emoji text, in
// UTF-16 code units. A chip beyond this is dropped outright rather than
// truncated, since cutting an emoji mid-cluster would render as mojibake.
const MaxReactionEmojiLength = 32

// MaxPollOptions bounds how many choices one poll carries.
const MaxPollOptions = 64

// MaxPollOptionTextLength bounds one poll option's own text, in UTF-16
// code units.
const MaxPollOptionTextLength = 300

// MaxPollQuestionLength bounds a poll's own question, in UTF-16 code
// units.
const MaxPollQuestionLength = 300

// MaxLinkPreviewFieldLength bounds a link preview's title and site
// name, in UTF-16 code units.
const MaxLinkPreviewFieldLength = 300

// MaxLinkPreviewDescriptionLength bounds a link preview's description,
// in UTF-16 code units.
const MaxLinkPreviewDescriptionLength = 2000

// MaxURLLength bounds a link's own URL - a formatting span's URL or a
// link preview's Media.URL - in bytes. A URL beyond this is dropped
// outright rather than truncated, since cutting it changes where it
// points.
const MaxURLLength = 2048

// MaxGroupMembers bounds how many members Members ever returns for one
// conversation.
const MaxGroupMembers = 5000

// MaxContactResults bounds how many contacts one search ever returns.
const MaxContactResults = 1000

// MaxDisplayNameLength bounds a sender-controlled display name, in
// UTF-16 code units: a contact's name, a push name, a group's title,
// or a message's SenderName.
const MaxDisplayNameLength = 256

// MaxStickerEmojiLength bounds a sticker's own Emoji fallback text, in
// UTF-16 code units, the same reasoning as MaxReactionEmojiLength.
const MaxStickerEmojiLength = 32

// MaxFileNameLength bounds a sender-controlled file name, in bytes
// rather than UTF-16 units, since a file name is a path component, not
// display text.
const MaxFileNameLength = 255

// MaxMediaDimension bounds a photo, video or sticker's own claimed
// Width and Height, in pixels. These are read only for display and
// identity, never for sizing a decode (see docs/decisions.md); this is
// defence in depth against any future code that reads the claim directly.
const MaxMediaDimension = 1 << 16 // 65536

// MaxInlineThumbLen bounds a message's own embedded preview
// (Media.Thumb), in bytes of its base64 text. The open conversation
// keeps every loaded message's Thumb in memory, so this bounds what a
// flood of messages can hold open at once.
const MaxInlineThumbLen = 64 << 10

// MaxRemoteIDLength bounds a sender- or service-chosen identifier that
// is not display text: a mention's UserID, or a reply quote's
// RemoteID. Generous for the longest real id either service produces,
// while still bounding a hostile claim neither service's own parsing
// limits.
const MaxRemoteIDLength = 64

// validRemoteID reports whether id is safe to store and compare as a
// service's own identifier: no more than MaxRemoteIDLength bytes -
// len already counts bytes, never runes, for a Go string - and free
// of an embedded NUL byte. A NUL matters on its own: SQLite's length()
// on TEXT stops counting at the first one, so a migration or a
// read-time check that only compared byte counts could still miss an
// id a NUL byte lets hide megabytes of extra bytes behind what looks
// like a short, harmless prefix (see docs/decisions.md).
func validRemoteID(id string) bool {
	return len(id) <= MaxRemoteIDLength && !strings.Contains(id, "\x00")
}

// CapRemoteID drops id entirely once it fails validRemoteID rather
// than truncating it: a cut id could read as a different, shorter
// real id it was never sent as.
func CapRemoteID(id string) string {
	if !validRemoteID(id) {
		return ""
	}

	return id
}

// ValidMessageIDs reports whether m's own RemoteID and SenderID both
// pass validRemoteID. RemoteID is the dedup key other messages match
// against, so it must be rejected outright rather than truncated or
// cleared like the fields SanitizeIncoming repairs in place.
func ValidMessageIDs(m Message) bool {
	return validRemoteID(m.RemoteID) && validRemoteID(m.SenderID)
}

// HasText reports whether m has the text the store requires of every
// message; a connector gives a media-only message a placeholder.
func HasText(m Message) bool {
	return m.Text != ""
}

// ValidConversation reports whether c carries everything the store
// needs to keep it, and every later message for it: an account id, a
// remote id within MaxRemoteIDLength and a title. store.EnsureConversation and
// connectortest.Sink both call this, so a connector that reports an
// untitled chat, or a remote id a hostile or corrupt chat report grew
// past any real service's own id, is caught the same way in a real
// run and in its tests.
func ValidConversation(c Conversation) bool {
	return c.AccountID != "" && c.RemoteID != "" && validRemoteID(c.RemoteID) && c.Title != ""
}

// ValidContact reports whether c carries an account id and a remote id
// store.UpsertContact can safely persist: both non-empty, and RemoteID
// passing validRemoteID, the same bound every other stored remote
// identifier gets.
func ValidContact(c Contact) bool {
	return c.AccountID != "" && c.RemoteID != "" && validRemoteID(c.RemoteID)
}

// MaxPreviewLength bounds a conversation's own Preview, in UTF-16 code
// units.
const MaxPreviewLength = 300

// MaxDisappearingTimerSeconds bounds a chat's disappearing-message
// period: one year. WhatsApp, Signal and Telegram each offer their own
// fixed set of standard durations (off, 24 hours, 7 days, 90 days and
// similar), but none goes anywhere near this long, so this is a generous
// outer bound against a corrupt or hostile report rather than an
// allow-list of exact values.
const MaxDisappearingTimerSeconds = 365 * 24 * 3600

// ValidDisappearingTimer reports whether seconds is a disappearing-
// message period Ingest should ever store: zero (off) or a positive
// value no longer than MaxDisappearingTimerSeconds. A negative value
// or one far beyond any real service's own timer options is a corrupt
// or hostile report, never a real setting.
func ValidDisappearingTimer(seconds int64) bool {
	return seconds >= 0 && seconds <= MaxDisappearingTimerSeconds
}

// capRange is a [start, end) range over Text in UTF-16 code units, the
// shape a formatting span's and a mention's own position share.
type capRange struct {
	start, end int
}

// capRanges drops any item whose range runs outside [0, textLen), then
// keeps at most max of whatever remains, in order.
func capRanges[T any](items []T, textLen, max int, rangeOf func(T) capRange) []T {
	if len(items) == 0 {
		return items
	}

	limit := max
	if len(items) < limit {
		limit = len(items)
	}

	kept := make([]T, 0, limit)
	for _, item := range items {
		r := rangeOf(item)
		if r.start < 0 || r.end < r.start || r.end > textLen {
			continue
		}

		kept = append(kept, item)
		if len(kept) == max {
			break
		}
	}

	return kept
}

// CapSpans drops a formatting span that no longer fits text, keeps at
// most MaxFormattingSpans of what remains, and drops any kept span's
// own URL past MaxURLLength.
func CapSpans(spans []Span, textLen int) []Span {
	kept := capRanges(spans, textLen, MaxFormattingSpans, func(s Span) capRange {
		return capRange{s.Start, s.End}
	})

	for i := range kept {
		kept[i].URL = CapURL(kept[i].URL)
	}

	return kept
}

// CapMentions drops a mention that no longer fits text, keeps at most
// MaxMentions of what remains, caps each kept mention's Name at
// MaxDisplayNameLength, and clears its UserID past MaxRemoteIDLength.
// A mention with its UserID cleared is still kept, since its Name,
// Offset and Length still describe real text in the message.
func CapMentions(mentions []Mention, textLen int) []Mention {
	kept := capRanges(mentions, textLen, MaxMentions, func(m Mention) capRange {
		return capRange{m.Offset, m.Offset + m.Length}
	})

	for i := range kept {
		kept[i].Name = CapDisplayName(kept[i].Name)
		kept[i].UserID = CapRemoteID(kept[i].UserID)
	}

	return kept
}

// CapReactions strips every control or bidi/format character from
// each reaction's own emoji text (the same strip CapDisplayName
// gives a name), drops one whose stripped text still runs past
// MaxReactionEmojiLength, then keeps at most MaxReactions of what
// remains.
func CapReactions(reactions []Reaction) []Reaction {
	kept := make([]Reaction, 0, min(len(reactions), MaxReactions))
	for _, r := range reactions {
		emoji := stripControlAndFormatRunes(r.Emoji)
		if UTF16Len(emoji) > MaxReactionEmojiLength {
			continue
		}

		r.Emoji = emoji
		kept = append(kept, r)
		if len(kept) == MaxReactions {
			break
		}
	}

	return kept
}

// CapDisplayName cuts s to MaxDisplayNameLength after stripping every
// control or bidi/format character (see stripControlAndFormatRunes).
func CapDisplayName(s string) string {
	return capText(stripControlAndFormatRunes(s), MaxDisplayNameLength)
}

// isControlOrFormatRune reports whether r is a character a display
// name or file name must never carry unescaped: an ASCII control
// character, or a Unicode bidi/invisible-format character that could
// disguise a dangerous file extension as a safe one.
func isControlOrFormatRune(r rune) bool {
	return isASCIIControlRune(r) || isBidiOrFormatRune(r)
}

// isASCIIControlRune reports whether r is an ASCII control character,
// including every newline form (0x00-0x1F, and DEL, 0x7F), or one of
// the C1 control block (0x80-0x9F): both ranges render as nothing, so
// U+009C in particular could otherwise make an elided label show
// different text than what is really there.
func isASCIIControlRune(r rune) bool {
	return r <= 0x1F || r == 0x7F || (r >= 0x80 && r <= 0x9F)
}

// isC1ControlRune reports whether r is one of the C1 control block
// (U+0080-U+009F), the same range isASCIIControlRune also flags.
func isC1ControlRune(r rune) bool {
	return r >= 0x80 && r <= 0x9F
}

// replaceC1ControlRunes swaps every C1 control character in s for
// U+FFFD, the replacement character, leaving every other rune exactly
// where it was. Message text carries UTF-16 formatting-span offsets
// that must still point at the same characters afterwards, so a C1
// rune is replaced rather than dropped: both it and U+FFFD encode as
// one UTF-16 code unit, so no offset ever shifts.
func replaceC1ControlRunes(s string) string {
	if !strings.ContainsFunc(s, isC1ControlRune) {
		return s
	}

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isC1ControlRune(r) {
			r = utf8.RuneError
		}
		b.WriteRune(r)
	}

	return b.String()
}

// bidiOrFormatRanges are the inclusive Unicode rune ranges
// isBidiOrFormatRune flags, each a [low, high] pair. Variation
// selectors (U+FE00-U+FE0F, U+E0100-U+E01EF) and tag characters
// (U+E0000-U+E007F) are deliberately absent: both are legitimate
// parts of real emoji (a heart's own U+FE0F, a subdivision flag's tag
// sequence), not hidden or disguising text, so stripping them from a
// name, file name or reaction would mangle a real emoji rather than
// catch an attack.
var bidiOrFormatRanges = [...][2]rune{
	{0x00AD, 0x00AD},
	{0x061C, 0x061C},
	{0x180E, 0x180E},
	{0x200B, 0x200F},
	{0x202A, 0x202E},
	{0x2060, 0x2064},
	{0x2066, 0x2069},
	{0xFEFF, 0xFEFF},
	{0x2028, 0x2029},
}

// isBidiOrFormatRune reports whether r is one of the Unicode bidi
// override or invisible-format characters isControlOrFormatRune also
// flags. U+200D, the zero-width joiner, is kept: stripping it would
// break multi-codepoint emoji apart.
func isBidiOrFormatRune(r rune) bool {
	if r == 0x200D {
		return false
	}

	for _, rng := range bidiOrFormatRanges {
		if r >= rng[0] && r <= rng[1] {
			return true
		}
	}

	return false
}

// stripControlAndFormatRunes drops every rune isControlOrFormatRune
// flags from s, keeping every other rune, including a kept zero-width
// joiner, exactly where it was.
func stripControlAndFormatRunes(s string) string {
	if !strings.ContainsFunc(s, isControlOrFormatRune) {
		return s
	}

	var b strings.Builder
	for _, r := range s {
		if !isControlOrFormatRune(r) {
			b.WriteRune(r)
		}
	}

	return b.String()
}

// CapPreview replaces any C1 control character in s (see
// replaceC1ControlRunes) and cuts the result to MaxPreviewLength: a
// conversation's own preview, its search snippet and a reply excerpt
// all pass through this, including one read back from a row stored
// before this fix shipped.
func CapPreview(s string) string {
	return capText(replaceC1ControlRunes(s), MaxPreviewLength)
}

// CapFileName cuts s to at most MaxFileNameLength bytes, never
// splitting a rune's UTF-8 encoding across the cut, after stripping
// every control or bidi/format character.
func CapFileName(s string) string {
	s = stripControlAndFormatRunes(s)
	if len(s) <= MaxFileNameLength {
		return s
	}

	cut := MaxFileNameLength
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return s[:cut]
}

// CapURL drops url entirely once it runs past MaxURLLength bytes,
// rather than truncating it, since cutting a URL short changes where
// it points.
func CapURL(url string) string {
	if len(url) > MaxURLLength {
		return ""
	}

	return url
}

// CapMedia bounds a poll's options and text, a link preview's text
// fields and URL, a file name, and a claimed width and height, in
// place, returning media unchanged for a nil media. FileName, URL,
// Width and Height are capped for every kind, not just the kinds that
// use them today, so a future kind is covered automatically.
func CapMedia(media *Media) *Media {
	if media == nil {
		return nil
	}

	media.FileName = CapFileName(media.FileName)
	media.URL = CapURL(media.URL)
	media.Width = capDimension(media.Width)
	media.Height = capDimension(media.Height)
	if len(media.Thumb) > MaxInlineThumbLen {
		media.Thumb = ""
	}

	// Title and Description are capped for every kind, not only
	// MediaLink: a connector that tags a link preview with the wrong
	// kind must not be able to smuggle an unbounded field past this.
	media.SiteName = capText(stripControlAndFormatRunes(media.SiteName), MaxLinkPreviewFieldLength)
	media.Title = capText(stripControlAndFormatRunes(media.Title), MaxLinkPreviewFieldLength)
	media.Description = capText(stripControlAndFormatRunes(media.Description), MaxLinkPreviewDescriptionLength)

	switch media.Kind {
	case MediaPoll:
		capPoll(media.Poll)
	case MediaSticker:
		if UTF16Len(media.Emoji) > MaxStickerEmojiLength {
			media.Emoji = ""
		}
	}

	return media
}

// capDimension clamps n to [0, MaxMediaDimension].
func capDimension(n int) int {
	if n < 0 {
		return 0
	}
	if n > MaxMediaDimension {
		return MaxMediaDimension
	}

	return n
}

// CapPoll bounds poll's question length, option count and each
// option's text length. Ingest.PollUpdated calls this for a poll
// reported changing on its own, without a full message.
func CapPoll(poll Poll) Poll {
	capPoll(&poll)
	return poll
}

// capPoll bounds a poll's question length, option count, each option's
// own ID and text length, in place. It does nothing for a nil poll.
func capPoll(poll *Poll) {
	if poll == nil {
		return
	}

	poll.Question = capText(stripControlAndFormatRunes(poll.Question), MaxPollQuestionLength)
	poll.Options = dropOversizedPollOptionIDs(poll.Options)
	if len(poll.Options) > MaxPollOptions {
		poll.Options = poll.Options[:MaxPollOptions]
	}

	for i, opt := range poll.Options {
		poll.Options[i].Text = capText(stripControlAndFormatRunes(opt.Text), MaxPollOptionTextLength)
	}
	poll.Options = dropPollOptionsWithDuplicateVisibleText(poll.Options)
}

// dropPollOptionsWithDuplicateVisibleText drops every option after the
// first whose text, once stripped of hidden characters, matches an
// earlier option's: a voter who can't tell two options apart could
// otherwise vote for one and have the vote counted for the other,
// since WhatsApp and Telegram both send the vote by the option's own
// ID, not its displayed text.
func dropPollOptionsWithDuplicateVisibleText(options []PollOption) []PollOption {
	seen := make(map[string]bool, len(options))
	kept := make([]PollOption, 0, len(options))
	for _, o := range options {
		if seen[o.Text] {
			continue
		}

		seen[o.Text] = true
		kept = append(kept, o)
	}

	return kept
}

// dropOversizedPollOptionIDs drops any option whose own ID runs past
// MaxRemoteIDLength, rather than truncating it: a connector (Telegram's
// pollOptionID, which base64-encodes the service's raw option bytes)
// turns the id back into the bytes a vote needs, so a shortened id
// would no longer match the real option. Each option's own Votes and
// Chosen travel with it, so dropping the option keeps the poll's
// tallies and the user's own chosen options consistent automatically.
func dropOversizedPollOptionIDs(options []PollOption) []PollOption {
	kept := make([]PollOption, 0, len(options))
	for _, o := range options {
		if !validRemoteID(o.ID) {
			continue
		}

		kept = append(kept, o)
	}

	return kept
}

// capText cuts s to max UTF-16 code units, never splitting a rune or a
// surrogate pair across the cut.
func capText(s string, max int) string {
	units := 0
	for i, r := range s {
		if units+utf16RuneLen(r) > max {
			return s[:i]
		}

		units += utf16RuneLen(r)
	}

	return s
}

// clampFutureSkew is how far a message's own Created time may run
// ahead of now before ClampCreated pulls it back: enough for ordinary
// clock drift between devices, not enough for a connector bug or a
// hostile sender to date a message into the future and freeze its
// preview at the top of the list (see docs/decisions.md).
const clampFutureSkew = 5 * time.Minute

// ClampCreated keeps a message's Created time in a sane range: never
// negative (an overflowed or corrupt timestamp) and never more than
// clampFutureSkew ahead of now. It is defence in depth behind each
// connector's own choice of what dates a message (see the Signal
// connector, which uses the server's own timestamp rather than the
// sender's claimed one).
func ClampCreated(created int64) int64 {
	now := time.Now().UnixMilli()
	if created < 0 || created > now+clampFutureSkew.Milliseconds() {
		return now
	}

	return created
}

// SanitizeIncoming truncates text and caps every sender-controlled
// collection a message or its media carries. app.Ingest calls this for
// both a newly arrived message and an edit; store.scanMessage calls it
// again on every read, so an older stored row is repaired too.
func SanitizeIncoming(m Message) Message {
	m.Created = ClampCreated(m.Created)

	// Replaced, not stripped: Formatting and Mentions below are
	// UTF-16 offsets into this same text, and a C1 rune and its
	// replacement both take exactly one UTF-16 unit (see
	// replaceC1ControlRunes), so every offset still lands on the
	// same character afterwards.
	m.Text = replaceC1ControlRunes(TruncateIncomingText(m.Text))
	textLen := UTF16Len(m.Text)

	m.SenderName = CapDisplayName(m.SenderName)
	m.Formatting = CapSpans(m.Formatting, textLen)
	m.Mentions = CapMentions(m.Mentions, textLen)
	m.Reactions = CapReactions(m.Reactions)
	m.Media = CapMedia(m.Media)
	// A sender picks their own per-message timer too, not just the
	// chat-wide one: treat an out-of-range value as no expiry rather
	// than arming a timer years long (see docs/decisions.md).
	if !ValidDisappearingTimer(m.ExpireAfter) {
		m.ExpireAfter = 0
	}
	if m.ReplyTo != nil {
		m.ReplyTo.SenderName = CapDisplayName(m.ReplyTo.SenderName)
		m.ReplyTo.Text = Excerpt(m.ReplyTo.Text)
		m.ReplyTo.RemoteID = CapRemoteID(m.ReplyTo.RemoteID)
		m.ReplyTo.SenderID = CapRemoteID(m.ReplyTo.SenderID)
	}

	return CapMessageSize(m)
}

// MaxMessageEventBytes bounds one message's own encoded size: how
// large message.added and message.updated can grow for this single
// message alone. Every per-field cap above still allows a message
// near every one of them at once - near-maximum text, a full set of
// formatting spans and mentions, a large inline thumbnail and link
// preview description - to approach a megabyte on its own; this is
// the backstop that keeps a single-message event well under what the
// UI can parse without the shell noticing, every time it is
// published, not only on a conversation's own paged list (see
// docs/decisions.md).
const MaxMessageEventBytes = 512 << 10 // 512 KiB

// CapMessageSize drops the least essential parts of m, in order, until
// it encodes under MaxMessageEventBytes: first a formatting span's own
// URL, then the spans themselves, then a link preview's thumbnail and
// description, then mentions, then a poll's own options, then the
// poll itself. If m is still over budget once every one of those is
// gone - every other field already at its own per-field cap, escaped
// into JSON, can still add up past the budget on its own - its text is
// truncated as a last resort, so the result always encodes at or under
// MaxMessageEventBytes. A message already under budget is returned
// unchanged.
func CapMessageSize(m Message) Message {
	if fitsMessageEventBudget(m) {
		return m
	}

	for _, drop := range messageSizeDropSteps {
		drop(&m)
		if fitsMessageEventBudget(m) {
			return m
		}
	}

	m.Text = shrinkTextToBudget(m)

	return m
}

// messageSizeDropSteps is CapMessageSize's own drop order, least to
// most essential: a formatting span's own URL, the spans themselves,
// a link preview's thumbnail and description, mentions, a poll's own
// options, then the poll itself.
var messageSizeDropSteps = []func(*Message){
	func(m *Message) {
		for i := range m.Formatting {
			m.Formatting[i].URL = ""
		}
	},
	func(m *Message) { m.Formatting = nil },
	func(m *Message) {
		if m.Media != nil {
			m.Media.Thumb = ""
		}
	},
	func(m *Message) {
		if m.Media != nil {
			m.Media.Description = ""
		}
	},
	func(m *Message) { m.Mentions = nil },
	func(m *Message) {
		if m.Media != nil && m.Media.Poll != nil {
			m.Media.Poll.Options = nil
		}
	},
	func(m *Message) {
		if m.Media != nil {
			m.Media.Poll = nil
		}
	},
}

// shrinkTextToBudget finds the longest prefix of m.Text, cut on a
// UTF-16-safe boundary the way capText cuts every other text field
// here, that brings m under MaxMessageEventBytes, and returns it. Every
// other field m carries at this point is already at or past the floor
// CapMessageSize gives it, so this is the last lever left: dropping
// more of them can no longer shrink the encoding. Cutting shrinks the
// encoding monotonically, so the longest fitting prefix is found by
// binary search rather than by walking every length.
func shrinkTextToBudget(m Message) string {
	full := m.Text
	lo, hi := 0, UTF16Len(full)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		m.Text = capText(full, mid)
		if fitsMessageEventBudget(m) {
			lo = mid
			continue
		}

		hi = mid - 1
	}

	return capText(full, lo)
}

// fitsMessageEventBudget reports whether m currently encodes under
// MaxMessageEventBytes. A Message holds only plain strings, numbers,
// bools and slices or maps of the same, so encoding it can never fail;
// EncodedSize's error return exists for its other, more general
// callers.
func fitsMessageEventBudget(m Message) bool {
	size, _ := EncodedSize(m)
	return size <= MaxMessageEventBytes
}
