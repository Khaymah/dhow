package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	installedPath = "/usr/local/bin/dhow-server"
	stagePath     = "/stage/dhow-server"
	oldVersion    = "1.0.0"
	newVersion    = "1.1.0"
	testRequestID = "0193b0c2-6a1e-7c3e-9a51-3f0f6c1d2b7a"
)

var (
	errKilled = errors.New("the process was killed")
	oldBinary = []byte("\x7fELF the old release 1.0.0")
	newBinary = []byte("\x7fELF the new release 1.1.0")
)

type world struct {
	killAt  int
	ops     int
	killed  bool
	locked  bool
	trace   []string
	changes int

	installed []byte
	staged    map[string][]byte
	previous  map[string][]byte
	backups   map[string]bool

	journal *Journal
	last    *Journal
	status  *Status
	failed  []string
	request *Request
	feed    updatefeed.State

	running    bool
	runningSha string
	serviceOps int
	databaseV2 bool
	snapshot   map[string]bool

	release      updatefeed.Release
	archive      []byte
	feedErr      error
	newBroken    bool
	dryRunFails  bool
	prevBroken   bool
	restoreErr   error
	now          time.Time
	pace         time.Time
	beats        int
	version      string
	dryRunStaged bool
	verifyErr    error
	tools        Tools
	quiesceErr   error
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		installed: oldBinary, staged: map[string][]byte{}, previous: map[string][]byte{}, backups: map[string]bool{}, snapshot: map[string]bool{},
		version: oldVersion, running: true, runningSha: hashBytes(oldBinary), now: time.Date(2026, 11, 3, 3, 0, 0, 0, time.UTC),
		request: &Request{Schema: RequestSchema, RequestId: testRequestID, Version: newVersion, Reason: ReasonPolicy},
	}
	w.archive = buildArchive(t, newBinary)
	w.release = updatefeed.Release{
		Version: newVersion, Artifacts: []updatefeed.Artifact{{
			Component: ServerComponent, Os: "linux", Arch: "amd64", Name: "dhow-server_1.1.0_linux_amd64.tar.gz",
			Sha256: hashBytes(w.archive), Size: int64(len(w.archive)),
		}},
	}
	return w
}

