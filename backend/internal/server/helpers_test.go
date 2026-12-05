package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/cache"
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
	"github.com/timlittle/omamessenger/backend/internal/portal"
	"github.com/timlittle/omamessenger/backend/internal/server"
	"github.com/timlittle/omamessenger/backend/internal/spell"
	"github.com/timlittle/omamessenger/backend/internal/store"
)

// fakeTranscoder stands in for the sandboxed transcoder: every
// profile method copies in's bytes into a fresh file of its own under
// a job directory inside outDir, enough for a test that drives a play
// fetch, or a notification sound, all the way through the server.
type fakeTranscoder struct{}

func (fakeTranscoder) Video(_ context.Context, in, outDir string) (string, error) {
	return copyIntoJobDir(in, outDir, ".mp4")
}

func (fakeTranscoder) Animation(_ context.Context, in, outDir string) (string, error) {
	return copyIntoJobDir(in, outDir, ".mp4")
}

func (fakeTranscoder) Audio(_ context.Context, in, outDir string) (string, error) {
	return copyIntoJobDir(in, outDir, ".ogg")
}

func (fakeTranscoder) Sound(_ context.Context, in, outDir string) (string, error) {
	return copyIntoJobDir(in, outDir, ".wav")
}

func (fakeTranscoder) StillFrame(_ context.Context, in, outDir string) (string, error) {
	return copyIntoJobDir(in, outDir, ".png")
}

// copyIntoJobDir copies in's bytes to a fresh "out"+ext file under a
// new job directory inside outDir, the shape every fakeTranscoder
// method returns.
func copyIntoJobDir(in, outDir, ext string) (string, error) {
	jobDir, err := os.MkdirTemp(outDir, "faketranscode-*")
	if err != nil {
		return "", err
	}

	data, err := os.ReadFile(in)
	if err != nil {
		return "", err
	}

	out := filepath.Join(jobDir, "out"+ext)

	return out, os.WriteFile(out, data, 0o600)
}

// storeExists adapts db's MessageExists to cache.MessageExists, for an
// outgoing media area built in a test to tell a real orphan from a
// message still stored.
func storeExists(db *store.Store) cache.MessageExists {
	return func(ctx context.Context, id string) (bool, error) { return db.MessageExists(ctx, id) }
}

// session is a server connected to a test client over an in-memory pipe.
type session struct {
	client     *jsonrpc2.Conn
	server     *server.Server
	store      *store.Store
	events     *notifications
	ingest     *app.Ingest
	accounts   *storeAccounts
	clipboard  *fakeClipboard
	filePicker *fakeFilePicker
	opener     *fakeOpener

	// mediaDir, outgoingDir, downloadsDir and keysConfigPath are the
	// directories and file files.open's own allow-list was wired with
	// (see app.Deps.MediaCacheDir and its siblings), for a test to
	// write a real fixture file into one of them.
	mediaDir       string
	outgoingDir    string
	downloadsDir   string
	keysConfigPath string
}

// connect serves a fresh application with one account, "wa", and a direct
// conversation, "chat". With faked set, fake.inject is available.
func connect(t *testing.T, faked bool) *session {
	t.Helper()

	db := openSeeded(t)
	accounts := &storeAccounts{db: db}
	clipboard := &fakeClipboard{}
	filePicker := &fakeFilePicker{}
	opener := &fakeOpener{}
	mediaDir := filepath.Join(t.TempDir(), "media")
	outgoingDir := filepath.Join(t.TempDir(), "outgoing")
	downloadsDir := filepath.Join(t.TempDir(), "downloads")
	keysConfigPath := filepath.Join(t.TempDir(), "config", "keys.conf")
	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: accounts,
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Reactor: acceptAll{}, Voter: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{}, Members: acceptAll{},
		Blocker: acceptAll{}, SpamReporter: acceptAll{},
		Outgoing: cache.NewOutgoing(outgoingDir, 24*time.Hour, 1<<30, storeExists(db)), Clipboard: clipboard,
		Sounds:         cache.NewSounds(filepath.Join(t.TempDir(), "sounds")),
		FilePicker:     filePicker,
		Opener:         opener,
		Spell:          spell.New(t.TempDir(), func(string) string { return "" }),
		MediaCacheDir:  mediaDir,
		OutgoingDir:    outgoingDir,
		DownloadsDir:   downloadsDir,
		KeysConfigPath: keysConfigPath,
		Transcoder:     fakeTranscoder{}, TranscodeJobRoot: t.TempDir(),
	}
	if faked {
		deps.Fake = unreachableFake{}
	}

	s := newSession(t, db, deps)
	s.accounts = accounts
	s.clipboard = clipboard
	s.filePicker = filePicker
	s.opener = opener
	s.mediaDir = mediaDir
	s.outgoingDir = outgoingDir
	s.downloadsDir = downloadsDir
	s.keysConfigPath = keysConfigPath

	return s
}

