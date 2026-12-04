package updatefeed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Khaymah/dhow/internal/netguard"
)

const (
	DefaultMetadataURL = "https://khaymah.github.io/dhow/updates/"
	DefaultTargetsURL  = "https://github.com/Khaymah/dhow/releases/download/"
	UserAgent          = "Dhow"
	AcceptType         = "application/json"
	RequestTimeout     = 30 * time.Second
	MinTransferRate    = 64 << 10
	maxRedirects       = 3
)

var (
	namePart      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	redirectHosts = []string{
		"github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com",
		"github-releases.githubusercontent.com",
	}
)

type Document struct {
	Body        []byte
	ETag        string
	Date        time.Time
	NotModified bool
}

type Source interface {
	Fetch(ctx context.Context, name string, limit int64, etag string) (Document, error)
}

type NetworkOptions struct {
	Allowed   []netip.Prefix
	AllowHTTP bool
	Lookup    netguard.Lookup
	Dial      netguard.DialFunc
	Proxy     *url.URL
}

func (n NetworkOptions) dialer() netguard.Dialer {
	return netguard.Dialer{Policy: netguard.Policy{Allowed: n.Allowed}, Lookup: n.Lookup, Dial: n.Dial, Timeout: RequestTimeout}
}

func (n NetworkOptions) client() *http.Client {
	return n.dialer().HTTPClient(netguard.ClientOptions{AllowHTTP: n.AllowHTTP, Proxy: n.Proxy, DisableCompression: true})
}

func MetadataClient(n NetworkOptions) *http.Client { return n.client() }

func TargetsClient(n NetworkOptions) *http.Client {
	client := n.client()
	client.Timeout = 0
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return netguard.ErrRedirect
		}
		if req.URL.Scheme != "https" || !slices.Contains(redirectHosts, req.URL.Hostname()) {
			return netguard.ErrRedirect
		}
		return nil
	}
	return client
}

type HTTPSource struct {
	Base   string
	Client *http.Client
}

func NewHTTPSource(base string, client *http.Client, allowHTTP bool) (HTTPSource, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return HTTPSource{}, fmt.Errorf("%w: the feed address is not a plain URL", ErrMalformed)
	}
	if u.Scheme != "https" && (!allowHTTP || u.Scheme != "http") {
		return HTTPSource{}, fmt.Errorf("%w: the feed address must use https", ErrMalformed)
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return HTTPSource{Base: base, Client: client}, nil
}

func validName(name string) bool {
	if name == "" || len(name) > 256 {
		return false
	}
	return !slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool {
		return part == ".." || !namePart.MatchString(part)
	})
}

func (s HTTPSource) Fetch(ctx context.Context, name string, limit int64, etag string) (Document, error) {
	if !validName(name) {
		return Document{}, fmt.Errorf("%w: %q is not a feed file name", ErrMalformed, name)
	}
	ctx, cancel := context.WithTimeout(ctx, FetchTimeout(limit))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+name, nil)
	if err != nil {
		return Document{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", AcceptType)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return Document{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	return readResponse(resp, limit, etag != "")
}

func readResponse(resp *http.Response, limit int64, conditional bool) (Document, error) {
	switch {
	case resp.StatusCode == http.StatusNotModified && conditional:
		return Document{NotModified: true, ETag: resp.Header.Get("ETag")}, nil
	case resp.StatusCode == http.StatusNotFound:
		return Document{}, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return Document{}, &StatusError{Status: resp.StatusCode, RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	case resp.ContentLength > limit:
		return Document{}, fmt.Errorf("%w: the server announced %d bytes", ErrTooLarge, resp.ContentLength)
	}
	body, err := readLimited(resp.Body, limit)
	switch {
	case errors.Is(err, ErrTooLarge):
		return Document{}, fmt.Errorf("%w: the body is longer than %d bytes", ErrTooLarge, limit)
	case err != nil:
		return Document{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	date, _ := http.ParseTime(resp.Header.Get("Date"))
	return Document{Body: body, ETag: resp.Header.Get("ETag"), Date: date}, nil
}

func retryAfter(value string) time.Duration {
	seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func FetchTimeout(limit int64) time.Duration {
	return RequestTimeout + time.Duration(max(limit, 0)/MinTransferRate)*time.Second
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, max(limit, 0)+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, ErrTooLarge
	}
	return body, nil
}
