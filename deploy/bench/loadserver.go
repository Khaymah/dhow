package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	serverReadyTimeout = 2 * time.Minute
	serverStopTimeout  = 30 * time.Second
	clockTicksPerSec   = 100
	statCPUFieldOffset = 11
	logTailBytes       = 4096
)

type localServer struct {
	Binary      string
	DatabaseURL string
	Work        string
	Port        int
	Extra       map[string]string
	cmd         *exec.Cmd
	done        chan struct{}
	exitErr     error
	exited      bool
	mu          sync.Mutex
	logPath     string
}

func (s *localServer) BaseURL() string { return "http://127.0.0.1:" + strconv.Itoa(s.Port) }

func (s *localServer) Pid() int { return s.cmd.Process.Pid }

func randomSecret(n int) (string, error) { return randomHex(n) }

func writeLocalKeyring(dir string) (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create the keyring directory: %w", err)
	}
	path := filepath.Join(dir, "dhow-keyring")
	if err := os.WriteFile(path, []byte("kek 1 "+base64.RawURLEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write the keyring: %w", err)
	}
	return path, nil
}

func (s *localServer) environment(secret, keyring string) []string {
	env := map[string]string{
		"PATH":                         os.Getenv("PATH"),
		"HOME":                         s.Work,
		"DHOW_DEV":                     "true",
		"DHOW_DATABASE_URL":            s.DatabaseURL,
		"DHOW_SECRET_KEY":              secret,
		"DHOW_KEYRING_FILE":            keyring,
		"DHOW_PUBLIC_URL":              publicURL,
		"DHOW_LISTEN_ADDR":             "127.0.0.1:" + strconv.Itoa(s.Port),
		"DHOW_BREACHED_PASSWORD_CHECK": "false",
		"DHOW_TRUSTED_PROXIES":         "127.0.0.0/8",
		"DHOW_RATE_LIMIT_PUBLIC":       "100000",
		"DHOW_RATE_LIMIT_INVITES_USER": "100000",
		"DHOW_RATE_LIMIT_INVITES_ORG":  "100000",
	}
	for k, v := range s.Extra {
		env[k] = v
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

func (s *localServer) Start(ctx context.Context) error {
	if err := os.MkdirAll(s.Work, 0o700); err != nil {
		return err
	}
	secret, err := randomSecret(32)
	if err != nil {
		return err
	}
	keyring, err := writeLocalKeyring(filepath.Join(s.Work, "keyring"))
	if err != nil {
		return err
	}
	s.logPath = filepath.Join(s.Work, "server.log")
	logFile, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command(s.Binary) //nolint:gosec,noctx // The server binary the operator named, with no arguments; it is stopped with SIGTERM, not a context.
	cmd.Env = s.environment(secret, keyring)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start %s: %w", s.Binary, err)
	}
	s.cmd = cmd
	s.done = make(chan struct{})
	go func() {
		err := cmd.Wait()
		_ = logFile.Close()
		s.mu.Lock()
		s.exited, s.exitErr = true, err
		s.mu.Unlock()
		close(s.done)
	}()
	return s.waitListening(ctx)
}

func (s *localServer) waitListening(ctx context.Context) error {
	deadline := time.Now().Add(serverReadyTimeout)
	for time.Now().Before(deadline) {
		if err := s.Alive(); err != nil {
			return fmt.Errorf("%w: %s", err, s.LogTail())
		}
		if strings.Contains(s.logText(), `"msg":"listening"`) {
			return nil
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return err
		}
	}
	return fmt.Errorf("the server did not start listening in %s: %s", serverReadyTimeout, s.LogTail())
}

func (s *localServer) Alive() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited && s.exitErr != nil {
		return fmt.Errorf("the server exited: %w", s.exitErr)
	}
	if s.exited {
		return errors.New("the server exited")
	}
	return nil
}

func (s *localServer) logText() string {
	raw, err := os.ReadFile(s.logPath)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (s *localServer) LogTail() string {
	text := strings.TrimSpace(s.logText())
	if len(text) > logTailBytes {
		text = text[len(text)-logTailBytes:]
	}
	return text
}

func (s *localServer) SetupToken(ctx context.Context) (string, error) {
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if m := setupLinkRe.FindAllStringSubmatch(s.logText(), -1); len(m) > 0 {
			return m[len(m)-1][1], nil
		}
		if err := sleep(ctx, time.Second); err != nil {
			return "", err
		}
	}
	return "", errors.New("no setup link in the server log after a minute")
}

func (s *localServer) Memory() (rss, hwm uint64, err error) { return procMemory(s.Pid()) }

func (s *localServer) CPUSeconds() (float64, error) {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(s.Pid()), "stat"))
	if err != nil {
		return 0, err
	}
	return parseStatCPU(string(raw))
}

func parseStatCPU(stat string) (float64, error) {
	end := strings.LastIndex(stat, ")")
	if end < 0 {
		return 0, errors.New("the stat line has no command name")
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) <= statCPUFieldOffset+1 {
		return 0, errors.New("the stat line is too short")
	}
	user, err := strconv.ParseUint(fields[statCPUFieldOffset], 10, 64)
	if err != nil {
		return 0, err
	}
	system, err := strconv.ParseUint(fields[statCPUFieldOffset+1], 10, 64)
	if err != nil {
		return 0, err
	}
	return float64(user+system) / clockTicksPerSec, nil
}

func (s *localServer) CrashSigns() []string {
	text := s.logText()
	var out []string
	for _, sign := range []string{"panic:", "fatal error:", "goroutine 1 [", `"msg":"panic`, "runtime error"} {
		if strings.Contains(text, sign) {
			out = append(out, sign)
		}
	}
	return out
}

func (s *localServer) ErrorLines() int {
	return strings.Count(s.logText(), `"level":"ERROR"`)
}

func (s *localServer) Stop() {
	if s.cmd == nil || s.Alive() != nil {
		return
	}
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-time.After(serverStopTimeout):
		_ = s.cmd.Process.Kill()
		<-s.done
	case <-s.done:
	}
}