// connectWithMedia serves an application like connect, but wired with a
// MediaFetcher and MediaCache, for the one test that drives media.fetch's
// download path all the way through the server. The other sixteen
// connect callers need neither, so this stays a separate constructor
// rather than growing connect's own signature.
func connectWithMedia(t *testing.T, media app.MediaFetcher, mediaCache app.MediaCache) *session {
	t.Helper()

	db := openSeeded(t)
	clipboard := &fakeClipboard{}
	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: &storeAccounts{db: db},
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Reactor: acceptAll{}, Voter: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{},
		Outgoing: cache.NewOutgoing(filepath.Join(t.TempDir(), "outgoing"), 24*time.Hour, 1<<30, storeExists(db)), Clipboard: clipboard,
		Media: media, Cache: mediaCache,
		Transcoder: fakeTranscoder{}, TranscodeJobRoot: t.TempDir(),
	}

	s := newSession(t, db, deps)
	s.clipboard = clipboard

	return s
}

// fakeLimiter reports a scripted attachment limit for an account and
// kind, for a test that needs a connector-reported limit narrower than
// app.MaxAttachmentSize. limits maps "<accountId> <kind>" to the limit
// to report; a lookup that misses answers (0, false), the same as a
// connector with no limit of its own.
type fakeLimiter struct {
	limits map[string]int64
}

func (l fakeLimiter) AttachmentLimit(accountID, kind string) (int64, bool) {
	limit, ok := l.limits[accountID+" "+kind]
	return limit, ok
}

// connectWithLimiter serves an application like connect, but wired
// with limiter as its AttachmentLimiter, for the tests that confirm
// media.attach and accounts.list both reflect a connector-reported
// attachment limit narrower than app.MaxAttachmentSize.
func connectWithLimiter(t *testing.T, limiter app.AttachmentLimiter) *session {
	t.Helper()

	db := openSeeded(t)
	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: &storeAccounts{db: db},
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Reactor: acceptAll{}, Voter: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{}, Members: acceptAll{},
		Blocker: acceptAll{}, SpamReporter: acceptAll{}, Limiter: limiter,
		Outgoing: cache.NewOutgoing(filepath.Join(t.TempDir(), "outgoing"), 24*time.Hour, 1<<30, storeExists(db)), Clipboard: &fakeClipboard{},
	}

	return newSession(t, db, deps)
}

// connectWithMediaSave serves an application like connect, but wired
// with a MediaFetcher, MediaCache and a downloads directory, for the
// tests that drive media.save all the way through the server. It
// returns the downloads directory too, so a test can look at what
// landed in it.
func connectWithMediaSave(t *testing.T, media app.MediaFetcher, mediaCache app.MediaCache) (*session, string) {
	t.Helper()

	db := openSeeded(t)
	downloads := filepath.Join(t.TempDir(), "downloads")
	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: &storeAccounts{db: db},
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Reactor: acceptAll{}, Voter: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{},
		Outgoing: cache.NewOutgoing(filepath.Join(t.TempDir(), "outgoing"), 24*time.Hour, 1<<30, storeExists(db)), Clipboard: &fakeClipboard{},
		Media: media, Cache: mediaCache, DownloadsDir: downloads,
	}

	return newSession(t, db, deps), downloads
}

