package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
	requestsPath      = "/__requests"
	publishPath       = "/__publish"
)

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

type publisher struct {
	mu    sync.Mutex
	feed  *feed
	bins  string
	count atomic.Int64
}

func (p *publisher) publish(ctx context.Context, version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("%q is not a version", version)
	}
	binary, err := os.ReadFile(filepath.Join(p.bins, "dhow-server-"+version))
	if err != nil {
		return fmt.Errorf("read the binary of %s: %w", version, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.feed.now = time.Now().UTC().Truncate(time.Second)
	return p.feed.release(ctx, version, binary)
}

func (p *publisher) handler(files http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(requestsPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, strconv.FormatInt(p.count.Load(), 10))
	})
	mux.HandleFunc(publishPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if err := p.publish(r.Context(), r.URL.Query().Get("version")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, "published")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p.count.Add(1)
		files.ServeHTTP(w, r)
	})
	return mux
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	state := fs.String("state", "", "the key state written by init")
	dir := fs.String("dir", "", "the feed directory")
	bins := fs.String("bins", "", "the folder with dhow-server-VERSION binaries that can be published")
	cert := fs.String("cert", "", "the TLS certificate")
	key := fs.String("key", "", "the TLS key")
	addr := fs.String("addr", "0.0.0.0:8443", "the listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *state == "" || *dir == "" || *bins == "" || *cert == "" || *key == "" {
		return errors.New("serve needs -state, -dir, -bins, -cert and -key")
	}
	f, err := loadFeed(*state, *dir, time.Now().UTC().Truncate(time.Second))
	if err != nil {
		return err
	}
	p := &publisher{feed: f, bins: *bins}
	srv := &http.Server{Addr: *addr, Handler: p.handler(http.FileServer(http.Dir(*dir))), ReadHeaderTimeout: readHeaderTimeout}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServeTLS(*cert, *key) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			return fmt.Errorf("stop the feed server: %w", err)
		}
		return nil
	}
}
