// Command oma-messenger-service is OmaMessenger's helper. Omarchy's shell
// starts it and talks JSON-RPC to it over stdin and stdout; it keeps the
// message database and runs the connectors for each messaging service.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/app"
	"github.com/timlittle/omamessenger/backend/internal/cache"
	"github.com/timlittle/omamessenger/backend/internal/clipboard"
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/doctor"
	"github.com/timlittle/omamessenger/backend/internal/notify"
	"github.com/timlittle/omamessenger/backend/internal/portal"
	"github.com/timlittle/omamessenger/backend/internal/ratelimit"
	"github.com/timlittle/omamessenger/backend/internal/server"
	"github.com/timlittle/omamessenger/backend/internal/spell"
	"github.com/timlittle/omamessenger/backend/internal/store"
	"github.com/timlittle/omamessenger/backend/internal/transcode"
)

// mediaCacheLimit is how much downloaded media the helper keeps before it
// drops the least recently used: 1 GiB.
const mediaCacheLimit = 1 << 30

// logLinesPerSecond and logLineBurst bound every line this helper
// writes to stderr - its own diagnostics, the standard log package's
// default output, and the libsignal and signalmeow log adapters - so
// one noisy source (a flood of per-event diagnostics, a bad protocol
// message) cannot fill a parent process's log forever.
const (
	logLinesPerSecond = 20
	logLineBurst      = 50
)

// outgoingOrphanGrace is how long a newly stored outgoing file is left
// alone before Sweep will consider removing it as an orphan - one whose
// id matches no message at all, such as an image pasted from the
// clipboard but never sent - so a file just attached has time to become
// a real message's copy before the first sweep might otherwise see it
// as abandoned. A pending or failed message's own copy is never swept
// regardless of its age; see cache.Outgoing.
const outgoingOrphanGrace = time.Hour

// outgoingSizeLimit is how much the outgoing media area may hold:
// generous for a handful of large attachments awaiting a retry, far
// below the 1 GiB downloaded media is allowed. Store refuses a new
// attachment that would push the area past this, rather than only
// warning once it already has, since a pending or failed message's
// attachment is kept until it is sent or the user deletes it and
// nothing else ever shrinks the area back down (see cache.Outgoing
// and docs/decisions.md).
const outgoingSizeLimit = 256 << 20

// outgoingSweepInterval is how often the outgoing media area is swept
// for orphaned copies while the helper runs, on top of once at startup.
const outgoingSweepInterval = time.Hour

// notify.Desktop is the only Notifier the helper wires; checked here,
// next to where it is wired, rather than inside app.
var _ app.Notifier = &notify.Desktop{}

// portal.Picker is the only FilePicker the helper wires; checked here
// for the same reason.
var _ app.FilePicker = &portal.Picker{}

// portal.Opener is the only URIOpener the helper wires; checked here
// for the same reason.
var _ app.URIOpener = &portal.Opener{}

// main runs the helper until the UI disconnects or it receives SIGTERM.
// The actual work is in exitCode so os.Exit always runs after mainErr's
// own deferred cleanup, instead of cutting it short.
func main() { // coverage-ignore: process entry point; run is tested
	os.Exit(exitCode())
}

// exitCode runs the helper and returns the process exit status: 0 on a
// clean disconnect or SIGTERM, 1 if run reported an error. Stdout is
// claimed for the protocol first, before any dependency can write to it.
func exitCode() int {
	protocolOut, err := claimProtocolStdout(int(os.Stdout.Fd()), os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "OmaMessenger helper:", err)
		return 1
	}
	errOut := ratelimit.NewWriter(os.Stderr, logLinesPerSecond, logLineBurst)
	log.SetOutput(errOut) // every log.Print call elsewhere in this helper uses the standard logger's default output
	quietLibsignalLogger(log.New(errOut, "", 0))
	signalSetUpLogging(log.New(errOut, "", 0))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	streams := streams{in: os.Stdin, out: protocolOut, errOut: errOut}
	if err := run(ctx, streams, os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "OmaMessenger helper:", err)
		return 1
	}
	return 0
}

// streams are the protocol input and output and the log output.
type streams struct {
	in     io.Reader
	out    io.Writer
	errOut io.Writer
}

// run reads the configuration and serves the UI until it disconnects or ctx
// is cancelled; both are a clean exit. "doctor" as the first argument
// runs the health checks instead (see runDoctor).
func run(ctx context.Context, s streams, args []string, env func(string) string) error {
	if len(args) > 0 && args[0] == "doctor" {
		return runDoctor(ctx, args[1:], env, s)
	}

	cfg, err := resolveConfig(args, env)
	if err != nil {
		return err
	}

	if cfg.version {
		_, err := fmt.Fprintln(s.out, helperVersion)
		return err
	}

	return serve(ctx, cfg, s, env)
}