// connectWithHistory serves an application like connect, but wired with
// a HistoryLoader, for the one test that drives messages.list's
// historyUnavailable field. The other connect callers need none, so
// this stays a separate constructor rather than growing connect's own
// signature.
func connectWithHistory(t *testing.T, history app.HistoryLoader) *session {
	t.Helper()

	db := openSeeded(t)
	deps := app.Deps{
		Dispatcher: acceptAll{}, Notifier: silent{}, Accounts: &storeAccounts{db: db},
		SignIn: acceptAll{}, Organizer: acceptAll{}, ArchiveUnpinner: acceptAll{}, Reactor: acceptAll{}, Deleter: acceptAll{}, Editor: acceptAll{},
		Outgoing: cache.NewOutgoing(filepath.Join(t.TempDir(), "outgoing"), 24*time.Hour, 1<<30, storeExists(db)), Clipboard: &fakeClipboard{},
		History: history,
	}

	return newSession(t, db, deps)
}

// openSeeded opens a fresh store in a temporary directory and seeds it
// with account "wa" and conversation "chat", the starting point every
// connect variant needs before building its own app.Deps.
func openSeeded(t *testing.T) *store.Store {
	t.Helper()

	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}

	seed(t, db)

	return db
}

// newSession fills in deps.Store and deps.Publisher, builds commands and
// a server over them, connects a test client to that server over an
// in-memory pipe, and arranges for everything to close, in order, when
// the test ends. The three connect variants share this: they differ only
// in which other deps fields they populate.
func newSession(t *testing.T, db *store.Store, deps app.Deps) *session {
	t.Helper()

	srv := server.New("1.2.3", log.New(io.Discard, "", 0))
	deps.Store = db
	deps.Publisher = srv

	commands, ingest := app.New(deps)

	ctx, cancel := context.WithCancel(t.Context())
	serverSide, clientSide := net.Pipe()
	srv.Start(ctx, serverSide, commands)

	events := &notifications{arrived: make(chan string, 100)}
	client := jsonrpc2.NewConn(ctx, jsonrpc2.NewPlainObjectStream(clientSide), events)

	t.Cleanup(func() {
		cancel()
		srv.Wait()
		_ = client.Close()
		_ = db.Close()
	})

	return &session{client: client, server: srv, store: db, events: events, ingest: ingest}
}

// seed stores account "wa" and conversation "chat".
func seed(t *testing.T, db *store.Store) {
	t.Helper()

	ctx := t.Context()
	if err := db.UpsertAccount(ctx, domain.Account{ID: "wa", Service: domain.ServiceWhatsApp, Name: "Personal"}); err != nil {
		t.Fatal(err)
	}

	conv := domain.Conversation{ID: "chat", AccountID: "wa", RemoteID: "r-chat", Title: "Chat"}
	if _, _, _, err := db.EnsureConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
}

// call makes a request and decodes its result into a new R.
func call[R any](t *testing.T, s *session, method string, params any) (R, error) {
	t.Helper()

	var result R
	err := s.client.Call(t.Context(), method, params, &result)

	return result, err
}

// code returns the JSON-RPC error code of err, or 0.
func code(err error) int64 {
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) {
		return 0
	}

	return rpcErr.Code
}

// errorData decodes the JSON-RPC error's data field into a new T,
// reporting false when err carries none, the same way a real UI would
// read whatever safe detail, such as media.fetch's reason category,
// an error's data field carries.
func errorData[T any](err error) (T, bool) {
	var out T

	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || rpcErr.Data == nil {
		return out, false
	}

	return out, json.Unmarshal(*rpcErr.Data, &out) == nil
}

// onePlayableMP4 returns a short byte blob standing in for a video
// message's own downloaded bytes. It used to need a real MP4 box
// structure, with an avcC/SPS pair that decoded to exactly 640x480,
// because videosafe's own parser read it before anything else could
// serve the message - see docs/decisions.md. Nothing server-side
// parses a video's own container any more: this package's
// fakeTranscoder (below) only ever copies bytes through, so any
// non-empty content serves exactly as well as a well-formed file did.
func onePlayableMP4() []byte {
	return []byte("fake video bytes")
}

