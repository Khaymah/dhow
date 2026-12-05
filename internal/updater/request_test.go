package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const validRequest = `{"Schema": 1, "RequestId": "0193b0c2-6a1e-7c3e-9a51-3f0f6c1d2b7a", "Version": "1.1.0", "Reason": "policy", "NotBefore": "2026-11-03T03:00:00Z", "NotAfter": "2026-11-03T05:00:00Z"}`

func TestParseRequest(t *testing.T) {
	cases := []struct {
		name string
		body string
		err  error
	}{
		{"the documented request", validRequest, nil},
		{"without a window", `{"Schema":1,"RequestId":"0193b0c2-6a1e-7c3e-9a51-3f0f6c1d2b7a","Version":"1.1.0-rc.1","Reason":"user"}`, nil},
		{"an extra field", strings.Replace(validRequest, `"Reason"`, `"Command": "rm", "Reason"`, 1), ErrRequestInvalid},
		{"a field name in lower case", strings.Replace(validRequest, `"Version"`, `"version"`, 1), ErrRequestInvalid},
		{"a missing field", `{"Schema":1,"Version":"1.1.0","Reason":"user"}`, ErrRequestInvalid},
		{"a request id that is not a lower case UUID", strings.Replace(validRequest, "0193b0c2", "0193B0C2", 1), ErrRequestInvalid},
		{"the rollback reason, which only the root command may use", strings.Replace(validRequest, `"policy"`, `"rollback"`, 1), ErrRequestInvalid},
		{"a reason that does not exist", strings.Replace(validRequest, `"policy"`, `"root"`, 1), ErrRequestInvalid},
		{"a version with a v", strings.Replace(validRequest, `"1.1.0"`, `"v1.1.0"`, 1), ErrRequestInvalid},
		{"a version that is a path", strings.Replace(validRequest, `"1.1.0"`, `"../../etc/passwd"`, 1), ErrRequestInvalid},
		{"a version with a flag", strings.Replace(validRequest, `"1.1.0"`, `"--help"`, 1), ErrRequestInvalid},
		{"another schema", strings.Replace(validRequest, `"Schema": 1`, `"Schema": 2`, 1), ErrRequestInvalid},
		{"a time that is not UTC", strings.Replace(validRequest, "03:00:00Z", "05:00:00+02:00", 1), ErrRequestInvalid},
		{"a window that ends before it starts", strings.Replace(validRequest, "05:00:00Z", "02:00:00Z", 1), ErrRequestInvalid},
		{"data after the object", validRequest + `{}`, ErrRequestInvalid},
		{"not an object", `[1]`, ErrRequestInvalid},
		{"more than 4 KiB", validRequest + strings.Repeat(" ", MaxRequestBytes), ErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseRequest([]byte(tc.body))
			if !errors.Is(err, tc.err) {
				t.Fatalf("got %v, want %v", err, tc.err)
			}
		})
	}
}

func diskStore(t *testing.T) DiskStore {
	t.Helper()
	base := t.TempDir()
	public := filepath.Join(base, "public")
	if err := os.Mkdir(public, 0o700); err != nil {
		t.Fatal(err)
	}
	uid := uint32(os.Geteuid())
	state := filepath.Join(base, "state")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	return DiskStore{RequestDir: public, StateDir: state, RequestUID: uid, OwnUID: uid, TrustFrom: base}
}

func (s DiskStore) RequestPath() string { return filepath.Join(s.RequestDir, requestName) }

func (s DiskStore) StatusPath() string { return filepath.Join(s.RequestDir, statusName) }

func writeRequestFile(t *testing.T, s DiskStore, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(s.RequestPath(), []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.RequestPath(), mode); err != nil {
		t.Fatal(err)
	}
}

