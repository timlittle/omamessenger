// Package connector is the boundary between messaging services and the
// application. A Connector speaks one service's protocol and reports
// normalized updates to a Sink; the Manager runs and supervises connectors.
package connector

import (
	"context"
	"errors"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// ErrInvalidSetup reports options Provider.Prepare could not use, such as
// an API id given without its hash.
var ErrInvalidSetup = errors.New("connector: invalid setup")

// ErrUnknownProvider reports a service with no registered Provider.
var ErrUnknownProvider = errors.New("connector: unknown provider")

// Connector adapts one signed-in messaging account to the normalized domain.
// Send and MarkRead return quickly; progress is reported through the Sink.
type Connector interface {
	// Account describes the account this connector serves.
	Account() domain.Account

	// Run connects and reports updates to sink until ctx is cancelled or
	// the connection fails.
	Run(ctx context.Context, sink Sink) error

	// Send delivers an outgoing message.
	Send(ctx context.Context, conv domain.Conversation, m domain.Message) error

	// MarkRead tells the service the user has read a conversation.
	MarkRead(ctx context.Context, conv domain.Conversation) error
}

// Provider is the published way to add a messaging service to
// OmaMessenger: it names the service, prepares a new account's
// credentials, connects it, and forgets it when removed. The four methods
// beyond Service are justified by what a new service must supply end to
// end, not just a running connection: a Connector alone cannot be set up
// or torn down without service-specific code living outside this package.
type Provider interface {
	// Service is the service id this provider handles, such as "telegram".
	Service() string

	// Name is the human-readable name the UI shows for this service.
	Name() string

	// Prepare saves whatever a new account needs before it first
	// connects, reading any user-supplied values from options. Invalid
	// options return an error wrapping ErrInvalidSetup.
	Prepare(dir, accountID string, options map[string]string) error

	// Connect returns the account's connector, reading what Prepare saved
	// from dir.
	Connect(account domain.Account, dir string) Connector

	// Forget deletes everything Prepare saved for the account.
	Forget(dir, accountID string) error
}

// Authenticator is a Connector that signs in to its service. While it
// waits for the user it reports what it needs with Sink.AuthStep, and
// SubmitAuth delivers the answer.
type Authenticator interface {
	// SubmitAuth answers the step the connector asked for: "phone",
	// "code" or "password".
	SubmitAuth(ctx context.Context, step, value string) error
}

// HistoryLoader is a Connector that can fetch history older than what has
// been reported, for when the user scrolls back past it.
type HistoryLoader interface {
	// LoadOlder reports, through the Sink's History, up to limit messages
	// older than the one the service knows as beforeRemoteID, or the newest
	// when it is "", and says how many it found.
	LoadOlder(ctx context.Context, conv domain.Conversation, beforeRemoteID string, limit int) (int, error)
}

// ErrHistoryUnavailable reports that a HistoryLoader could not reach its
// service to answer LoadOlder right now, such as a WhatsApp account
// whose phone never answered an on-demand history request in time. It
// is distinct from LoadOlder reporting zero messages, which means the
// service was reached and answered that there is nothing older left.
var ErrHistoryUnavailable = errors.New("connector: history unavailable")

// MediaFetcher is a Connector that can download a message's photo, video
// or file.
type MediaFetcher interface {
	// FetchMedia writes the media of the message the service knows as
	// messageRemoteID to path. auto is true for a fetch the UI made on
	// its own, with no click from the user asking for this file - an
	// animated "GIF" video autoplaying as soon as it is shown - which a
	// fully sender-controlled flag must never let download something
	// large before the user has asked for anything; every implementation
	// enforces AutoFetchMaxBytes for one of these and MaxUserFetchBytes
	// otherwise (see limits.go).
	FetchMedia(ctx context.Context, conv domain.Conversation, messageRemoteID, path string, auto bool) error
}

// MediaDestination is where FetchMediaAs writes a message's media, and
// whether this is an automatic fetch (see MediaFetcher.FetchMedia for
// what auto means). It exists only to keep FetchMediaAs's own argument
// count within this codebase's limit once messageSenderID joined it.
type MediaDestination struct {
	Path string
	Auto bool
}

// SenderMediaFetcher is a MediaFetcher whose saved reference a reused
// message id can poison (see docs/decisions.md): media_refs itself
// carries no sender column to protect the same way message_keys is,
// so the message's own key - the same cache a SenderReactor or
// SenderVoter already checks - is what this verifies against the
// app's own record before the file it names is handed back. Only
// WhatsApp needs this today; see SenderReactor for why it is a
// capability rather than a change to MediaFetcher itself.
type SenderMediaFetcher interface {
	MediaFetcher

	// FetchMediaAs is FetchMedia, except messageSenderID is the app's
	// own record of who sent the message ("self" for one of this
	// account's own, "" when unresolved).
	FetchMediaAs(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string, dest MediaDestination) error
}

// SenderCheckingMediaFetcher is a SenderMediaFetcher that can also
// check a message's saved sender against the app's own record
// without downloading anything, for a caller about to serve an
// already cached original, display or play copy rather than fetch a
// fresh one: the check inside FetchMediaAs never runs again once a
// copy sits in the cache, so a cache hit needs this instead (see
// docs/decisions.md). Only WhatsApp needs this today; see
// SenderReactor for why it is a capability rather than a change to
// SenderMediaFetcher itself.
type SenderCheckingMediaFetcher interface {
	SenderMediaFetcher

	// CheckMediaSender reports whether messageSenderID, the app's own
	// record of who sent the message ("self" for one of this
	// account's own, "" when unresolved), agrees with this
	// connector's own saved key for messageRemoteID. ok is false when
	// they disagree: a cached copy must be refused the same way a
	// fresh FetchMediaAs would refuse it.
	CheckMediaSender(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string) (ok bool, err error)
}

// MessageRefresher is a Connector that can re-report messages already
// stored, for when they were saved before the connector could report
// their media or a link preview.
type MessageRefresher interface {
	// RefreshMessages re-reports the messages the service knows by
	// remoteIDs, through the Sink's History, so the store can fill in
	// what they were missing.
	RefreshMessages(ctx context.Context, conv domain.Conversation, remoteIDs []string) error
}

// Reactor is a Connector that can add or remove the signed-in user's own
// reaction to a message.
type Reactor interface {
	// React sets the user's reaction to the message the service knows as
	// messageRemoteID to emoji, or clears it when emoji is "".
	React(ctx context.Context, conv domain.Conversation, messageRemoteID, emoji string) error
}

// SenderReactor is a Reactor whose own cached record of a message's
// sender a reused message id can poison (see docs/decisions.md), so it
// needs the app's own record too, to check the two agree before
// building the key that names the reaction's target. Only WhatsApp
// needs this today: a new optional capability, rather than a change to
// Reactor itself, keeps every other connector compiling unchanged.
type SenderReactor interface {
	Reactor

	// ReactAs is React, except messageSenderID is the app's own record
	// of who sent the message ("self" for one of this account's own,
	// "" when unresolved).
	ReactAs(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID, emoji string) error
}

// Voter is a Connector that can cast the signed-in user's vote in a
// poll.
type Voter interface {
	// Vote sets the user's chosen options in the poll the service knows
	// as messageRemoteID, replacing any previous vote.
	Vote(ctx context.Context, conv domain.Conversation, messageRemoteID string, optionIDs []string) error
}

// SenderVoter is a Voter whose own cached record of a poll's creator a
// reused message id can poison (see docs/decisions.md), so it needs the
// app's own record too, to check the two agree before building the key
// that names the poll the vote targets. Only WhatsApp needs this today;
// see SenderReactor for why it is a capability rather than a change to
// Voter itself.
type SenderVoter interface {
	Voter

	// VoteAs is Vote, except messageSenderID is the app's own record of
	// who created the poll ("self" for one of this account's own, ""
	// when unresolved).
	VoteAs(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string, optionIDs []string) error
}

// ErrPinLimit reports a pin an Organizer's service refuses because the
// account already has as many conversations pinned as that service
// allows.
var ErrPinLimit = errors.New("connector: pin limit reached")

// ErrOrganizeSyncIncomplete reports a pin, archive or mark-read change
// refused because the account's local sync state isn't ready yet.
// Safe to show the user: retrying later should succeed.
var ErrOrganizeSyncIncomplete = errors.New("connector: service sync state not ready yet")

// ErrOrganizeRejected reports a pin, archive or mark-read change the
// service explicitly refused for an unresolved reason. Safe to show
// the user, with no further detail.
var ErrOrganizeRejected = errors.New("connector: service rejected the change")

// ErrOrganizeLocalOnly reports a change applied locally but never sent
// to the service, because its synced state can't be verified right now
// (see docs/decisions.md). Retrying wastes time until that clears, so
// show a one-time notice instead of a repeated failure.
var ErrOrganizeLocalOnly = errors.New("connector: service cannot verify its own synced copy, keeping the change local")

// Organizer is a Connector that keeps a conversation pinned or archived in
// step with the service, so a change made here, or made on another
// device and synced back, agrees everywhere. The two methods are kept
// together because every service that offers either offers both through
// the same mechanism (Telegram: toggling a dialog flag), so a caller that
// type-asserts for one almost always wants the other.
type Organizer interface {
	// SetPinned pins or unpins a conversation at the top of the list.
	SetPinned(ctx context.Context, conv domain.Conversation, pinned bool) error

	// SetArchived files a conversation away, or brings it back.
	SetArchived(ctx context.Context, conv domain.Conversation, archived bool) error
}

// ArchiveUnpinner is an Organizer whose service unpins a conversation
// when it is archived (as WhatsApp does). Telegram does not implement
// this; Manager.ArchiveUnpins answers false for any connector that doesn't.
type ArchiveUnpinner interface {
	// UnpinsOnArchive reports whether archiving a conversation also
	// unpins it with this connector's service.
	UnpinsOnArchive() bool
}

// ErrDeleteUnsupported reports a delete a Deleter's service refuses: a
// message too old or not this account's own to revoke, or "for me"
// asked in a channel that only ever deletes for everyone.
var ErrDeleteUnsupported = errors.New("connector: message cannot be deleted this way")

// Deleter is a Connector that can delete messages from its service.
type Deleter interface {
	// DeleteMessages deletes the messages named by ids from conv: for
	// everyone, through the service, when forEveryone is true, or only
	// for this account otherwise. A combination or a message the
	// service will not let this account delete returns an error
	// wrapping ErrDeleteUnsupported.
	DeleteMessages(ctx context.Context, conv domain.Conversation, ids []string, forEveryone bool) error
}

// ErrEditUnsupported reports an edit a MessageEditor's service refuses:
// the message is not this account's own, carries no text to edit, or
// is past the service's own time limit on editing it.
var ErrEditUnsupported = errors.New("connector: message cannot be edited")

// MessageEditor is a Connector that can change the text of a message
// this account already sent.
type MessageEditor interface {
	// EditMessage changes the text of the message the service knows as
	// messageRemoteID to newText, reapplying mentions as the service's
	// own entities. A message that is not this account's own, or past
	// the service's time limit to edit, returns an error wrapping
	// ErrEditUnsupported.
	EditMessage(ctx context.Context, conv domain.Conversation, messageRemoteID, newText string, mentions []domain.Mention) error
}

// Blocker is a Connector that can block or unblock a direct
// conversation's contact with its service.
type Blocker interface {
	// SetBlocked blocks or unblocks conv's contact.
	SetBlocked(ctx context.Context, conv domain.Conversation, blocked bool) error
}

// SpamReporter is a Connector that can report a conversation as spam
// or abuse to its service. It is distinct from Blocker because a
// service can offer one without the other: WhatsApp's API has block
// but no equivalent report, so its connector implements only Blocker.
type SpamReporter interface {
	// ReportSpam reports conv to the service as spam.
	ReportSpam(ctx context.Context, conv domain.Conversation) error
}

// MemberLister is a Connector that can list a group's members, with
// display names resolved, so the UI can offer them in an @-mention
// picker.
type MemberLister interface {
	// Members lists conv's current members.
	Members(ctx context.Context, conv domain.Conversation) ([]domain.Member, error)
}

// AttachmentLimiter is a Connector that knows the largest attachment of
// a given kind ("photo", "video" or "file") its service currently
// accepts, when narrower than the backstop in app.MaxAttachmentSize. A
// connector without this interface is assumed to accept up to that backstop.
type AttachmentLimiter interface {
	// AttachmentLimit is the largest attachment of kind this account's
	// service accepts to send, in bytes.
	AttachmentLimit(kind string) int64
}

// LogoutOnRemove is a Connector that can tell its service to unlink this
// device before Remove deletes its local session, so removing the
// account here also removes it from the list of devices linked on the
// user's phone.
type LogoutOnRemove interface {
	// Logout unlinks this device from its service. It is best effort:
	// Remove deletes the local session whether or not it succeeds.
	Logout(ctx context.Context) error
}

// AuthStep is what a signing-in connector needs from the user next.
type AuthStep struct {
	// Kind is "qr", "phone", "code" or "password".
	Kind string `json:"kind"`

	// QR is a PNG image, base64-encoded, to scan with the service's phone
	// app. Set only for the "qr" kind.
	QR string `json:"qr,omitempty"`

	// Hint explains the step, for example where the code was sent.
	Hint string `json:"hint,omitempty"`

	// PasswordHint is the hint the user set for their two-step
	// verification password, from the service. Set only for the
	// "password" kind, and only when the service has one to show.
	PasswordHint string `json:"passwordHint,omitempty"`
}

// Sink receives normalized updates from a running Connector. It has one
// method per kind of update so that connectors stay free of any protocol
// or storage detail.
type Sink interface {
	// AccountStatus reports a change in the account's connection state.
	AccountStatus(ctx context.Context, accountID, status, detail string)

	// Contact reports a contact, new or renamed.
	Contact(ctx context.Context, c domain.Contact)

	// Conversation reports a conversation, new or changed.
	Conversation(ctx context.Context, c domain.Conversation)

	// Incoming reports a live message, which may notify the user.
	Incoming(ctx context.Context, accountID, conversationRemoteID string, m domain.Message)

	// History reports an earlier message, which never notifies.
	History(ctx context.Context, accountID, conversationRemoteID string, m domain.Message)

	// Edited reports a message changed after it was sent: its new text,
	// media and reactions. It never notifies.
	Edited(ctx context.Context, accountID, conversationRemoteID string, m domain.Message)

	// Reacted reports a message's reaction chips changing on their own,
	// without a full edit, such as someone reacting live. It never
	// notifies.
	Reacted(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, reactions []domain.Reaction)

	// Deleted reports messages removed from the service, named by the
	// ids it gave them. conversationRemoteIDs lists every conversation
	// the ids might belong to: a connector whose service gives message
	// ids that are unique per account rather than per conversation lists
	// every such conversation it knows, since only it knows which of its
	// conversations share that numbering. It never notifies.
	Deleted(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string)

	// OutgoingStatus reports delivery progress of a message we sent, with
	// the service's id for it once known.
	OutgoingStatus(ctx context.Context, localMessageID, remoteID, status string)

	// Typing reports that someone started or stopped typing: active is
	// true to start the indicator, false to stop it.
	Typing(ctx context.Context, accountID, conversationRemoteID, name string, active bool)

	// Unread reports the service's own count of unread messages in a
	// conversation, which replaces ours: after a sync, or when the user
	// read it on another device.
	Unread(ctx context.Context, accountID, conversationRemoteID string, count int)

	// Organized reports a conversation's pinned and archived state, as a
	// dialog sync knows it. Only a full sync of the service's chat list
	// carries this; a conversation reported some other way, such as one
	// a live message just started, is left as it was.
	Organized(ctx context.Context, accountID, conversationRemoteID string, pinned, archived bool)

	// AuthStep reports what a signing-in connector needs from the user.
	AuthStep(ctx context.Context, accountID string, step AuthStep)
}

// SenderNamer is a Sink that can also correct a sender's name on
// messages already stored under a weaker one, once a contact, push or
// business name resolves after the fact: a connector often reports a
// message with whatever name it can resolve at the time, and a better
// one may only become known afterwards, long after that message's own
// conversation preview was already set. It is optional, the same way
// Organizer and MediaFetcher are for a Connector: a connector that
// tracks resolved names type-asserts the Sink it was given for this,
// and skips the correction when it is not implemented, such as by a
// test fake.
type SenderNamer interface {
	// SenderName corrects senderRemoteID's name, within account, on
	// every message already stored under a different one.
	SenderName(ctx context.Context, accountID, senderRemoteID, name string)
}

// RemoteIDUpgrader is a Sink that can upgrade a conversation's remote id
// in place, for a connector that resolves a better one after the fact
// (such as Telegram learning a placeholder peer's real access hash).
// Optional, like SenderNamer: a connector type-asserts for this and
// skips the report when it is not implemented.
type RemoteIDUpgrader interface {
	// ConversationRemoteIDChanged upgrades a stored conversation's remote
	// id, merging into an existing conversation under newRemoteID if one
	// already exists so the two never duplicate.
	ConversationRemoteIDChanged(ctx context.Context, accountID, oldRemoteID, newRemoteID string)
}

// PollUpdater is a Sink that can also report a poll's options and
// tallies changing without a full edit to the message's text, such as
// someone else voting live or this account's own vote being accepted.
// It is optional the same way SenderNamer is: a connector that reports
// polls this way type-asserts the Sink it was given for this, and skips
// the report when it is not implemented, such as by a test fake.
type PollUpdater interface {
	// PollUpdated reports messageRemoteID's poll changing, within
	// account and conversationRemoteID.
	PollUpdated(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, poll domain.Poll)
}

// ActorDeleter is a Sink that can also name who deleted messages, so
// storage can check that actor against each message's own recorded
// sender as defence in depth behind a connector's own authorization
// check: a connector's local record of who originally sent a message
// can itself go stale, or be forged by a later message reusing the
// same id, in a way that connector's own check alone cannot catch
// (see docs/decisions.md). Optional, like PollUpdater: a connector
// that knows who acted type-asserts for this and calls DeletedBy
// instead of Deleted when it can.
type ActorDeleter interface {
	// DeletedBy reports messages removed from the service, the same as
	// Sink.Deleted, but naming actorIDs: every form the connector
	// currently knows for whoever performed the deletion, in the same
	// form a message's own sender id is recorded ("self" for this
	// account's own other device). More than one form lets the sink
	// match a genuine actor reported under a different address form
	// than the message's own stored sender used, such as a phone JID
	// against a hidden id for the same WhatsApp account (see
	// docs/decisions.md); a connector with only one form to give
	// passes a single-element slice.
	DeletedBy(ctx context.Context, accountID string, conversationRemoteIDs, remoteIDs []string, actorIDs []string)
}

// ActorPollUpdater is a Sink that can also name who a poll update's
// change belongs to, the same way ActorDeleter does for a deletion:
// defence in depth against a connector's own record of a message's
// sender going stale or being forged under a reused id. Optional,
// like PollUpdater: a connector that knows the actor type-asserts for
// this and calls PollUpdatedBy instead of PollUpdated when it can.
type ActorPollUpdater interface {
	// PollUpdatedBy reports a poll changing, the same as
	// PollUpdater.PollUpdated, but naming update.ActorIDs too.
	PollUpdatedBy(ctx context.Context, update PollActorUpdate)
}

// PollActorUpdate bundles what ActorPollUpdater.PollUpdatedBy needs,
// keeping that method's own parameter count within this codebase's
// limit.
type PollActorUpdate struct {
	AccountID            string
	ConversationRemoteID string
	MessageRemoteID      string

	// ActorIDs are every form the connector currently knows for
	// whoever it believes owns the poll, in the same form a message's
	// own sender id is recorded ("self" for this account); see
	// ActorDeleter.DeletedBy's own doc comment for why more than one.
	ActorIDs []string

	Poll domain.Poll
}

// BlockReporter is a Sink that can also report a direct conversation's
// contact being blocked or unblocked with the service, such as from
// another device or client on the same account. Optional, like
// PollUpdater: a connector that learns this type-asserts the Sink it
// was given for this, and skips the report when it is not implemented,
// such as by a test fake.
type BlockReporter interface {
	// Blocked reports whether conversationRemoteID's contact is blocked
	// with the service, within account.
	Blocked(ctx context.Context, accountID, conversationRemoteID string, blocked bool)
}

// MediaSenderRepairer is a Sink that can also clear a message's
// stored media once a connector's own repair pass finds that an older
// release merged a different sender's media into it under a reused id
// (see docs/decisions.md): a database poisoned before that merge was
// guarded still shows the wrong sender's photo, sticker, poll or file
// in the victim's bubble, with nothing a live write touches to notice.
// Optional, like SenderNamer: a connector that runs this repair
// type-asserts the Sink it was given for this, and skips the repair
// when it is not implemented, such as by a test fake.
type MediaSenderRepairer interface {
	// ClearMediaUnlessSender clears conversationRemoteID/messageRemoteID's
	// stored media, within account, unless the message's own stored
	// sender matches sender, or the disagreement cannot yet be told
	// apart from a genuine, not-yet-mapped address form (see
	// SenderMatch's own doc comment). It reports whether anything
	// changed, and whether the message is still too ambiguous to
	// decide either way, so the repair pass knows to retry it on a
	// later run rather than treat it as settled.
	ClearMediaUnlessSender(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string, sender SenderMatch) (cleared, stillAmbiguous bool, err error)

	// ClearMedia unconditionally clears conversationRemoteID/messageRemoteID's
	// stored media, within account, once the repair pass has given up
	// deciding its sender either way (see mediaSenderRepairMaxAttempts
	// in the whatsapp package): FetchMediaAs already refuses an
	// ambiguous row's download forever, so keeping its old cache and
	// thumbnail around only pretends it is still safe to show (see
	// docs/decisions.md). It reports whether anything changed.
	ClearMedia(ctx context.Context, accountID, conversationRemoteID, messageRemoteID string) (cleared bool, err error)
}

// SenderMatch is a connector's own evidence for who sent a message,
// passed to MediaSenderRepairer.ClearMediaUnlessSender; it exists only
// to keep that method's own argument count within this codebase's
// limit, the same reason MediaDestination exists for FetchMediaAs.
type SenderMatch struct {
	// Identities are every form the connector currently knows for the
	// sender ("self" for this account's own, else a sender id; see
	// ActorDeleter.DeletedBy's own doc comment for why more than one
	// form can agree). The stored message's own sender matching any one
	// of them counts as agreement.
	Identities []string

	// Ambiguous is true when the connector could not confirm every
	// form the sender might be known by: a mismatch is then left alone
	// rather than cleared, since the one form on offer might simply be
	// an unmapped address form of the very sender the stored message
	// already agrees with, not a different sender at all (see
	// docs/decisions.md). The app still overrides this for the one
	// disagreement Ambiguous cannot account for: the stored message
	// being this account's own outgoing one, which a sender id can
	// never legitimately be (see Kind's own doc comment for the other
	// one it can).
	Ambiguous bool

	// Kind is the connector's own address kind for the one identity in
	// Identities a mismatch was found against, read only when Ambiguous
	// is set: the opaque suffix of a sender id's own address form (for
	// WhatsApp, its JID server, "lid" or "s.whatsapp.net"). The app
	// compares it, as plain text, against the same suffix of the
	// stored message's own sender id: an equal Kind but a different id
	// is never the same person, no mapping needed to tell (see
	// docs/decisions.md), so the app clears on that alone even while
	// Ambiguous stays set for every other kind of disagreement. Empty
	// when the connector has no such kind to offer.
	Kind string
}

// DisappearingTimerReporter is a Sink that can also report a chat's
// disappearing-message period changing: the ephemeral setting a
// service reports for the whole chat, separately from any one
// message's own expiry. Optional, like PollUpdater: a connector that
// learns a chat's timer type-asserts the Sink it was given for this,
// and skips the report when it is not implemented, such as by a test
// fake.
type DisappearingTimerReporter interface {
	// DisappearingTimer reports conversationRemoteID's disappearing-
	// message period, in seconds, within account. It never notifies.
	DisappearingTimer(ctx context.Context, accountID, conversationRemoteID string, seconds int64)
}