// fakeMediaFetcher answers FetchMedia with err, for a test that only
// cares how the server reports that failure to the UI.
type fakeMediaFetcher struct{ err error }

func (m fakeMediaFetcher) FetchMedia(context.Context, domain.Conversation, string, string, connector.MediaDestination) error {
	return m.err
}

// fakeMediaWriter writes content to whatever path it is asked to fill,
// for a test that wants media.save to find a real file waiting in the
// cache rather than only exercising its failure path.
type fakeMediaWriter struct{ content []byte }

// FetchMedia writes w's content to dest.Path and reports no error.
func (w fakeMediaWriter) FetchMedia(_ context.Context, _ domain.Conversation, _, _ string, dest connector.MediaDestination) error {
	return os.WriteFile(dest.Path, w.content, 0o600)
}

// fakeMediaAutoRecorder writes a fixed byte to whatever path it is
// asked to fill and records every auto value FetchMedia was called
// with, for a test that confirms media.fetch's own auto param
// actually reaches the connector.
type fakeMediaAutoRecorder struct {
	mu   sync.Mutex
	auto []bool
}

// FetchMedia records dest.Auto and writes a single byte to dest.Path.
func (w *fakeMediaAutoRecorder) FetchMedia(_ context.Context, _ domain.Conversation, _, _ string, dest connector.MediaDestination) error {
	w.mu.Lock()
	w.auto = append(w.auto, dest.Auto)
	w.mu.Unlock()

	return os.WriteFile(dest.Path, []byte("x"), 0o600)
}

// fakeHistory answers every LoadOlder with err, for a test that only
// cares how the server surfaces a HistoryLoader failure to the UI.
type fakeHistory struct{ err error }

func (h fakeHistory) LoadOlder(context.Context, domain.Conversation, string, int) (int, error) {
	return 0, h.err
}

// notifications passes the method of each notification the client
// receives to arrived.
type notifications struct {
	arrived chan string
}

func (n *notifications) Handle(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) {
	n.arrived <- req.Method
}

// await waits for a notification with the given method, failing the test
// after five seconds.
func (n *notifications) await(t *testing.T, method string) {
	t.Helper()

	timeout := time.After(5 * time.Second)
	for {
		select {
		case got := <-n.arrived:
			if got == method {
				return
			}
		case <-timeout:
			t.Fatalf("no %s notification within 5s", method)
		}
	}
}

// acceptAll is a dispatcher whose service accepts everything.
type acceptAll struct{}

func (acceptAll) Send(context.Context, domain.Conversation, domain.Message) error { return nil }
func (acceptAll) MarkRead(context.Context, domain.Conversation) error             { return nil }

// SubmitAuth accepts any sign-in answer.
func (acceptAll) SubmitAuth(context.Context, string, string, string) error { return nil }

// SetPinned and SetArchived accept any pin or archive change.
func (acceptAll) SetPinned(context.Context, domain.Conversation, bool) error   { return nil }
func (acceptAll) SetArchived(context.Context, domain.Conversation, bool) error { return nil }

func (acceptAll) ArchiveUnpins(string) bool { return false }

// React accepts any reaction change.
func (acceptAll) React(context.Context, domain.Conversation, string, string, string) error {
	return nil
}

// Vote accepts any poll vote.
func (acceptAll) Vote(context.Context, domain.Conversation, string, string, []string) error {
	return nil
}

// DeleteMessages accepts any delete.
func (acceptAll) DeleteMessages(context.Context, domain.Conversation, []string, bool) error {
	return nil
}

// EditMessage accepts any edit.
func (acceptAll) EditMessage(context.Context, domain.Conversation, string, string, []domain.Mention) error {
	return nil
}

// Members reports one canned member for any conversation asked about.
func (acceptAll) Members(context.Context, domain.Conversation) ([]domain.Member, error) {
	return []domain.Member{{ID: "u1", Name: "Nadia"}}, nil
}