func buildArchive(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
		mode int64
	}{{"dhow-server", binary, 0o755}, {"LICENSE", []byte("license"), 0o644}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (w *world) step(name string, mutates bool) error {
	if w.killed {
		return errKilled
	}
	w.ops++
	w.trace = append(w.trace, name)
	if w.killAt > 0 && w.ops == w.killAt {
		w.killed = true
		return errKilled
	}
	if mutates {
		w.changes++
	}
	return nil
}

func (w *world) revive() {
	w.killed, w.killAt, w.locked = false, 0, false
}

func (w *world) engine(t *testing.T, store Store) *Engine {
	t.Helper()
	if store == nil {
		store = w
	}
	var tools Tools = w
	if w.tools != nil {
		tools = w.tools
	}
	e, err := New(Config{
		Installed: w.version, InstalledBinary: installedPath, Arch: "amd64", Now: func() time.Time { return w.now },
		Sleep: func(ctx context.Context, d time.Duration) error { w.now = w.now.Add(d); return ctx.Err() },
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, Deps{Locker: w, Source: w, Store: store, Files: w, Tools: tools, Service: w, Probe: w, Quiescer: w})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (w *world) Lock(context.Context) (func() error, error) {
	if err := w.step("Locker.Lock", false); err != nil {
		return nil, err
	}
	if w.locked {
		return nil, ErrBusy
	}
	w.locked = true
	return func() error {
		if err := w.step("Locker.Unlock", false); err != nil {
			return err
		}
		w.locked = false
		return nil
	}, nil
}

func (w *world) Release(context.Context, string) (updatefeed.Release, error) {
	if err := w.step("Source.Release", false); err != nil {
		return updatefeed.Release{}, err
	}
	return w.release, w.feedErr
}

func (w *world) Archive(ctx context.Context, _ updatefeed.Release, _ updatefeed.Artifact) ([]byte, error) {
	if err := w.step("Source.Archive", false); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return w.archive, nil
}

func (w *world) ReadRequest() (Request, bool, error) {
	if err := w.step("Store.ReadRequest", false); err != nil {
		return Request{}, false, err
	}
	if w.request == nil {
		return Request{}, false, nil
	}
	return *w.request, true, nil
}

func (w *world) Verify() error {
	if err := w.step("Verify", false); err != nil {
		return err
	}
	return w.verifyErr
}

func (w *world) ConsumeRequest(requestID string) error {
	if err := w.step("Store.ConsumeRequest", true); err != nil {
		return err
	}
	if w.request != nil && requestID != "" && w.request.RequestId != requestID {
		return nil
	}
	w.request = nil
	return nil
}

func (w *world) ReadJournal() (Journal, bool, error) {
	if err := w.step("Store.ReadJournal", false); err != nil {
		return Journal{}, false, err
	}
	if w.journal == nil {
		return Journal{}, false, nil
	}
	return *w.journal, true, nil
}

func (w *world) WriteJournal(j Journal) error {
	if err := w.step("Store.WriteJournal("+j.Step+")", true); err != nil {
		return err
	}
	w.journal = &j
	return nil
}

func (w *world) RemoveJournal() error {
	if err := w.step("Store.RemoveJournal", true); err != nil {
		return err
	}
	w.journal = nil
	return nil
}

func (w *world) ReadLast() (Journal, bool, error) {
	if err := w.step("Store.ReadLast", false); err != nil {
		return Journal{}, false, err
	}
	if w.last == nil {
		return Journal{}, false, nil
	}
	return *w.last, true, nil
}

func (w *world) WriteLast(j Journal) error {
	if err := w.step("Store.WriteLast", true); err != nil {
		return err
	}
	w.last = &j
	return nil
}

func (w *world) ReadStatus() (Status, bool, error) {
	if err := w.step("Store.ReadStatus", false); err != nil {
		return Status{}, false, err
	}
	if w.status == nil {
		return Status{}, false, nil
	}
	return *w.status, true, nil
}

func (w *world) WriteStatus(s Status) error {
	if err := w.step("Store.WriteStatus("+s.Result+")", false); err != nil {
		return err
	}
	w.status = &s
	return nil
}

func (w *world) ReadFailed() ([]string, error) {
	if err := w.step("Store.ReadFailed", false); err != nil {
		return nil, err
	}
	return w.failed, nil
}

func (w *world) AddFailed(version string) error {
	if err := w.step("Store.AddFailed", true); err != nil {
		return err
	}
	w.failed = append(w.failed, version)
	return nil
}

func (w *world) Heartbeat() error {
	w.beats++
	return nil
}

func (w *world) ReadPace() (time.Time, error) {
	return w.pace, w.step("Store.ReadPace", false)
}

func (w *world) WritePace(at time.Time) error {
	if err := w.step("Store.WritePace", true); err != nil {
		return err
	}
	w.pace = at
	return nil
}

func (w *world) ReadFeed() (updatefeed.State, bool, error) {
	return w.feed, false, w.step("Store.ReadFeed", false)
}

func (w *world) WriteFeed(s updatefeed.State) error {
	if err := w.step("Store.WriteFeed", true); err != nil {
		return err
	}
	w.feed = s
	return nil
}

func (w *world) FreeBytes() (uint64, error) {
	return 1 << 40, w.step("Files.FreeBytes", false)
}

func (w *world) Stage(name string, data []byte) (string, error) {
	if err := w.step("Files.Stage", true); err != nil {
		return "", err
	}
	w.staged[stagePath] = data
	return stagePath, nil
}

func (w *world) ClearStage() error {
	if err := w.step("Files.ClearStage", true); err != nil {
		return err
	}
	w.staged = map[string][]byte{}
	w.dryRunStaged = false
	return nil
}

func (w *world) content(path string) ([]byte, bool) {
	if path == installedPath {
		return w.installed, true
	}
	if data, ok := w.staged[path]; ok {
		return data, true
	}
	data, ok := w.previous[path]
	return data, ok
}

func (w *world) Hash(path string) (string, error) {
	if err := w.step("Files.Hash", false); err != nil {
		return "", err
	}
	if w.backups[path] {
		return hashBytes([]byte(path)), nil
	}
	data, ok := w.content(path)
	if !ok {
		return "", errors.New("no such file: " + path)
	}
	return hashBytes(data), nil
}

func (w *world) SavePrevious(installed, version string) (string, error) {
	if err := w.step("Files.SavePrevious", true); err != nil {
		return "", err
	}
	path := "/previous/dhow-server-" + version
	w.previous[path] = w.installed
	return path, nil
}

func (w *world) Install(src, dst string) error {
	if err := w.step("Files.Install", true); err != nil {
		return err
	}
	data, ok := w.content(src)
	if !ok || dst != installedPath || (w.prevBroken && strings.HasPrefix(src, "/previous/")) {
		return errors.New("cannot install " + src)
	}
	w.installed = data
	return nil
}

func (w *world) PrunePrevious(time.Time, ...string) error { return w.step("Files.PrunePrevious", true) }

func (w *world) PrepareDryRun(binary, backup string) (string, string, string, error) {
	if err := w.step("Files.PrepareDryRun", true); err != nil {
		return "", "", "", err
	}
	w.dryRunStaged = true
	return "/dryrun", "/dryrun/dhow-server", "/dryrun/backup.dhowbak", nil
}

func (w *world) KeepBackup(path string) (string, error) {
	if err := w.step("Files.KeepBackup", true); err != nil {
		return "", err
	}
	kept := "/previous/" + path[strings.LastIndex(path, "/")+1:]
	w.backups[kept], w.snapshot[kept] = true, w.snapshot[path]
	return kept, nil
}

func (w *world) Database(context.Context) (DatabaseInfo, error) {
	return DatabaseInfo{Major: 18, Bytes: 1 << 20}, w.step("Tools.Database", false)
}

func (w *world) DumpMajor(context.Context) (int, error) {
	return 18, w.step("Tools.DumpMajor", false)
}

func (w *world) BackupCreate(context.Context, string, int) (string, error) {
	if err := w.step("Tools.BackupCreate", true); err != nil {
		return "", err
	}
	path := "/backups/dhow-backup-1.0.0-20261103T030000Z.dhowbak"
	w.backups[path] = true
	w.snapshot[path] = w.databaseV2
	return path, nil
}

func (w *world) DryRun(_ context.Context, _, _, workDir string) error {
	if err := w.step("Tools.DryRun", false); err != nil {
		return err
	}
	if workDir != "/dryrun" {
		return errors.New("the dry run did not get its own directory")
	}
	if w.dryRunFails {
		return errors.New("a migration failed on the restored copy")
	}
	return nil
}

func (w *world) BackupRestore(ctx context.Context, binary, backup string) error {
	if err := w.step("Tools.BackupRestore", true); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.restoreErr != nil {
		return w.restoreErr
	}
	w.databaseV2 = w.snapshot[backup]
	return nil
}

func (w *world) Stop(context.Context) error {
	if err := w.step("Service.Stop", true); err != nil {
		return err
	}
	w.running = false
	return nil
}

func (w *world) Restart(ctx context.Context) error {
	if err := w.step("Service.Restart", true); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.serviceOps++
	w.running, w.runningSha = true, hashBytes(w.installed)
	if bytes.Equal(w.installed, newBinary) {
		w.databaseV2 = true
	}
	return nil
}

func (w *world) Ready(context.Context) error {
	if err := w.step("Probe.Ready", false); err != nil {
		return err
	}
	if !w.running || (w.newBroken && w.runningSha == hashBytes(newBinary)) {
		return errors.New("not ready")
	}
	return nil
}

func (w *world) Restarts(context.Context) (int, error) {
	return 0, w.step("Probe.Restarts", false)
}

func (w *world) RunningSha256(context.Context) (string, error) {
	if err := w.step("Probe.RunningSha256", false); err != nil {
		return "", err
	}
	if !w.running {
		return "", errors.New("not running")
	}
	return w.runningSha, nil
}

func (w *world) Quiesce(context.Context) error {
	if err := w.step("Quiescer.Quiesce", true); err != nil {
		return err
	}
	w.running = false
	return w.quiesceErr
}