// runDoctor runs the helper's own health checks against the data
// directory the remaining args or env resolve to, printing one safe line
// per check to s.out. It returns an error once any check found a
// problem, so the process exits non-zero; the command palette's "Run
// health check" instead reaches the same checks in process, through the
// helper.doctor method, while the helper is already running.
func runDoctor(ctx context.Context, args []string, env func(string) string, s streams) error {
	cfg, err := resolveConfig(args, env)
	if err != nil {
		return err
	}

	logger := log.New(s.errOut, "", 0)
	db, err := store.Open(ctx, cfg.dbPath, logger)
	if err != nil {
		return fmt.Errorf("doctor: open database: %w", err)
	}
	defer db.Close()

	_, playbackAvailable := newTranscoder(filepath.Join(cfg.dataDir, "work"))
	commands, _ := app.New(app.Deps{
		Store: db, Cache: cache.New(filepath.Join(cfg.dataDir, "media"), mediaCacheLimit),
		DataDir: cfg.dataDir, DBPath: cfg.dbPath,
		ExecutableName: filepath.Base(os.Args[0]), HelperVersion: helperVersion,
		PlaybackAvailable: playbackAvailable,
	})

	report, err := commands.Doctor(ctx)
	if err != nil {
		return fmt.Errorf("doctor: %w", err)
	}

	printDoctorReport(s.out, report)
	if problems := report.Problems(); problems > 0 {
		return fmt.Errorf("doctor: found %d problem(s)", problems)
	}

	return nil
}

// printDoctorReport writes one line per check: whether it passed, its
// name and its safe detail text.
func printDoctorReport(w io.Writer, report doctor.Report) {
	for _, c := range report.Checks {
		mark := "ok  "
		if !c.OK {
			mark = "FAIL"
		}

		fmt.Fprintf(w, "%s %s: %s\n", mark, c.Name, c.Detail)
	}
}

// serve opens the database, wires the application and serves the UI.
// env resolves the locale environment the spell checker picks a
// dictionary from, the same lookup resolveConfig already used.
func serve(ctx context.Context, cfg config, s streams, env func(string) string) error {
	if err := setUpTempDir(cfg.dataDir); err != nil {
		return fmt.Errorf("set up temp dir: %w", err)
	}

	logger := log.New(s.errOut, "", 0)
	db, err := store.Open(ctx, cfg.dbPath, logger)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	srv := server.New(helperVersion, logger)

	registry := newAccountRegistry(db, cfg.dataDir, providers())
	caches := newMediaCaches(cfg.dataDir, db)
	sweepSounds(ctx, caches.sounds, logger)

	commands, ingest, manager, err := wire(ctx, wireDeps{
		db: db, srv: srv, registry: registry, caches: caches, logger: logger,
		dataDir: cfg.dataDir, dbPath: cfg.dbPath, downloadsDir: cfg.downloadsDir, env: env,
	})
	if err != nil {
		return err
	}

	// Clears any voice or audio play copy a pre-scrub build cached
	// before this version ever ran; see docs/decisions.md.
	if n, err := commands.SweepOldAudioPlayCopies(ctx); err != nil {
		logger.Printf("cache: old play copy sweep failed")
	} else if n > 0 {
		logger.Printf("cache: removed %d old audio play copy(ies)", n)
	}

	// Register every initial account before serving a single request, so
	// accounts.list never races a connector settling before Start
	// launches it, seeing the store's own deterministic order instead of
	// whatever order they happened to finish connecting in.
	if err := manager.Register(ctx, db); err != nil {
		return fmt.Errorf("register accounts: %w", err)
	}

	return runHelper(ctx, cancel, runHelperDeps{
		srv: srv, manager: manager, s: s, commands: commands, ingest: ingest, caches: caches, logger: logger,
	})
}

// sweepSounds removes anything in the sound store Store itself never
// wrote, then rebuilds whatever is left: a sound stored before the
// S/PDIF fix shipped has no kept original to re-transcode, so the
// stored file itself has to be scrubbed (see docs/decisions.md).
func sweepSounds(ctx context.Context, sounds *cache.Sounds, logger *log.Logger) {
	if err := sounds.Sweep(ctx); err != nil {
		logger.Printf("cache: sounds sweep failed")
	}

	scrubbed, removed, err := sounds.ScrubLegacy(ctx, transcode.ScrubStoredSound)
	if err != nil {
		logger.Printf("cache: sound scrub failed")
		return
	}
	if scrubbed > 0 || removed > 0 {
		logger.Printf("cache: scrubbed %d sound(s), removed %d invalid", scrubbed, removed)
	}
}