func TestDiskStoreRefusesBadRequestFiles(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, s *DiskStore)
		err   error
	}{
		{"a symbolic link", func(t *testing.T, s *DiskStore) {
			target := filepath.Join(s.RequestDir, "real.json")
			if err := os.WriteFile(target, []byte(validRequest), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, s.RequestPath()); err != nil {
				t.Fatal(err)
			}
		}, ErrSymlink},
		{"a file of 5 KiB", func(t *testing.T, s *DiskStore) {
			writeRequestFile(t, *s, validRequest+strings.Repeat(" ", 5<<10), 0o600)
		}, ErrTooLarge},
		{"a file owned by someone else", func(t *testing.T, s *DiskStore) {
			writeRequestFile(t, *s, validRequest, 0o600)
			s.RequestUID++
		}, ErrWrongOwner},
		{"a file that others can write", func(t *testing.T, s *DiskStore) {
			writeRequestFile(t, *s, validRequest, 0o666)
		}, ErrWritableByAll},
		{"a directory", func(t *testing.T, s *DiskStore) {
			if err := os.Mkdir(s.RequestPath(), 0o700); err != nil {
				t.Fatal(err)
			}
		}, ErrNotRegular},
		{"a named pipe", func(t *testing.T, s *DiskStore) {
			if err := syscall.Mkfifo(s.RequestPath(), 0o600); err != nil {
				t.Fatal(err)
			}
		}, ErrNotRegular},
		{"a file with an extra field", func(t *testing.T, s *DiskStore) {
			writeRequestFile(t, *s, strings.Replace(validRequest, `"Reason"`, `"Path": "/tmp/x", "Reason"`, 1), 0o600)
		}, ErrRequestInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := diskStore(t)
			tc.setup(t, &s)
			if _, found, err := s.ReadRequest(); !errors.Is(err, tc.err) || found {
				t.Fatalf("found=%v err=%v, want %v", found, err, tc.err)
			}
		})
	}
}

func TestDiskStoreReadsAGoodRequestAndNoRequest(t *testing.T) {
	s := diskStore(t)
	if _, found, err := s.ReadRequest(); found || err != nil {
		t.Fatalf("no file: found=%v err=%v", found, err)
	}
	writeRequestFile(t, s, validRequest, 0o640)
	req, found, err := s.ReadRequest()
	if err != nil || !found || req.Version != newVersion || req.NotAfter.Sub(req.NotBefore) != 2*time.Hour {
		t.Fatalf("got %+v %v %v", req, found, err)
	}
	if err := s.ConsumeRequest(testRequestID); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.ReadRequest(); found {
		t.Fatal("the request is still there after it was consumed")
	}
	if err := s.ConsumeRequest(testRequestID); err != nil {
		t.Fatalf("consuming nothing must not fail: %v", err)
	}
}

func TestRefusedRequestFilesChangeNothingAndRemoveOnlyTheLink(t *testing.T) {
	cases := map[string]func(t *testing.T, s *DiskStore){
		"symbolic link": func(t *testing.T, s *DiskStore) {
			target := filepath.Join(s.RequestDir, "real.json")
			if err := os.WriteFile(target, []byte(validRequest), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, s.RequestPath()); err != nil {
				t.Fatal(err)
			}
		},
		"5 KiB": func(t *testing.T, s *DiskStore) {
			writeRequestFile(t, *s, validRequest+strings.Repeat(" ", 5<<10), 0o600)
		},
		"wrong owner": func(t *testing.T, s *DiskStore) {
			writeRequestFile(t, *s, validRequest, 0o600)
			s.RequestUID++
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			s := diskStore(t)
			setup(t, &s)
			err := w.engine(t, s).Apply(t.Context())
			if CodeOf(err) != CodeRequestInvalid {
				t.Fatalf("got %v", err)
			}
			assertUntouched(t, w)
			if w.changes != 0 {
				t.Fatalf("the updater changed %d things on a refused request", w.changes)
			}
			st, found, err := s.ReadStatus()
			if err != nil || !found || st.Result != ResultFailed || st.Code != CodeRequestInvalid {
				t.Fatalf("status %+v %v %v", st, found, err)
			}
			if _, err := os.Lstat(s.RequestPath()); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the refused request is still there: %v", err)
			}
			if _, err := os.Stat(filepath.Join(s.RequestDir, "real.json")); name == "symbolic link" && err != nil {
				t.Fatalf("the file behind the link was touched: %v", err)
			}
		})
	}
}

