package connector

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// restartDelays is how long the Manager waits before each restart of a
// failing connector; the last delay repeats.
var restartDelays = [...]time.Duration{
	time.Second, 2 * time.Second, 5 * time.Second, 15 * time.Second, time.Minute,
}

// stableRun is how long a connector must run before a failure is treated
// as new rather than part of a run of failures.
const stableRun = 5 * time.Minute

// ErrNoConnector reports an account no connector serves.
var ErrNoConnector = errors.New("no connector for account")

// ErrDuplicateAccount reports a connector for an account already served.
var ErrDuplicateAccount = errors.New("account already has a connector")

// ErrNoMedia reports a media download from a connector that has none.
var ErrNoMedia = errors.New("connector does not download media")

// ErrNoAuthentication reports sign-in input for a connector that does not
// sign in.
var ErrNoAuthentication = errors.New("connector does not sign in")

// ErrNoReactions reports a reaction asked of a connector that does not
// support them.
var ErrNoReactions = errors.New("connector does not support reactions")

// ErrNoDeleter reports a delete asked of a connector that cannot delete
// messages from its service.
var ErrNoDeleter = errors.New("connector does not support deleting messages")

// ErrNoVoter reports a vote asked of a connector that does not support
// polls.
var ErrNoVoter = errors.New("connector does not support voting")

// ErrNoEditor reports an edit asked of a connector that cannot edit
// messages on its service.
var ErrNoEditor = errors.New("connector does not support editing messages")

// ErrNoBlocker reports a block or unblock asked of a connector that
// cannot block contacts on its service.
var ErrNoBlocker = errors.New("connector does not support blocking contacts")

// AccountUpserter records the accounts the Manager serves.
type AccountUpserter interface {
	UpsertAccount(ctx context.Context, a domain.Account) error
}

// Manager runs one supervised goroutine per connector, restarting it with
// backoff when it fails, and routes outgoing work to the right connector.
// Connectors can be added and removed while it runs, as accounts are
// added and removed.
type Manager struct {
	initial  []Connector
	requests chan func(ctx context.Context, sink Sink)
	wg       sync.WaitGroup

	mu        sync.Mutex
	byAccount map[string]*running
}

// running is one connector the Manager is supervising.
type running struct {
	conn   Connector
	cancel context.CancelFunc
	done   chan struct{}
}

// NewManager prepares the connectors to start with, rejecting nil
// connectors, empty account ids and duplicates.
func NewManager(connectors ...Connector) (*Manager, error) {
	seen := make(map[string]bool, len(connectors))
	for _, c := range connectors {
		if err := validate(c); err != nil {
			return nil, err
		}

		id := c.Account().ID
		if seen[id] {
			return nil, fmt.Errorf("connector: %w: %q", ErrDuplicateAccount, id)
		}
		seen[id] = true
	}

	return &Manager{
		initial:   connectors,
		requests:  make(chan func(context.Context, Sink)),
		byAccount: make(map[string]*running),
	}, nil
}

// Register records each initial connector's account with accounts.
// Call it once, before Start, and before anything can ask to list
// accounts: a caller that starts serving requests before Start launches
// the connectors (see main.go, so the UI sees their first live events)
// must still see every initial account, in the store's own
// deterministic order, rather than whatever order they settle in.
func (m *Manager) Register(ctx context.Context, accounts AccountUpserter) error {
	for _, c := range m.initial {
		if err := accounts.UpsertAccount(ctx, c.Account()); err != nil {
			return fmt.Errorf("connector: record account %q: %w", c.Account().ID, err)
		}
	}

	return nil
}

// Start launches every initial connector, then runs connectors added
// later until ctx is cancelled. Call Register first. Call Start once;
// Wait blocks until every run has stopped.
func (m *Manager) Start(ctx context.Context, sink Sink) error {
	for _, c := range m.initial {
		m.launch(ctx, c, sink)
	}

	// Connectors added later start inside this loop, which owns ctx.
	m.wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case start := <-m.requests:
				start(ctx, sink)
			}
		}
	})

	return nil
}

