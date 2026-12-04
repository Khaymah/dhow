package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	apiPrefix      = "/api/v1"
	cookieName     = "__Host-dhow_session"
	csrfHeader     = "X-CSRF-Token"
	totpPeriod     = 30
	totpDigits     = 6
	requestTimeout = 20 * time.Second
	pollEvery      = 5 * time.Second
	stateMode      = 0o600
	ownerEmail     = "owner@example.com"
	ownerPassword  = "an updater e2e password 2026"
	maxBody        = 1 << 20
	rateLimited    = "RATE_LIMITED"
)

type session struct {
	Cookie string `json:"Cookie"`
	Csrf   string `json:"Csrf"`
	Secret string `json:"Secret"`
}

type api struct {
	base   string
	origin string
	client *http.Client
	state  session
	pause  time.Duration
}

type envelope struct {
	Success bool            `json:"Success"`
	Data    json.RawMessage `json:"Data"`
	Error   *struct {
		Code string `json:"Code"`
	} `json:"Error"`
}

func (a *api) call(method, path string, body any) (envelope, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return envelope{}, fmt.Errorf("encode the request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, a.base+apiPrefix+path, reader)
	if err != nil {
		return envelope{}, fmt.Errorf("build the request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", a.origin)
	if a.state.Cookie != "" {
		req.Header.Set("Cookie", cookieName+"="+a.state.Cookie)
		req.Header.Set(csrfHeader, a.state.Csrf)
	}
	res, err := a.client.Do(req)
	if err != nil {
		return envelope{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return envelope{}, fmt.Errorf("read the response: %w", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return envelope{}, fmt.Errorf("%s %s answered %d: %s", method, path, res.StatusCode, raw)
	}
	if !env.Success {
		code := ""
		if env.Error != nil {
			code = env.Error.Code
		}
		return env, fmt.Errorf("%s %s answered %d %s", method, path, res.StatusCode, code)
	}
	if v := res.Header.Get("Set-Cookie"); strings.HasPrefix(v, cookieName+"=") {
		value, _, _ := strings.Cut(strings.TrimPrefix(v, cookieName+"="), ";")
		a.state.Cookie = value
	}
	return env, nil
}

func totp(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(1)
	for range totpDigits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", totpDigits, value%mod)
}

func (a *api) freshFactor(after int64) (map[string]any, error) {
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(a.state.Secret)
	if err != nil {
		return nil, fmt.Errorf("decode the stored secret: %w", err)
	}
	step := time.Now().Unix() / totpPeriod
	for step <= after {
		time.Sleep(time.Second)
		step = time.Now().Unix() / totpPeriod
	}
	return map[string]any{"Method": "totp", "Code": totp(secret, step)}, nil
}

func (a *api) save(path string) error {
	raw, err := json.Marshal(a.state)
	if err != nil {
		return fmt.Errorf("encode the state: %w", err)
	}
	return os.WriteFile(path, raw, stateMode)
}

func load(path, base, origin string) (*api, error) {
	a := &api{base: base, origin: origin, client: &http.Client{Timeout: requestTimeout}, pause: pollEvery}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the state: %w", err)
	}
	return a, json.Unmarshal(raw, &a.state)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "driver: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: driver enroll|check|apply|status|wait [flags]")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	base := fs.String("base", "http://127.0.0.1:8080", "the server address")
	origin := fs.String("origin", "https://dhow.test", "the public URL the server was configured with")
	stateFile := fs.String("state", "/root/driver-state.json", "where the session is kept")
	token := fs.String("token", "", "the first-run setup token")
	version := fs.String("version", "", "the version to apply")
	want := fs.String("want", "", "the Apply.State to wait for")
	timeout := fs.Duration("timeout", 10*time.Minute, "how long to wait")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	a, err := load(*stateFile, *base, *origin)
	if err != nil {
		return err
	}
	switch args[0] {
	case "enroll":
		return a.enroll(*token, *stateFile)
	case "check":
		return a.show(a.check(*timeout))
	case "apply":
		return a.apply(*version)
	case "status":
		return a.show(a.call(http.MethodGet, "/system/updates", nil))
	case "wait":
		return a.wait(*want, *timeout)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func (a *api) check(timeout time.Duration) (envelope, error) {
	deadline := time.Now().Add(timeout)
	for {
		env, err := a.call(http.MethodPost, "/system/updates/check", nil)
		if err == nil || env.Error == nil || env.Error.Code != rateLimited || time.Now().After(deadline) {
			return env, err
		}
		time.Sleep(a.pause)
	}
}

func (a *api) show(env envelope, err error) error {
	if err != nil {
		return err
	}
	fmt.Println(string(env.Data))
	return nil
}

func (a *api) enroll(token, stateFile string) error {
	if _, err := a.call(http.MethodPost, "/setup", map[string]any{
		"SetupToken": token, "OwnerName": "Updater Owner", "Email": ownerEmail, "Password": ownerPassword,
		"OrganizationName": "Updater E2E", "OrganizationSlug": "updater-e2e",
	}); err != nil {
		return err
	}
	env, err := a.call(http.MethodPost, "/sessions", map[string]string{"Email": ownerEmail, "Password": ownerPassword})
	if err != nil {
		return err
	}
	var login struct{ CsrfToken string }
	if err := json.Unmarshal(env.Data, &login); err != nil {
		return fmt.Errorf("read the login answer: %w", err)
	}
	a.state.Csrf = login.CsrfToken
	env, err = a.call(http.MethodPost, "/me/totp", nil)
	if err != nil {
		return err
	}
	var started struct{ Secret string }
	if err := json.Unmarshal(env.Data, &started); err != nil {
		return fmt.Errorf("read the TOTP secret: %w", err)
	}
	a.state.Secret = started.Secret
	factor, err := a.freshFactor(0)
	if err != nil {
		return err
	}
	if _, err := a.call(http.MethodPost, "/me/totp/confirm", map[string]any{
		"Code": factor["Code"], "CurrentFactor": map[string]any{"Method": "password", "Password": ownerPassword},
	}); err != nil {
		return err
	}
	return a.save(stateFile)
}

func (a *api) apply(version string) error {
	if version == "" {
		return errors.New("apply needs -version")
	}
	factor, err := a.freshFactor(time.Now().Unix()/totpPeriod + 1)
	if err != nil {
		return err
	}
	return a.show(a.call(http.MethodPost, "/system/updates/apply", map[string]any{"Version": version, "CurrentFactor": factor}))
}

func (a *api) wait(want string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		env, err := a.call(http.MethodGet, "/system/updates", nil)
		if err == nil {
			var s struct{ Apply struct{ State string } }
			if json.Unmarshal(env.Data, &s) == nil && s.Apply.State == want {
				fmt.Println(string(env.Data))
				return nil
			}
		}
		time.Sleep(pollEvery)
	}
	return fmt.Errorf("the update did not reach %q within %s", want, timeout)
}
