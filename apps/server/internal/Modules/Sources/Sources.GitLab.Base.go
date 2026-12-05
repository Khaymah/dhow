package sources

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"regexp"
	"strings"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	"github.com/Khaymah/dhow/internal/gitsource"
)

const (
	fieldBaseURL    = "BaseUrl"
	fieldProject    = "Project"
	fieldClient     = "ClientId"
	fieldCredential = "ClientSecret"

	baseURLMax = 2048
	pkceLabel  = "dhow-gitlab-pkce"
)

var (
	basePathPattern = regexp.MustCompile(`^(/[A-Za-z0-9][A-Za-z0-9._~-]*)*$`)
	projectPattern  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*(/[A-Za-z0-9_][A-Za-z0-9._-]*)*$`)
	numberPattern   = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
)

type gitlabBase struct {
	URL  string
	Host string
}

func normalizeBase(raw string) (gitlabBase, *apperrors.AppError) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > baseURLMax || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" ||
		u.Fragment != "" || u.ForceQuery || strings.Contains(u.Path, "..") {
		return gitlabBase{}, invalid(fieldBaseURL)
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if !basePathPattern.MatchString(path) {
		return gitlabBase{}, invalid(fieldBaseURL)
	}
	host := strings.ToLower(u.Host)
	if _, err := gitsource.Parse("https://" + host + "/a/b.git"); err != nil {
		return gitlabBase{}, invalid(fieldBaseURL)
	}
	return gitlabBase{URL: "https://" + host + path, Host: strings.ToLower(u.Hostname())}, nil
}

func checkProject(raw string) (string, *apperrors.AppError) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > config.GitLabPathMax || strings.HasSuffix(raw, ".git") ||
		(!numberPattern.MatchString(raw) && !projectPattern.MatchString(raw)) {
		return "", invalid(fieldProject)
	}
	return raw, nil
}

func pkceVerifier(secret []byte, state string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(pkceLabel))
	mac.Write([]byte{0})
	mac.Write([]byte(state))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Service) redirectURI() string { return s.publicURL + config.GitLabCallbackPath }