// Add starts a connector for a newly added account. The caller records
// the account first. It fails if the Manager is not running or the
// account already has a connector.
func (m *Manager) Add(ctx context.Context, c Connector) error {
	if err := validate(c); err != nil {
		return err
	}

	started := make(chan error, 1)
	start := func(runCtx context.Context, sink Sink) {
		if m.has(c.Account().ID) {
			started <- fmt.Errorf("connector: %w: %q", ErrDuplicateAccount, c.Account().ID)
			return
		}

		m.launch(runCtx, c, sink)
		started <- nil
	}

	select {
	case m.requests <- start:
		return <-started
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Remove stops the connector for an account and waits for it to finish,
// so its session files can be deleted safely. A connector that can
// unlink itself from its service is asked to, best effort, while it is
// still connected: stopping it first would close the connection Logout
// needs.
func (m *Manager) Remove(ctx context.Context, accountID string) error {
	m.mu.Lock()
	r, ok := m.byAccount[accountID]
	delete(m.byAccount, accountID)
	m.mu.Unlock()

	if !ok {
		return fmt.Errorf("connector: %w %q", ErrNoConnector, accountID)
	}

	logOut(ctx, r.conn)

	r.cancel()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// logoutTimeout bounds a best-effort Logout, so a service that never
// answers cannot hold up removing the account.
const logoutTimeout = 10 * time.Second

// logOut asks c to unlink itself from its service, if it supports that,
// ignoring the result: Remove deletes the local session regardless.
func logOut(ctx context.Context, c Connector) {
	logouter, ok := c.(LogoutOnRemove)
	if !ok {
		return
	}

	logoutCtx, cancel := context.WithTimeout(ctx, logoutTimeout)
	defer cancel()

	_ = logouter.Logout(logoutCtx) // best effort; the local session is deleted either way
}

// Wait blocks until every connector started by Start has stopped.
func (m *Manager) Wait() {
	m.wg.Wait()
}

// Send hands an outgoing message to the connector for its account.
func (m *Manager) Send(ctx context.Context, conv domain.Conversation, msg domain.Message) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	return c.Send(ctx, conv, msg)
}

// MarkRead hands a read receipt to the connector for its account.
func (m *Manager) MarkRead(ctx context.Context, conv domain.Conversation) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	return c.MarkRead(ctx, conv)
}

// Members asks the conversation's connector for its current members, if
// it lists any; one that does not finds nothing, so a direct chat or a
// connector without the capability never needs a special case in the
// caller.
func (m *Manager) Members(ctx context.Context, conv domain.Conversation) ([]domain.Member, error) {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return nil, err
	}

	lister, ok := c.(MemberLister)
	if !ok {
		return nil, nil
	}

	return lister.Members(ctx, conv)
}

// AttachmentLimit reports the largest attachment of kind accountID's
// connector currently accepts, and whether it reported one at all;
// false means the caller's own default applies.
func (m *Manager) AttachmentLimit(accountID, kind string) (int64, bool) {
	c, err := m.connectorFor(accountID)
	if err != nil {
		return 0, false
	}

	limiter, ok := c.(AttachmentLimiter)
	if !ok {
		return 0, false
	}

	return limiter.AttachmentLimit(kind), true
}

// LoadOlder asks the conversation's connector for older history, if it
// keeps any; one that does not finds nothing.
func (m *Manager) LoadOlder(ctx context.Context, conv domain.Conversation, beforeRemoteID string, limit int) (int, error) {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return 0, err
	}

	loader, ok := c.(HistoryLoader)
	if !ok {
		return 0, nil
	}

	return loader.LoadOlder(ctx, conv, beforeRemoteID, limit)
}

// FetchMedia asks the conversation's connector to download a message's
// media; see MediaFetcher.FetchMedia for what dest's fields mean.
// messageSenderID is the app's own record of who sent the message,
// passed on to a connector that asked for it through
// SenderMediaFetcher, to check against its own cached key (see
// Manager.React's own doc comment).
func (m *Manager) FetchMedia(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string, dest MediaDestination) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	if sf, ok := c.(SenderMediaFetcher); ok {
		return sf.FetchMediaAs(ctx, conv, messageRemoteID, messageSenderID, dest)
	}

	fetcher, ok := c.(MediaFetcher)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoMedia, conv.AccountID)
	}

	return fetcher.FetchMedia(ctx, conv, messageRemoteID, dest.Path, dest.Auto)
}

