package stack

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Khaymah/dhow/apps/plugins/deploy-compose/internal/policy"
	"github.com/Khaymah/dhow/internal/deployrelease"
)

const (
	CodeForeign    = "COMPOSE_PROJECT_FOREIGN"
	CodeUnverified = "COMPOSE_PROJECT_UNVERIFIED"

	projectLabel  = "com.docker.compose.project"
	listLimit     = 30 * time.Second
	listCapBytes  = 60 << 10
	idFieldLength = 64
)

func (a *Activator) listArgs() []string {
	return []string{
		"docker", "ps", "--all", "--filter=label=" + projectLabel + "=" + a.Project,
		"--format={{.ID}} {{.Label \"" + policy.OwnerLabel + "\"}}",
	}
}

func CheckOwner(output []byte, target string) error {
	if !policy.ValidOwner(target) {
		return &policy.Violation{Code: CodeUnverified, Detail: "the target that owns the project is not known"}
	}
	if len(output) >= listCapBytes {
		return &policy.Violation{Code: CodeUnverified, Detail: "the project has too many containers to check their owner, so nothing was started or removed"}
	}
	for _, line := range strings.Split(string(bytes.TrimRight(output, "\r\n")), "\n") {
		if line == "" {
			continue
		}
		id, owner, found := strings.Cut(strings.TrimRight(line, "\r"), " ")
		if !found || id == "" || len(id) > idFieldLength {
			return &policy.Violation{Code: CodeUnverified, Detail: "the list of containers of the project cannot be read, so nothing was started or removed"}
		}
		if owner != "" && owner != target {
			return &policy.Violation{Code: CodeForeign, Detail: "a container of this project on the server belongs to another target, so nothing was started or removed"}
		}
	}
	return nil
}

func (a *Activator) checkOwner(ctx context.Context, r deployrelease.Remote) error {
	home, err := a.home(ctx, r)
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, listLimit)
	defer cancel()
	res, err := r.Exec(cctx, append(Isolated(home), a.listArgs()...))
	if err != nil {
		return fmt.Errorf("%w: docker ps: %w", ErrCommand, err)
	}
	if res.ExitCode != 0 {
		return refusal(&policy.Violation{Code: CodeUnverified, Detail: "the containers of the project cannot be listed, so nothing was started or removed"})
	}
	if err := CheckOwner(res.Output, a.TargetID); err != nil {
		return refusal(err)
	}
	return nil
}
