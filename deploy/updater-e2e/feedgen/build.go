package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	rootKeyCount    = 2
	binaryName      = "dhow-server"
	binaryMode      = 0o755
	fileMode        = 0o644
	dirMode         = 0o755
	releasePartsAt  = 2
	onlineKeyCount  = 3
	privateDirMode  = 0o700
	privateFileMode = 0o600
)

type feed struct {
	dir       string
	now       time.Time
	root      []byte
	targets   ed25519.PrivateKey
	snapshot  ed25519.PrivateKey
	timestamp ed25519.PrivateKey
}

type keyState struct {
	Root      []string `json:"Root"`
	Targets   string   `json:"Targets"`
	Snapshot  string   `json:"Snapshot"`
	Timestamp string   `json:"Timestamp"`
	RootJSON  string   `json:"RootJSON"`
}

const stateFile = "keys.json"

func publicOf(k ed25519.PrivateKey) ed25519.PublicKey {
	pub, _ := k.Public().(ed25519.PublicKey)
	return pub
}

func newKeyState(now time.Time) (keyState, error) {
	var st keyState
	pubs := make([]ed25519.PublicKey, 0, rootKeyCount)
	rootKeys := make([]ed25519.PrivateKey, 0, rootKeyCount)
	for range rootKeyCount {
		k, err := tufrepo.GenerateKey()
		if err != nil {
			return st, fmt.Errorf("generate a root key: %w", err)
		}
		rootKeys, pubs = append(rootKeys, k), append(pubs, publicOf(k))
		st.Root = append(st.Root, hex.EncodeToString(k))
	}
	online := make([]ed25519.PrivateKey, 0, onlineKeyCount)
	for range onlineKeyCount {
		k, err := tufrepo.GenerateKey()
		if err != nil {
			return st, fmt.Errorf("generate an online key: %w", err)
		}
		online = append(online, k)
	}
	st.Targets, st.Snapshot, st.Timestamp = hex.EncodeToString(online[0]), hex.EncodeToString(online[1]), hex.EncodeToString(online[2])
	root, err := tufrepo.NewRoot(tufrepo.RootSpec{
		Version: 1, Expires: now.Add(tufrepo.TestRootLifetime), Root: pubs,
		Targets: publicOf(online[0]), Snapshot: publicOf(online[1]), Timestamp: publicOf(online[2]), Test: true,
	})
	if err != nil {
		return st, err
	}
	signed, err := tufrepo.SignRoot(root, rootKeys...)
	if err != nil {
		return st, err
	}
	st.RootJSON = string(signed)
	return st, nil
}

func privateKey(encoded string) (ed25519.PrivateKey, error) {
	raw, err := hex.DecodeString(encoded)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, errors.New("a stored key is not an ed25519 private key")
	}
	return ed25519.PrivateKey(raw), nil
}

func loadFeed(stateDir, dir string, now time.Time) (*feed, error) {
	raw, err := os.ReadFile(filepath.Join(stateDir, stateFile))
	if err != nil {
		return nil, fmt.Errorf("read the key state: %w", err)
	}
	var st keyState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse the key state: %w", err)
	}
	f := &feed{dir: dir, now: now, root: []byte(st.RootJSON)}
	for dst, src := range map[*ed25519.PrivateKey]string{&f.targets: st.Targets, &f.snapshot: st.Snapshot, &f.timestamp: st.Timestamp} {
		if *dst, err = privateKey(src); err != nil {
			return nil, err
		}
	}
	if err := tufrepo.WriteFile(dir, "1.root.json", f.root); err != nil {
		return nil, err
	}
	return f, nil
}

func tarball(binary []byte) ([]byte, error) {
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: binaryName, Mode: binaryMode, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		return nil, fmt.Errorf("write the archive header: %w", err)
	}
	if _, err := tw.Write(binary); err != nil {
		return nil, fmt.Errorf("write the archive body: %w", err)
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		return nil, fmt.Errorf("close the archive: %w", err)
	}
	return out.Bytes(), nil
}

func (f *feed) dist(version string, server []byte) (string, map[string][]byte, error) {
	dist, err := os.MkdirTemp("", "feedgen-dist-")
	if err != nil {
		return "", nil, fmt.Errorf("create a dist folder: %w", err)
	}
	real, err := tarball(server)
	if err != nil {
		return "", nil, err
	}
	names := []string{
		"dhow-server_" + version + "_linux_amd64.tar.gz", "dhow-runner_" + version + "_linux_amd64.tar.gz",
		"dhow_" + version + "_linux_amd64.tar.gz", "dhow-compose_" + version + ".tar.gz",
	}
	assets := map[string][]byte{}
	var sums strings.Builder
	for i, name := range names {
		body := []byte("archive " + name)
		if i == 0 {
			body = real
		}
		if err := os.WriteFile(filepath.Join(dist, name), body, fileMode); err != nil {
			return "", nil, fmt.Errorf("write %s: %w", name, err)
		}
		sum := sha256.Sum256(body)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		assets[name] = body
	}
	if err := os.WriteFile(filepath.Join(dist, "SHA256SUMS"), []byte(sums.String()), fileMode); err != nil {
		return "", nil, fmt.Errorf("write SHA256SUMS: %w", err)
	}
	return dist, assets, nil
}