// RefreshMessages asks the conversation's connector to re-report the
// messages named by remoteIDs, if it keeps any; one that does not does
// nothing.
func (m *Manager) RefreshMessages(ctx context.Context, conv domain.Conversation, remoteIDs []string) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	refresher, ok := c.(MessageRefresher)
	if !ok {
		return nil
	}

	return refresher.RefreshMessages(ctx, conv, remoteIDs)
}

// SetPinned asks the conversation's connector to pin or unpin it with the
// service, if it organizes conversations; one that does not leaves the
// local pin as the only copy.
func (m *Manager) SetPinned(ctx context.Context, conv domain.Conversation, pinned bool) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	organizer, ok := c.(Organizer)
	if !ok {
		return nil
	}

	return organizer.SetPinned(ctx, conv, pinned)
}

// SetArchived asks the conversation's connector to archive or unarchive it
// with the service, if it organizes conversations; one that does not
// leaves the local archive as the only copy.
func (m *Manager) SetArchived(ctx context.Context, conv domain.Conversation, archived bool) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	organizer, ok := c.(Organizer)
	if !ok {
		return nil
	}

	return organizer.SetArchived(ctx, conv, archived)
}

// ArchiveUnpins reports whether accountID's connector unpins a
// conversation automatically when archiving it (see ArchiveUnpinner),
// so Commands.SetArchived knows whether to unpin locally too.
func (m *Manager) ArchiveUnpins(accountID string) bool {
	c, err := m.connectorFor(accountID)
	if err != nil {
		return false
	}

	unpinner, ok := c.(ArchiveUnpinner)

	return ok && unpinner.UnpinsOnArchive()
}

// React asks the conversation's connector to set or clear the user's
// reaction to a message, failing with ErrNoReactions when it does not
// support them.
// messageSenderID is the app's own record of who sent the message,
// passed on to a connector that asked for it through SenderReactor or
// SenderVoter, to check against its own cached key.
func (m *Manager) React(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID, emoji string) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	if sr, ok := c.(SenderReactor); ok {
		return sr.ReactAs(ctx, conv, messageRemoteID, messageSenderID, emoji)
	}

	reactor, ok := c.(Reactor)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoReactions, conv.AccountID)
	}

	return reactor.React(ctx, conv, messageRemoteID, emoji)
}

// Vote asks the conversation's connector to cast the user's vote in a
// poll, failing with ErrNoVoter when it does not support polls.
// messageSenderID is the app's own record of who created the poll, see
// React's own doc comment.
func (m *Manager) Vote(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string, optionIDs []string) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	if sv, ok := c.(SenderVoter); ok {
		return sv.VoteAs(ctx, conv, messageRemoteID, messageSenderID, optionIDs)
	}

	voter, ok := c.(Voter)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoVoter, conv.AccountID)
	}

	return voter.Vote(ctx, conv, messageRemoteID, optionIDs)
}

// DeleteMessages asks the conversation's connector to delete messages
// from its service, failing with ErrNoDeleter when it cannot delete
// messages at all.
func (m *Manager) DeleteMessages(ctx context.Context, conv domain.Conversation, remoteIDs []string, forEveryone bool) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	deleter, ok := c.(Deleter)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoDeleter, conv.AccountID)
	}

	return deleter.DeleteMessages(ctx, conv, remoteIDs, forEveryone)
}

// EditMessage asks the conversation's connector to change the text of a
// message this account already sent, failing with ErrNoEditor when it
// cannot edit messages at all.
func (m *Manager) EditMessage(ctx context.Context, conv domain.Conversation, messageRemoteID, newText string, mentions []domain.Mention) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	editor, ok := c.(MessageEditor)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoEditor, conv.AccountID)
	}

	return editor.EditMessage(ctx, conv, messageRemoteID, newText, mentions)
}

// SetBlocked asks the conversation's connector to block or unblock its
// contact with the service, failing with ErrNoBlocker when it cannot.
func (m *Manager) SetBlocked(ctx context.Context, conv domain.Conversation, blocked bool) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	blocker, ok := c.(Blocker)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoBlocker, conv.AccountID)
	}

	return blocker.SetBlocked(ctx, conv, blocked)
}