// runHelperDeps is runHelper's own dependencies, bundled so it stays
// under the argument limit.
type runHelperDeps struct {
	srv      *server.Server
	manager  *connector.Manager
	s        streams
	commands *app.Commands
	ingest   *app.Ingest
	caches   mediaCaches
	logger   *log.Logger
}

// runHelper serves the UI, then starts the connectors so the UI sees
// their first events, and waits until the server stops.
func runHelper(ctx context.Context, cancel context.CancelFunc, d runHelperDeps) error {
	d.srv.Start(ctx, stdio{d.s.in, d.s.out}, d.commands)

	var background sync.WaitGroup
	defer func() {
		cancel()
		d.srv.Wait()
		d.manager.Wait()
		background.Wait()
	}()

	runBackground(ctx, &background, backgroundDeps{commands: d.commands, ingest: d.ingest, outgoing: d.caches.outgoing, logger: d.logger})

	if err := d.manager.Start(ctx, d.ingest); err != nil && ctx.Err() == nil {
		return fmt.Errorf("start connectors: %w", err)
	}

	d.logger.Printf("OmaMessenger helper %s started", helperVersion)
	d.srv.Wait()

	return nil
}

// resetWorkRoot recreates path, private to this user, clearing out
// anything a previous, uncleanly stopped run left behind.
func resetWorkRoot(path string) error {
	return resetPrivateDir("transcode work directory", path)
}

// helperTempDirName is the private, 0700 directory under the data
// directory that the helper's own TMPDIR points at, so nothing it or a
// library it uses - such as Signal's history transfer archive, see
// connector/signal/history.go - ever writes into RAM-backed /tmp.
const helperTempDirName = "tmp"

// setUpTempDir gives this run its own private temp directory, named
// after its process id, clearing whatever a previous, uncleanly stopped
// run left behind, and points the process's own TMPDIR there so
// os.TempDir and os.CreateTemp("", …) resolve to it everywhere, not
// only in this package. A helper still running on the same data
// directory (a restart overlapping the old one's shutdown) keeps its
// own files. Must run before anything else in the process can create a
// temp file.
func setUpTempDir(dataDir string) error {
	root := filepath.Join(dataDir, helperTempDirName)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("temp directory: %w", err)
	}
	if err := clearDeadRuns(root); err != nil {
		return fmt.Errorf("temp directory: %w", err)
	}

	dir := filepath.Join(root, strconv.Itoa(os.Getpid()))
	if err := resetPrivateDir("temp directory", dir); err != nil {
		return err
	}

	return os.Setenv("TMPDIR", dir)
}

// clearDeadRuns removes everything under root except the directories
// of helpers still running, named by their process ids.
func clearDeadRuns(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if pid, err := strconv.Atoi(entry.Name()); err == nil && entry.IsDir() && processAlive(pid) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			return err
		}
	}

	return nil
}

// processAlive reports whether a process with pid exists. A permission
// error still means it exists, just not as this user's.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

// resetPrivateDir recreates path, private to this user, clearing out
// anything a previous, uncleanly stopped run left behind. label names
// the directory in a returned error.
func resetPrivateDir(label, path string) error {
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}

	return nil
}

// mediaCaches are the directories the helper keeps media in: downloaded
// media, outgoing attachments, and validated custom notification sounds.
// dir and outgoingDir feed wire's OpenFile allow-list.
type mediaCaches struct {
	dir         string
	outgoingDir string
	downloaded  *cache.Cache
	outgoing    *cache.Outgoing
	sounds      *cache.Sounds
}

// newMediaCaches builds every one of the helper's media areas under
// dir, the outgoing one backed by db to tell a real pending or failed
// message's copy from an orphan Sweep may remove.
func newMediaCaches(dir string, db *store.Store) mediaCaches {
	exists := func(ctx context.Context, id string) (bool, error) { return db.MessageExists(ctx, id) }
	mediaDir := filepath.Join(dir, "media")
	outgoingDir := filepath.Join(mediaDir, "outgoing")

	return mediaCaches{
		dir:         mediaDir,
		outgoingDir: outgoingDir,
		downloaded:  cache.New(mediaDir, mediaCacheLimit),
		outgoing:    cache.NewOutgoing(outgoingDir, outgoingOrphanGrace, outgoingSizeLimit, exists),
		sounds:      cache.NewSounds(filepath.Join(dir, "sounds")),
	}
}

