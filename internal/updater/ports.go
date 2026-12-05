package updater

import (
	"context"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

type Locker interface {
	Lock(ctx context.Context) (unlock func() error, err error)
}

type Source interface {
	Release(ctx context.Context, version string) (updatefeed.Release, error)
	Archive(ctx context.Context, rel updatefeed.Release, artifact updatefeed.Artifact) ([]byte, error)
}

type Store interface {
	Verify() error
	ReadRequest() (Request, bool, error)
	ConsumeRequest(requestID string) error
	ReadJournal() (Journal, bool, error)
	WriteJournal(j Journal) error
	RemoveJournal() error
	ReadLast() (Journal, bool, error)
	WriteLast(j Journal) error
	ReadStatus() (Status, bool, error)
	WriteStatus(s Status) error
	ReadFailed() ([]string, error)
	AddFailed(version string) error
	Heartbeat() error
	ReadPace() (time.Time, error)
	WritePace(at time.Time) error
	ReadFeed() (updatefeed.State, bool, error)
	WriteFeed(state updatefeed.State) error
}

type Files interface {
	Verify() error
	FreeBytes() (uint64, error)
	Stage(name string, data []byte) (path string, err error)
	ClearStage() error
	PrepareDryRun(binary, backup string) (workDir, binaryOut, backupOut string, err error)
	KeepBackup(path string) (string, error)
	Hash(path string) (string, error)
	SavePrevious(installed, version string) (path string, err error)
	Install(src, dst string) error
	PrunePrevious(olderThan time.Time, keep ...string) error
}

type Tools interface {
	Database(ctx context.Context) (DatabaseInfo, error)
	DumpMajor(ctx context.Context) (int, error)
	BackupCreate(ctx context.Context, binary string, keep int) (path string, err error)
	DryRun(ctx context.Context, binary, backup, workDir string) error
	BackupRestore(ctx context.Context, binary, backup string) error
}

type Service interface {
	Stop(ctx context.Context) error
	Restart(ctx context.Context) error
}

type Probe interface {
	Ready(ctx context.Context) error
	Restarts(ctx context.Context) (int, error)
	RunningSha256(ctx context.Context) (string, error)
}

type Quiescer interface {
	Quiesce(ctx context.Context) error
}

type DatabaseInfo struct {
	Major int
	Bytes int64
}
