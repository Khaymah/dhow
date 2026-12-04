package updates

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"syscall"
	"time"

	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	requestFileName   = "request.json"
	statusFileName    = "status.json"
	heartbeatFileName = "helper-ready"
	HeartbeatMaxAge   = 3 * time.Hour
	RequestLifetime   = time.Hour
	stagingDirName    = "staging"
	requestSchema     = 1
	statusSchema      = 1
	reasonUser        = "user"
	maxStatusBytes    = 64 << 10
	maxHelperCommands = 8
	maxCommandBytes   = 160
	requestFileMode   = 0o600
	stagingDirMode    = 0o700
	tempNameBytes     = 8
	RollbackCommand   = "sudo dhow-server update rollback"
	RollbackKeep      = 7 * 24 * time.Hour

	resultRunning        = "running"
	resultOK             = "ok"
	resultFailed         = "failed"
	resultRolledBack     = "rolled_back"
	resultNeedsAttention = "NEEDS_ATTENTION"
)

var (
	ErrRequestWaiting = errors.New("a request is already waiting for the update helper")
	ErrHelperStatus   = errors.New("the update helper status is not valid")

	stepPattern = regexp.MustCompile(`^[a-z_]{1,32}$`)
	codePattern = regexp.MustCompile(`^[A-Z0-9_]{0,48}$`)
)

type HelperRequest struct {
	Schema    int       `json:"Schema"`
	RequestId string    `json:"RequestId"`
	Version   string    `json:"Version"`
	Reason    string    `json:"Reason"`
	NotAfter  time.Time `json:"NotAfter,omitzero"`
}

type HelperStatus struct {
	Schema           int       `json:"Schema"`
	RequestId        string    `json:"RequestId"`
	Step             string    `json:"Step"`
	Result           string    `json:"Result"`
	Code             string    `json:"Code"`
	Message          string    `json:"Message"`
	From             string    `json:"From"`
	To               string    `json:"To"`
	DatabaseRestored bool      `json:"DatabaseRestored"`
	Commands         []string  `json:"Commands"`
	StartedAt        time.Time `json:"StartedAt"`
	FinishedAt       time.Time `json:"FinishedAt,omitzero"`
}

type Helper interface {
	Available() bool
	Waiting() (bool, error)
	Submit(req HelperRequest) error
	Status() (HelperStatus, bool, error)
}

type FileHelper struct {
	Dir        string
	TrustedUID uint32
	Now        func() time.Time
}

func NewRequest(id, version string, now time.Time) HelperRequest {
	return HelperRequest{
		Schema: requestSchema, RequestId: id, Version: version, Reason: reasonUser,
		NotAfter: now.UTC().Add(RequestLifetime).Truncate(time.Second),
	}
}

func (h FileHelper) clock() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h FileHelper) ownedByTrusted(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == h.TrustedUID
}

func (h FileHelper) Available() bool {
	root, err := h.open()
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(heartbeatFileName)
	if err != nil || !info.Mode().IsRegular() || !h.ownedByTrusted(info) {
		return false
	}
	age := h.clock().Sub(info.ModTime())
	return age >= 0 && age <= HeartbeatMaxAge
}

func (h FileHelper) open() (*os.Root, error) { return os.OpenRoot(h.Dir) }

func (h FileHelper) Waiting() (waiting bool, err error) {
	root, err := h.open()
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	_, err = root.Lstat(requestFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (h FileHelper) Submit(req HelperRequest) (err error) {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	root, err := h.open()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err := root.Mkdir(stagingDirName, stagingDirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	name := stagingDirName + "/" + req.RequestId
	tmp, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, requestFileMode)
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if werr == nil {
		werr = tmp.Sync()
	}
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	linkErr := root.Link(name, requestFileName)
	removeErr := root.Remove(name)
	if errors.Is(linkErr, fs.ErrExist) {
		return errors.Join(ErrRequestWaiting, removeErr)
	}
	return errors.Join(linkErr, removeErr)
}

func (h FileHelper) readTrusted(name string) (data []byte, found bool, err error) {
	root, err := h.open()
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 || info.Size() > maxStatusBytes {
		return nil, false, fmt.Errorf("%w: it is not a plain file of at most %d bytes that others cannot write", ErrHelperStatus, maxStatusBytes)
	}
	if !h.ownedByTrusted(info) {
		return nil, false, fmt.Errorf("%w: it is not owned by the update helper", ErrHelperStatus)
	}
	data, err = io.ReadAll(io.LimitReader(f, maxStatusBytes+1))
	return data, err == nil, err
}

func (h FileHelper) Status() (HelperStatus, bool, error) {
	data, found, err := h.readTrusted(statusFileName)
	if err != nil || !found {
		return HelperStatus{}, false, err
	}
	st, err := parseStatus(data)
	return st, err == nil, err
}

type HostState int

const (
	HostNotApplicable HostState = iota
	HostMissing
	HostReported
)

type HostReporter interface {
	Host() (installer.HostFacts, HostState, error)
}

func (h FileHelper) Host() (installer.HostFacts, HostState, error) {
	root, err := h.open()
	if errors.Is(err, fs.ErrNotExist) {
		return installer.HostFacts{}, HostNotApplicable, nil
	}
	if err != nil {
		return installer.HostFacts{}, HostMissing, err
	}
	if err := root.Close(); err != nil {
		return installer.HostFacts{}, HostMissing, err
	}
	data, found, err := h.readTrusted(installer.HostFactsFile)
	if err != nil || !found {
		return installer.HostFacts{}, HostMissing, err
	}
	facts, err := installer.ParseHostFacts(data)
	if err != nil {
		return installer.HostFacts{}, HostMissing, err
	}
	return facts, HostReported, nil
}

func parseStatus(data []byte) (HelperStatus, error) {
	if len(data) > maxStatusBytes {
		return HelperStatus{}, fmt.Errorf("%w: too large", ErrHelperStatus)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var st HelperStatus
	if err := dec.Decode(&st); err != nil {
		return HelperStatus{}, fmt.Errorf("%w: %w", ErrHelperStatus, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return HelperStatus{}, fmt.Errorf("%w: data after the document", ErrHelperStatus)
	}
	if err := st.validate(); err != nil {
		return HelperStatus{}, fmt.Errorf("%w: %w", ErrHelperStatus, err)
	}
	return st, nil
}

func (s HelperStatus) validate() error {
	switch {
	case s.Schema != statusSchema:
		return fmt.Errorf("schema %d", s.Schema)
	case s.Result != resultRunning && s.Result != resultOK && s.Result != resultFailed && s.Result != resultRolledBack && s.Result != resultNeedsAttention:
		return errors.New("unknown result")
	case !stepPattern.MatchString(s.Step), !codePattern.MatchString(s.Code):
		return errors.New("a step or a code is not in the expected form")
	case len(s.Commands) > maxHelperCommands:
		return errors.New("too many commands")
	}
	for _, v := range []string{s.From, s.To} {
		if v == "" {
			continue
		}
		if _, err := updatefeed.CompareVersions(v, v); err != nil {
			return errors.New("a version is not a semantic version")
		}
	}
	for _, c := range s.Commands {
		if len(c) > maxCommandBytes || !printable(c) {
			return errors.New("a command is too long or not printable")
		}
	}
	return nil
}

func printable(v string) bool {
	for _, r := range v {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return true
}
