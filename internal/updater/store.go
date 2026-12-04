package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	MaxStateBytes   = 1 << 20
	maxFailed       = 64
	requestName     = "request.json"
	rejectedName    = "request.json.rejected"
	statusName      = "status.json"
	journalName     = "journal.json"
	lastName        = "last.json"
	failedName      = "failed.json"
	feedName        = "feed.json"
	paceName        = "pace.json"
	HeartbeatName   = "helper-ready"
	HostFileName    = "host.json"
	paceSchema      = 1
	paceFileLimit   = 1 << 10
	publicFileMode  = 0o644
	failedSchema    = 1
	failedFileLimit = 16 << 10
	requestDirDeny  = 0o022
)

type DiskStore struct {
	RequestDir string
	StateDir   string
	RequestUID uint32
	OwnUID     uint32
	TrustFrom  string
	MotdPath   string
}

type failedDoc struct {
	Schema   int      `json:"Schema"`
	Versions []string `json:"Versions"`
}

func (s DiskStore) Verify() error {
	if err := verifyPrivateDir(s.StateDir, s.OwnUID, s.TrustFrom); err != nil {
		return err
	}
	return checkOwnedDir(s.RequestDir, []uint32{s.RequestUID, s.OwnUID}, requestDirDeny)
}

func inDir(dir string, fn func(root *os.Root) error) (err error) {
	root, err := openRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return fn(root)
}

func (s DiskStore) ReadRequest() (Request, bool, error) {
	var req Request
	found := false
	err := inDir(s.RequestDir, func(root *os.Root) error {
		data, err := readOwned(root, requestName, MaxRequestBytes, s.RequestUID)
		if err != nil {
			return err
		}
		if req, err = ParseRequest(data); err != nil {
			return err
		}
		found = true
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return Request{}, false, nil
	}
	return req, found, err
}

func (s DiskStore) ConsumeRequest(requestID string) error {
	err := inDir(s.RequestDir, func(root *os.Root) error {
		info, err := root.Lstat(requestName)
		if err != nil {
			return err
		}
		if requestID != "" && info.Mode().IsRegular() {
			if data, err := readOwned(root, requestName, MaxRequestBytes, s.RequestUID); err == nil {
				if current, err := ParseRequest(data); err == nil && current.RequestId != requestID {
					return nil
				}
			}
		}
		if info.IsDir() {
			if err := errors.Join(root.RemoveAll(rejectedName), root.Rename(requestName, rejectedName)); err != nil {
				return err
			}
		} else if err := root.Remove(requestName); err != nil {
			return err
		}
		return syncRoot(root)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func readDoc(root *os.Root, name string, uid uint32, limit int64, into any) (bool, error) {
	data, err := readOwned(root, name, limit, uid)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return false, fmt.Errorf("read %s: %w", name, err)
	}
	return true, nil
}

func (s DiskStore) read(name string, limit int64, into any) (found bool, err error) {
	err = inDir(s.StateDir, func(root *os.Root) error {
		var rerr error
		found, rerr = readDoc(root, name, s.OwnUID, limit, into)
		return rerr
	})
	return found, err
}

func (s DiskStore) write(name string, doc any) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return inDir(s.StateDir, func(root *os.Root) error { return writeAtomic(root, name, data, fileMode) })
}

func (s DiskStore) readJournal(name string) (Journal, bool, error) {
	var j Journal
	found, err := s.read(name, MaxStateBytes, &j)
	if err != nil || !found {
		return Journal{}, false, err
	}
	if j.Schema != JournalSchema {
		return Journal{}, false, fmt.Errorf("%s has schema %d", name, j.Schema)
	}
	return j, true, nil
}

func (s DiskStore) ReadJournal() (Journal, bool, error) { return s.readJournal(journalName) }

func (s DiskStore) WriteJournal(j Journal) error { return s.write(journalName, j) }

func (s DiskStore) RemoveJournal() error {
	return inDir(s.StateDir, func(root *os.Root) error {
		if err := root.Remove(journalName); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return syncRoot(root)
	})
}

func (s DiskStore) ReadLast() (Journal, bool, error) { return s.readJournal(lastName) }

func (s DiskStore) WriteLast(j Journal) error { return s.write(lastName, j) }

func (s DiskStore) ReadStatus() (Status, bool, error) {
	var st Status
	var found bool
	err := inDir(s.RequestDir, func(root *os.Root) error {
		var rerr error
		found, rerr = readDoc(root, statusName, s.OwnUID, MaxStateBytes, &st)
		return rerr
	})
	if errors.Is(err, fs.ErrNotExist) {
		return Status{}, false, nil
	}
	if err != nil || !found {
		return Status{}, false, err
	}
	if st.Schema != StatusSchema {
		return Status{}, false, fmt.Errorf("status has schema %d", st.Schema)
	}
	return st, true, nil
}

func (s DiskStore) WriteStatus(st Status) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := inDir(s.RequestDir, func(root *os.Root) error { return writeAtomic(root, statusName, data, publicFileMode) }); err != nil {
		return err
	}
	s.noteMotd(st)
	return nil
}

func (s DiskStore) ReadFailed() ([]string, error) {
	var doc failedDoc
	found, err := s.read(failedName, failedFileLimit, &doc)
	if err != nil || !found {
		return nil, err
	}
	return doc.Versions, nil
}

func (s DiskStore) AddFailed(version string) error {
	versions, err := s.ReadFailed()
	if err != nil {
		return err
	}
	if slices.Contains(versions, version) {
		return nil
	}
	versions = append(versions, version)
	if len(versions) > maxFailed {
		versions = versions[len(versions)-maxFailed:]
	}
	return s.write(failedName, failedDoc{Schema: failedSchema, Versions: versions})
}

type paceDoc struct {
	Schema int       `json:"Schema"`
	At     time.Time `json:"At"`
}

func (s DiskStore) Heartbeat() error {
	return inDir(s.RequestDir, func(root *os.Root) error { return writeAtomic(root, HeartbeatName, []byte("ready\n"), publicFileMode) })
}

func (s DiskStore) WriteHost(data []byte) error {
	return inDir(s.RequestDir, func(root *os.Root) error { return writeAtomic(root, HostFileName, data, publicFileMode) })
}

func (s DiskStore) ReadPace() (time.Time, error) {
	var doc paceDoc
	if _, err := s.read(paceName, paceFileLimit, &doc); err != nil {
		return time.Time{}, err
	}
	return doc.At, nil
}

func (s DiskStore) WritePace(at time.Time) error {
	return s.write(paceName, paceDoc{Schema: paceSchema, At: at.UTC()})
}

func (s DiskStore) ReadFeed() (updatefeed.State, bool, error) {
	var state updatefeed.State
	found, err := s.read(feedName, MaxStateBytes, &state)
	return state, found, err
}

func (s DiskStore) WriteFeed(state updatefeed.State) error { return s.write(feedName, state) }
