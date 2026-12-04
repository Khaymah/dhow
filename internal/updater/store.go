package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	MaxStateBytes   = 1 << 20
	maxFailed       = 64
	journalName     = "journal.json"
	lastName        = "last.json"
	failedName      = "failed.json"
	feedName        = "feed.json"
	publicFileMode  = 0o644
	failedSchema    = 1
	stateDirMode    = 0o700
	failedFileLimit = 16 << 10
)

type DiskStore struct {
	RequestPath string
	StatusPath  string
	StateDir    string
	RequestUID  uint32
	OwnUID      uint32
}

type failedDoc struct {
	Schema   int      `json:"Schema"`
	Versions []string `json:"Versions"`
}

func (s DiskStore) path(name string) string { return filepath.Join(s.StateDir, name) }

func (s DiskStore) ReadRequest() (Request, bool, error) {
	data, err := readOwned(s.RequestPath, MaxRequestBytes, s.RequestUID)
	if errors.Is(err, fs.ErrNotExist) {
		return Request{}, false, nil
	}
	if err != nil {
		return Request{}, false, err
	}
	req, err := ParseRequest(data)
	return req, err == nil, err
}

func (s DiskStore) ConsumeRequest() error {
	if err := os.Remove(s.RequestPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return syncDir(filepath.Dir(s.RequestPath))
}

func (s DiskStore) readDoc(path string, limit int64, into any) (bool, error) {
	data, err := readOwned(path, limit, s.OwnUID)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return false, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return true, nil
}

func (s DiskStore) writeDoc(dir, name string, doc any, perm os.FileMode) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, stateDirMode); err != nil {
		return err
	}
	return writeAtomic(dir, name, data, perm)
}

func (s DiskStore) readJournal(name string) (Journal, bool, error) {
	var j Journal
	found, err := s.readDoc(s.path(name), MaxStateBytes, &j)
	if err != nil || !found {
		return Journal{}, false, err
	}
	if j.Schema != JournalSchema {
		return Journal{}, false, fmt.Errorf("%s has schema %d", name, j.Schema)
	}
	return j, true, nil
}

func (s DiskStore) ReadJournal() (Journal, bool, error) { return s.readJournal(journalName) }

func (s DiskStore) WriteJournal(j Journal) error {
	return s.writeDoc(s.StateDir, journalName, j, fileMode)
}

func (s DiskStore) RemoveJournal() error {
	if err := os.Remove(s.path(journalName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return syncDir(s.StateDir)
}

func (s DiskStore) ReadLast() (Journal, bool, error) { return s.readJournal(lastName) }

func (s DiskStore) WriteLast(j Journal) error { return s.writeDoc(s.StateDir, lastName, j, fileMode) }

func (s DiskStore) ReadStatus() (Status, bool, error) {
	var st Status
	found, err := s.readDoc(s.StatusPath, MaxStateBytes, &st)
	if err != nil || !found {
		return Status{}, false, err
	}
	if st.Schema != StatusSchema {
		return Status{}, false, fmt.Errorf("status has schema %d", st.Schema)
	}
	return st, true, nil
}

func (s DiskStore) WriteStatus(st Status) error {
	dir := filepath.Dir(s.StatusPath)
	return s.writeDoc(dir, filepath.Base(s.StatusPath), st, publicFileMode)
}

func (s DiskStore) ReadFailed() ([]string, error) {
	var doc failedDoc
	found, err := s.readDoc(s.path(failedName), failedFileLimit, &doc)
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
	return s.writeDoc(s.StateDir, failedName, failedDoc{Schema: failedSchema, Versions: versions}, fileMode)
}

func (s DiskStore) ReadFeed() (updatefeed.State, bool, error) {
	var state updatefeed.State
	found, err := s.readDoc(s.path(feedName), MaxStateBytes, &state)
	return state, found, err
}

func (s DiskStore) WriteFeed(state updatefeed.State) error {
	return s.writeDoc(s.StateDir, feedName, state, fileMode)
}