// ReportSpam asks the conversation's connector to report it as spam
// with the service, if it can; one that does not leaves nothing
// reported, since app.Commands.ReportSpam blocks the contact locally
// either way.
func (m *Manager) ReportSpam(ctx context.Context, conv domain.Conversation) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	reporter, ok := c.(SpamReporter)
	if !ok {
		return nil
	}

	return reporter.ReportSpam(ctx, conv)
}

// SubmitAuth hands sign-in input, such as a code, to the connector for
// its account.
func (m *Manager) SubmitAuth(ctx context.Context, accountID, step, value string) error {
	c, err := m.connectorFor(accountID)
	if err != nil {
		return err
	}

	auth, ok := c.(Authenticator)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoAuthentication, accountID)
	}

	return auth.SubmitAuth(ctx, step, value)
}

// launch supervises c under its own context, so Remove can stop it alone.
func (m *Manager) launch(ctx context.Context, c Connector, sink Sink) {
	runCtx, cancel := context.WithCancel(ctx)
	r := &running{conn: c, cancel: cancel, done: make(chan struct{})}

	m.mu.Lock()
	m.byAccount[c.Account().ID] = r
	m.mu.Unlock()

	m.wg.Go(func() {
		defer close(r.done)
		defer cancel()
		supervise(runCtx, c, sink)
	})
}

// has reports whether an account already has a running connector.
func (m *Manager) has(accountID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ok := m.byAccount[accountID]

	return ok
}

// connectorFor returns the connector serving accountID.
func (m *Manager) connectorFor(accountID string) (Connector, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.byAccount[accountID]
	if !ok {
		return nil, fmt.Errorf("connector: %w %q", ErrNoConnector, accountID)
	}

	return r.conn, nil
}

// validate rejects a nil connector or one without an account id.
func validate(c Connector) error {
	if c == nil {
		return errors.New("connector: nil connector")
	}

	if c.Account().ID == "" {
		return errors.New("connector: empty account id")
	}

	return nil
}

// supervise runs c until ctx is cancelled. Each failure is reported as an
// account error and followed by a growing delay, which starts again from
// the shortest after a stable run.
func supervise(ctx context.Context, c Connector, sink Sink) {
	accountID := c.Account().ID
	attempt := 0

	for {
		started := time.Now()
		err := runRecovered(ctx, c, sink)
		if ctx.Err() != nil {
			return
		}

		sink.AccountStatus(ctx, accountID, domain.AccountError, accountErrorDetail(err))

		if time.Since(started) >= stableRun {
			attempt = 0
		}

		if !sleep(ctx, restartDelays[min(attempt, len(restartDelays)-1)]) {
			return
		}

		attempt++
	}
}

// ConnectionFailedDetail is the account status detail shown when a
// connector's run fails for any reason this package has no safer
// wording for.
const ConnectionFailedDetail = "Connection failed, retrying"

// accountErrorDetail turns a connector run's error into the fixed
// sentence its account status shows. The error itself never reaches
// the UI or the store: a connector wraps its library's and the
// service's own errors, which can carry file paths, account ids or the
// service's own text.
func accountErrorDetail(err error) string {
	if errors.Is(err, errConnectorPanicked) {
		return errConnectorPanicked.Error()
	}

	return ConnectionFailedDetail
}

// errConnectorPanicked reports a connector run that panicked. Its text
// reaches the UI as the account's status, so it names no detail of the
// panic, which could carry message content.
var errConnectorPanicked = errors.New("connector failed unexpectedly")

// runRecovered runs c, turning a panic in its own run loop, such as one
// parsing a malformed update, into errConnectorPanicked, so the
// supervisor restarts that account instead of the panic crashing the
// whole helper and every other account with it.
func runRecovered(ctx context.Context, c Connector, sink Sink) (err error) {
	defer func() {
		if recover() != nil {
			err = errConnectorPanicked
		}
	}()

	return c.Run(ctx, sink)
}

// sleep waits for d, returning false if ctx is cancelled first.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