func (f *feed) release(ctx context.Context, version string, server []byte) error {
	dist, assets, err := f.dist(version, server)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dist) }()
	rel, err := tufrepo.BuildRelease(tufrepo.BuildInput{
		Version: version, Kind: "patch", Date: f.now, DistDir: dist,
		Image:   updatefeed.Image{Repository: "ghcr.io/khaymah/dhow", IndexDigest: "sha256:" + strings.Repeat("b", 64)},
		NotesAr: "ملاحظات اختبار", NotesEn: "updater e2e release",
		Inputs: tufrepo.Inputs{Security: updatefeed.Security{Severity: "none", Advisories: []string{}}, Runner: []int{1}, Spec: []int{1}, Actions: []updatefeed.Action{}},
	})
	if err != nil {
		return err
	}
	body, err := tufrepo.EncodeRelease(rel)
	if err != nil {
		return err
	}
	assets[updatefeed.ReleaseTargetName] = body
	for name, data := range assets {
		if err := tufrepo.WriteFile(filepath.Join(f.dir, "v"+version), name, data); err != nil {
			return err
		}
	}
	add, err := tufrepo.ReleaseTargets(rel, body)
	if err != nil {
		return err
	}
	var previous []byte
	if latest, _ := tufrepo.Latest(f.dir, "targets"); latest > 0 {
		if previous, err = os.ReadFile(filepath.Join(f.dir, tufrepo.VersionedName(latest, "targets"))); err != nil {
			return fmt.Errorf("read the previous targets: %w", err)
		}
	}
	unsigned, err := tufrepo.BuildTargets(previous, add, f.now)
	if err != nil {
		return err
	}
	signed, v, err := tufrepo.SignTargets(unsigned, f.targets, f.root, f.now)
	if err != nil {
		return err
	}
	if err := tufrepo.WriteFile(f.dir, tufrepo.VersionedName(v, "targets"), signed); err != nil {
		return err
	}
	_, err = tufrepo.SignOnline(ctx, f.dir, f.root, tufrepo.OnlineKeys{Snapshot: f.snapshot, Timestamp: f.timestamp}, f.now)
	return err
}

func initState(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	state := fs.String("state", "", "where to keep the generated keys")
	rootOut := fs.String("root-out", "", "where to write the root to embed in dhow-server")
	tlsOut := fs.String("tls-out", "", "where to write the test CA and the server certificate")
	host := fs.String("host", "10.0.2.2", "the IP address the feed is served on")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *state == "" || *rootOut == "" || *tlsOut == "" {
		return errors.New("init needs -state, -root-out and -tls-out")
	}
	now := time.Now().UTC().Truncate(time.Second)
	st, err := newKeyState(now)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encode the key state: %w", err)
	}
	for _, dir := range []string{*state, filepath.Dir(*rootOut)} {
		if err := os.MkdirAll(dir, privateDirMode); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(*state, stateFile), raw, privateFileMode); err != nil {
		return fmt.Errorf("write the key state: %w", err)
	}
	if err := os.WriteFile(*rootOut, []byte(st.RootJSON), fileMode); err != nil {
		return fmt.Errorf("write the root: %w", err)
	}
	return writeTLS(*tlsOut, *host, now)
}

func publish(args []string) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	state := fs.String("state", "", "the key state written by init")
	out := fs.String("out", "", "the feed directory to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *state == "" || *out == "" || fs.NArg() == 0 {
		return errors.New("publish needs -state, -out and at least one VERSION=BINARY")
	}
	f, err := loadFeed(*state, *out, time.Now().UTC().Truncate(time.Second))
	if err != nil {
		return err
	}
	for _, spec := range fs.Args() {
		parts := strings.SplitN(spec, "=", releasePartsAt)
		if len(parts) != releasePartsAt {
			return fmt.Errorf("%q is not VERSION=BINARY", spec)
		}
		binary, err := os.ReadFile(parts[1])
		if err != nil {
			return fmt.Errorf("read %s: %w", parts[1], err)
		}
		if err := f.release(context.Background(), parts[0], binary); err != nil {
			return fmt.Errorf("publish %s: %w", parts[0], err)
		}
	}
	return nil
}