// backgroundDeps groups what runBackground's goroutines need, besides
// the context and WaitGroup each is wired through, so adding one more
// does not keep growing runBackground's own argument list.
type backgroundDeps struct {
	commands *app.Commands
	ingest   *app.Ingest
	outgoing *cache.Outgoing
	logger   *log.Logger
}

// runBackground starts the helper's own background work - the
// reminder, retry and scheduled-send schedulers, the debounced
// read-receipt flush's shutdown tie-in, and the outgoing media area's
// sweep - each in the given WaitGroup, so serve's own deferred cleanup
// waits for all of them to stop.
func runBackground(ctx context.Context, wg *sync.WaitGroup, d backgroundDeps) {
	wg.Go(func() { d.commands.RunReminders(ctx) })
	wg.Go(func() { d.commands.RunRetries(ctx) })
	wg.Go(func() { d.commands.RunScheduledMessages(ctx) })
	wg.Go(func() { d.commands.RunExpirySweeper(ctx) })
	wg.Go(func() { d.ingest.Run(ctx) })
	wg.Go(func() { d.outgoing.RunSweeper(ctx, outgoingSweepInterval, d.logger) })
}

// wireDeps are wire's own inputs, grouped into one struct so adding one,
// such as the logger diagnostics needed, does not keep growing wire's
// own argument list.
type wireDeps struct {
	db           *store.Store
	srv          *server.Server
	registry     *accountRegistry
	caches       mediaCaches
	logger       *log.Logger
	dataDir      string
	dbPath       string
	downloadsDir string
	env          func(string) string
}

// wire builds the application around d's database and server, starting
// with the accounts already saved. Test builds add the fake connectors;
// see fake.go.
func wire(ctx context.Context, d wireDeps) (*app.Commands, *app.Ingest, *connector.Manager, error) {
	notifier := &notify.Desktop{Click: func(conversationID string) {
		d.srv.Publish(ctx, app.EventNotificationClicked, app.NotificationClicked{ConversationID: conversationID})
	}, Log: d.logger}

	workRoot := filepath.Join(d.dataDir, "work")
	if err := resetWorkRoot(workRoot); err != nil {
		return nil, nil, nil, err
	}
	transcoder, playbackAvailable := newTranscoder(workRoot)

	deps := app.Deps{
		Store: d.db, Notifier: notifier, Publisher: d.srv, Accounts: d.registry, Cache: d.caches.downloaded,
		Outgoing: d.caches.outgoing, Sounds: d.caches.sounds, Clipboard: clipboard.Wayland{}, FilePicker: &portal.Picker{}, Opener: &portal.Opener{}, Logger: d.logger,
		Spell:   spell.New(d.dataDir, d.env),
		DataDir: d.dataDir, DBPath: d.dbPath, ExecutableName: filepath.Base(os.Args[0]), HelperVersion: helperVersion,
		DownloadsDir:      d.downloadsDir,
		MediaCacheDir:     d.caches.dir,
		OutgoingDir:       d.caches.outgoingDir,
		KeysConfigPath:    keysConfigPath(d.env),
		Transcoder:        transcoder,
		TranscodeJobRoot:  workRoot,
		PlaybackAvailable: playbackAvailable,
	}

	connectors, injector := fakeConnectors()
	if injector != nil {
		deps.Fake = injector
	}

	saved, err := d.registry.saved(ctx)
	if err != nil {
		return nil, nil, nil, err
	}

	manager, err := connector.NewManager(append(connectors, saved...)...)
	if err != nil {
		return nil, nil, nil, err
	}

	d.registry.manager = manager
	deps.Dispatcher, deps.SignIn, deps.History, deps.Media, deps.Refresher, deps.Organizer, deps.ArchiveUnpinner, deps.Reactor, deps.Voter, deps.Deleter, deps.Editor, deps.Blocker, deps.SpamReporter, deps.Members, deps.Limiter = manager, manager, manager, manager, manager, manager, manager, manager, manager, manager, manager, manager, manager, manager, manager
	commands, ingest := app.New(deps)

	return commands, ingest, manager, nil
}

// stdio joins the helper's stdin and stdout into one connection.
type stdio struct {
	io.Reader
	io.Writer
}

// Close closes stdin when it can be closed, which unblocks a pending read
// in tests. A blocked read on a real pipe is not interrupted, but the
// process is exiting by then.
func (s stdio) Close() error {
	if c, ok := s.Reader.(io.Closer); ok {
		return c.Close()
	}

	return nil
}