func TestDiskStoreRoundTripsStateAndKeepsFilesPrivate(t *testing.T) {
	s := diskStore(t)
	j := Journal{Schema: JournalSchema, RequestId: testRequestID, Step: StepSwap, From: oldVersion, To: newVersion, StartedAt: time.Unix(1_700_000_000, 0).UTC()}
	if err := s.WriteJournal(j); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.ReadJournal()
	if err != nil || !found || got != j {
		t.Fatalf("journal %+v %v %v", got, found, err)
	}
	info, err := os.Stat(filepath.Join(s.StateDir, journalName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("journal mode %v %v", info, err)
	}
	if err := s.RemoveJournal(); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.ReadJournal(); found {
		t.Fatal("the journal is still there")
	}
	if err := s.AddFailed("1.1.0"); err != nil || s.AddFailed("1.1.0") != nil {
		t.Fatal("adding a failed version twice must work")
	}
	if failed, err := s.ReadFailed(); err != nil || len(failed) != 1 {
		t.Fatalf("failed %v %v", failed, err)
	}
	if err := s.WriteFeed(updatefeed.State{RootVersion: 3, ETag: "x"}); err != nil {
		t.Fatal(err)
	}
	if state, found, err := s.ReadFeed(); err != nil || !found || state.RootVersion != 3 {
		t.Fatalf("feed %+v %v %v", state, found, err)
	}
	if err := s.WriteStatus(Status{Schema: StatusSchema, Result: ResultOK}); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(s.StatusPath())
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("status mode %v %v", info, err)
	}
	entries, err := os.ReadDir(s.RequestDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tempPrefix) {
			t.Fatalf("a temporary file was left behind: %s", e.Name())
		}
	}
}

func TestDiskStoreRefusesAJournalFromAnotherSchemaOrWithExtraFields(t *testing.T) {
	s := diskStore(t)
	if err := os.MkdirAll(s.StateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"schema": `{"Schema": 9}`,
		"field":  `{"Schema": 1, "Extra": true}`,
	} {
		if err := os.WriteFile(filepath.Join(s.StateDir, journalName), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.ReadJournal(); err == nil {
			t.Fatalf("%s: a journal that does not match was accepted", name)
		}
	}
}

func TestEndToEndOnDiskForTheStateAndFakesForTheRest(t *testing.T) {
	w := newWorld(t)
	s := diskStore(t)
	writeRequestFile(t, s, validRequest, 0o600)
	w.now = time.Date(2026, 11, 3, 3, 30, 0, 0, time.UTC)
	if err := w.engine(t, s).Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, found, err := s.ReadStatus()
	if err != nil || !found || st.Result != ResultOK || st.RequestId != testRequestID {
		t.Fatalf("status %+v %v %v", st, found, err)
	}
	last, found, err := s.ReadLast()
	if err != nil || !found || last.Step != StepDone || last.ToSha256 != hashBytes(newBinary) {
		t.Fatalf("last %+v %v %v", last, found, err)
	}
	if _, found, _ := s.ReadJournal(); found {
		t.Fatal("the journal is still open")
	}
	raw, err := os.ReadFile(s.StatusPath())
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil || !bytes.Contains(raw, []byte(`"Result":"ok"`)) {
		t.Fatalf("the status file is not the documented shape: %s", raw)
	}
}

func TestAHardLinkedRequestIsReadOnceAndConsumingItLeavesTheOtherLink(t *testing.T) {
	s := diskStore(t)
	other := filepath.Join(s.RequestDir, "other-name")
	writeRequestFile(t, s, validRequest, 0o600)
	if err := os.Link(s.RequestPath(), other); err != nil {
		t.Fatal(err)
	}
	req, found, err := s.ReadRequest()
	if err != nil || !found || req.RequestId != testRequestID {
		t.Fatalf("got %+v %v %v", req, found, err)
	}
	if err := s.ConsumeRequest(testRequestID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(other); err != nil {
		t.Fatalf("consuming the request touched the other link: %v", err)
	}
	if _, found, _ := s.ReadRequest(); found {
		t.Fatal("the request is still there after it was consumed")
	}
}

func TestWriteHostReplacesTheFileAtomicallyAndReadableByTheService(t *testing.T) {
	s := diskStore(t)
	for _, doc := range []string{`{"Schema":1}`, `{"Schema":2}`} {
		if err := s.WriteHost([]byte(doc)); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(s.RequestDir, HostFileName)
	data, err := os.ReadFile(path)
	info, statErr := os.Lstat(path)
	if err != nil || statErr != nil || string(data) != `{"Schema":2}` || info.Mode().Perm() != publicFileMode {
		t.Fatalf("host file %q %v %v %v", data, info, err, statErr)
	}
	entries, err := os.ReadDir(s.RequestDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("the request folder holds %d entries after two writes: %v", len(entries), err)
	}
}

func TestHeartbeatWritesAFreshReadyFileAndEveryRunBeats(t *testing.T) {
	s := diskStore(t)
	if err := s.Heartbeat(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(s.RequestDir, HeartbeatName))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != publicFileMode {
		t.Fatalf("heartbeat %v %v", info, err)
	}
	w := newWorld(t)
	if err := apply(t, w); err != nil {
		t.Fatal(err)
	}
	if w.beats != 1 {
		t.Fatalf("the helper beat %d times in one run", w.beats)
	}
}
