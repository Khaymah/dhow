package migrate

import (
	lint "github.com/Khaymah/dhow/apps/cli/internal/Lint"
	"github.com/Khaymah/dhow/internal/pipelinespec"
)

type Status string

const (
	StatusCurrent     Status = "current"
	StatusNeeded      Status = "needed"
	StatusUnsupported Status = "unsupported"
	StatusInvalid     Status = "invalid"
)

type Result struct {
	Path    string
	Status  Status
	Version int
}

type Window struct {
	Current int
	Oldest  int
}

func CurrentWindow() Window {
	return Window{Current: pipelinespec.SupportedVersion, Oldest: pipelinespec.OldestSupportedVersion}
}

func File(path string, window Window) (Result, error) {
	src, err := lint.Read(path)
	if err != nil {
		return Result{Path: path}, err
	}
	return Source(path, src, window), nil
}

func Source(path string, src []byte, window Window) Result {
	spec, _ := pipelinespec.Parse(src)
	if spec == nil {
		return Result{Path: path, Status: StatusInvalid}
	}
	res := Result{Path: path, Version: spec.Version}
	switch pipelinespec.VersionVerdict(spec.Version, window.Current, window.Oldest) {
	case "":
		res.Status = StatusCurrent
	case pipelinespec.CodeVersionDeprecated:
		res.Status = StatusNeeded
	default:
		res.Status = StatusUnsupported
	}
	return res
}