// SetBlocked accepts any block or unblock.
func (acceptAll) SetBlocked(context.Context, domain.Conversation, bool) error { return nil }

// ReportSpam accepts any spam report.
func (acceptAll) ReportSpam(context.Context, domain.Conversation) error { return nil }

// storeAccounts adds and removes accounts straight in the store,
// recording the options of the last Add call so tests can check what
// reached it.
type storeAccounts struct {
	db *store.Store

	mu      sync.Mutex
	options map[string]string
}

func (a *storeAccounts) Add(ctx context.Context, n app.NewAccount) (domain.Account, error) {
	a.mu.Lock()
	a.options = n.Options
	a.mu.Unlock()

	account := domain.Account{ID: "tg-new", Service: n.Service, Name: "Telegram"}

	return account, a.db.UpsertAccount(ctx, account)
}

func (a *storeAccounts) Remove(ctx context.Context, accountID string) error {
	return a.db.DeleteAccount(ctx, accountID)
}

// Services reports one service, so tests can check hello includes it.
func (a *storeAccounts) Services() []domain.Service {
	return []domain.Service{{ID: domain.ServiceTelegram, Name: "Telegram"}}
}

// lastOptions returns the setup options of the most recent Add call.
func (a *storeAccounts) lastOptions() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.options
}

// silent is a notifier that shows nothing.
type silent struct{}

func (silent) Notify(string, string, string) {}

// fakeClipboard answers a clipboard check from canned data, keyed by MIME
// type, in place of running wl-paste, and records every write in place
// of running wl-copy.
type fakeClipboard struct {
	types   []string
	data    map[string][]byte
	written []byte
}

// Types reports the MIME types the test set the clipboard to offer.
func (c *fakeClipboard) Types(context.Context) ([]string, error) {
	return c.types, nil
}

func (c *fakeClipboard) Read(_ context.Context, mimeType string, w io.Writer) error {
	_, err := w.Write(c.data[mimeType])

	return err
}

// ReadText returns the canned text/plain data, the same as Read does
// for an image.
func (c *fakeClipboard) ReadText(context.Context) (string, error) {
	return string(c.data["text/plain"]), nil
}

// Write records data's bytes as written, ignoring mimeType: no test in
// this package needs to assert on it.
func (c *fakeClipboard) Write(_ context.Context, _ string, data io.Reader) error {
	got, err := io.ReadAll(data)
	if err != nil {
		return err
	}

	c.written = got

	return nil
}

// unreachableFake is an injector whose conversations are never found.
type unreachableFake struct{}

func (unreachableFake) Inject(context.Context, string) (domain.Message, error) {
	return domain.Message{}, domain.ErrNotFound
}

// fakeFilePicker records the title and filters its Pick was given and
// returns whatever path, ok and err a test scripted, standing in for
// portal.Picker so no test here ever opens a real file-choosing
// dialog over D-Bus. Its default zero value (ok false, err nil)
// behaves like a cancelled pick.
type fakeFilePicker struct {
	title   string
	filters []portal.Filter

	path string
	ok   bool
	err  error
}

// Pick records title and filters and returns the fake's scripted
// reply.
func (f *fakeFilePicker) Pick(_ context.Context, title string, filters []portal.Filter) (string, bool, error) {
	f.title, f.filters = title, filters

	return f.path, f.ok, f.err
}

// fakeOpener records what its Open and OpenFile were given and returns
// whatever error a test scripted, standing in for portal.Opener so no
// test here ever reaches a real portal over D-Bus. Its default zero
// value (no error) behaves like a successful open.
type fakeOpener struct {
	gotURI  string
	gotPath string

	openErr     error
	openFileErr error
}

// Open records uri and returns the fake's scripted error.
func (f *fakeOpener) Open(_ context.Context, uri string) error {
	f.gotURI = uri

	return f.openErr
}

// OpenFile records path and returns the fake's scripted error.
func (f *fakeOpener) OpenFile(_ context.Context, path string) error {
	f.gotPath = path

	return f.openFileErr
}
