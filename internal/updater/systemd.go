package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultUnit      = "dhow.service"
	systemctl        = "systemctl"
	mainPIDKey       = "MainPID"
	restartsKey      = "NRestarts"
	readyDrainBytes  = 4 << 10
	readyTimeout     = 5 * time.Second
	procExeTemplate  = "/proc/%d/exe"
	noProcess        = 0
	maxServiceFields = 16
)

type Systemd struct {
	Runner Runner
	Unit   string
}

func (s Systemd) unit() string { return cmpOr(s.Unit, DefaultUnit) }

func (s Systemd) Stop(ctx context.Context) error {
	_, err := s.Runner.Run(ctx, Command{Name: systemctl, Args: []string{"stop", "--", s.unit()}})
	return err
}

func (s Systemd) Restart(ctx context.Context) error {
	_, err := s.Runner.Run(ctx, Command{Name: systemctl, Args: []string{"restart", "--", s.unit()}})
	return err
}

func (s Systemd) show(ctx context.Context) (map[string]string, error) {
	out, err := s.Runner.Run(ctx, Command{Name: systemctl, Args: []string{"show", "--property=" + mainPIDKey, "--property=" + restartsKey, "--", s.unit()}})
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	for i, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if i >= maxServiceFields {
			break
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			fields[key] = strings.TrimSpace(value)
		}
	}
	return fields, nil
}

func (s Systemd) number(ctx context.Context, key string) (int, error) {
	fields, err := s.show(ctx)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(fields[key])
	if err != nil {
		return 0, fmt.Errorf("systemd gave no number for %s: %w", key, err)
	}
	return n, nil
}

func (s Systemd) Restarts(ctx context.Context) (int, error) { return s.number(ctx, restartsKey) }

func (s Systemd) RunningSha256(ctx context.Context) (string, error) {
	pid, err := s.number(ctx, mainPIDKey)
	if err != nil {
		return "", err
	}
	if pid == noProcess {
		return "", errors.New("the service has no running process")
	}
	return hashFile(fmt.Sprintf(procExeTemplate, pid))
}

type HTTPReady struct {
	URL    string
	Client *http.Client
}

func (h HTTPReady) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL, http.NoBody)
	if err != nil {
		return err
	}
	client := h.Client
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, readyDrainBytes))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", h.URL, resp.StatusCode)
	}
	return nil
}

type SystemdProbe struct {
	Systemd
	HTTPReady
}

type StopQuiesce struct {
	Service Service
}

func (q StopQuiesce) Quiesce(ctx context.Context) error { return q.Service.Stop(ctx) }
