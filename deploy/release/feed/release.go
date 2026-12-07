package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	unsignedName = "targets.unsigned.json"
	maxTargets   = 2 << 20
)

func previousTargets(meta string, root []byte) ([]byte, error) {
	if meta == "" {
		return nil, nil
	}
	return tufrepo.PreviousTargets(meta, root)
}

func build(ctx context.Context, args []string, e env) error {
	flags := newFlags("build")
	tag := flags.String("tag", "", "the release tag, such as v1.2.3")
	kind := flags.String("kind", "", "patch, minor, major or initial, from the release gate")
	dist := flags.String("dist", "", "the directory with the archives and SHA256SUMS")
	repository := flags.String("image-repository", "", "the image repository")
	digest := flags.String("image-digest", "", "the image index digest, sha256:...")
	notesAr := flags.String("notes-ar", "", "the Arabic release notes page")
	notesEn := flags.String("notes-en", "", "the English release notes page")
	inputs := flags.String("inputs", "", "an optional JSON file with the security, upgrade and action fields")
	meta := flags.String("meta", "", "the metadata directory with the earlier targets, which are verified against the root")
	liveURL := flags.String("live-url", "", "also compare the earlier targets with the feed published at this address")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	date := flags.String("date", "", "the release date, RFC 3339")
	out := flags.String("out", "", "the output directory")
	required := map[string]*string{"tag": tag, "kind": kind, "dist": dist, "image-repository": repository, "image-digest": digest, "notes-ar": notesAr, "notes-en": notesEn, "date": date, "out": out}
	if err := parse(flags, args, required); err != nil {
		return err
	}
	when, err := time.Parse(time.RFC3339, *date)
	if err != nil {
		return usageError{"-date must be an RFC 3339 time"}
	}
	if len(*tag) < 2 || (*tag)[0] != 'v' {
		return usageError{"-tag must look like v1.2.3"}
	}
	release, err := assembleRelease(*tag, *kind, *dist, *repository, *digest, *notesAr, *notesEn, *inputs, when)
	if err != nil {
		return err
	}
	releaseJSON, err := tufrepo.EncodeRelease(release)
	if err != nil {
		return err
	}
	add, err := tufrepo.ReleaseTargets(release, releaseJSON)
	if err != nil {
		return err
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	previous, err := previousTargets(*meta, root)
	if err != nil {
		return err
	}
	if err := checkBase(ctx, *liveURL, previous, root, e.now()); err != nil {
		return err
	}
	unsigned, err := tufrepo.BuildTargets(previous, add, e.now())
	if err != nil {
		return err
	}
	summary, err := tufrepo.Summary(unsigned, previous)
	if err != nil {
		return err
	}
	if warning := tufrepo.TargetsSizeWarning(unsigned); warning != "" {
		_, _ = fmt.Fprintln(e.stderr, "warning:", warning)
	}
	if err := tufrepo.WriteFile(*out, updatefeed.ReleaseTargetName, releaseJSON); err != nil {
		return err
	}
	if err := tufrepo.WriteFile(*out, unsignedName, unsigned); err != nil {
		return err
	}
	_, _ = fmt.Fprint(e.stdout, summary)
	return nil
}

func assembleRelease(tag, kind, dist, repository, digest, notesAr, notesEn, inputs string, when time.Time) (updatefeed.Release, error) {
	ar, err := tufrepo.ReadNotes(notesAr)
	if err != nil {
		return updatefeed.Release{}, err
	}
	en, err := tufrepo.ReadNotes(notesEn)
	if err != nil {
		return updatefeed.Release{}, err
	}
	in, err := tufrepo.ReadInputs(inputs)
	if err != nil {
		return updatefeed.Release{}, err
	}
	return tufrepo.BuildRelease(tufrepo.BuildInput{
		Version: tag[1:], Kind: kind, Date: when, DistDir: dist, Image: updatefeed.Image{Repository: repository, IndexDigest: digest},
		NotesAr: ar, NotesEn: en, Inputs: in,
	})
}

func signTargets(_ context.Context, args []string, e env) error {
	flags := newFlags("sign-targets")
	in := flags.String("in", "", "the unsigned targets file from build")
	releasePath := flags.String("release", "", "the dhow-release.json from build, used with -in")
	previousDir := flags.String("previous", "", "the metadata directory with the earlier targets, used with -in")
	renew := flags.String("renew-from", "", "a metadata directory: sign its latest targets again with a new expiry")
	keyFile := flags.String("key", "", "the sealed targets key")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	out := flags.String("out", "", "the output directory")
	file := flags.String("passphrase-file", "", "read the passphrase from this file instead of asking")
	yes := flags.Bool("yes", false, "skip the confirmation of the list")
	expect := flags.Int64("expect-version", -1, "the targets version published now, read from the live feed on another device, 0 for the first release")
	if err := parse(flags, args, map[string]*string{"key": keyFile, "out": out}); err != nil {
		return err
	}
	if (*in == "") == (*renew == "") {
		return usageError{"give exactly one of -in and -renew-from"}
	}
	if *in != "" && (*releasePath == "" || *previousDir == "") {
		return usageError{"-in needs -release and -previous"}
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	unsigned, previous, release, err := prepareSigning(*in, *releasePath, *previousDir, *renew, root, e.now())
	if err != nil {
		return err
	}
	if *expect < 0 {
		return usageError{"-expect-version is required"}
	}
	if err := checkExpected(previous, *expect); err != nil {
		return err
	}
	summary, err := tufrepo.Summary(unsigned, previous)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprint(e.stdout, summary)
	_, _ = fmt.Fprint(e.stdout, release)
	if err := confirmed(e, *yes); err != nil {
		return err
	}
	key, err := openKey(e, *keyFile, *file)
	if err != nil {
		return err
	}
	signRoot, err := finalRoot(root, *previousDir, *renew)
	if err != nil {
		return err
	}
	signed, version, err := tufrepo.SignTargets(unsigned, key, signRoot, e.now())
	if err != nil {
		return err
	}
	name := tufrepo.VersionedName(version, "targets")
	if err := tufrepo.WriteFile(*out, name, signed); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(e.stdout, filepath.Join(*out, name))
	return nil
}

func checkBase(ctx context.Context, liveURL string, previous, root []byte, now time.Time) error {
	if liveURL == "" {
		return nil
	}
	source, err := tufrepo.LiveSource(liveURL)
	if err != nil {
		return err
	}
	return tufrepo.CheckBase(ctx, source, previous, root, now)
}

func checkExpected(previous []byte, expect int64) error {
	have := int64(0)
	if len(previous) > 0 {
		base, err := tufrepo.TargetsVersion(previous)
		if err != nil {
			return err
		}
		have = base
	}
	if have != expect {
		return fmt.Errorf("the earlier targets are version %d but -expect-version says the published feed has %d: the base is stale, truncated or empty", have, expect)
	}
	return nil
}

func finalRoot(root []byte, dirs ...string) ([]byte, error) {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		return tufrepo.FinalRoot(root, dir)
	}
	return root, nil
}

func prepareSigning(in, releasePath, previousDir, renew string, root []byte, now time.Time) ([]byte, []byte, string, error) {
	if in == "" {
		previous, err := previousTargets(renew, root)
		if err != nil {
			return nil, nil, "", err
		}
		unsigned, err := tufrepo.RenewTargets(previous, now)
		if err != nil {
			return nil, nil, "", err
		}
		added, err := tufrepo.CheckAppendOnly(previous, unsigned)
		if err != nil || len(added) != 0 {
			return nil, nil, "", fmt.Errorf("a renewal must keep exactly the verified previous targets: %w", errors.Join(tufrepo.ErrAppendOnly, err))
		}
		return unsigned, previous, "renewal: no entry is added or changed\n", nil
	}
	unsigned, err := safefile.ReadRegular(in, maxTargets)
	if err != nil {
		return nil, nil, "", err
	}
	previous, err := previousTargets(previousDir, root)
	if err != nil {
		return nil, nil, "", err
	}
	releaseJSON, err := safefile.ReadRegular(releasePath, maxTargets)
	if err != nil {
		return nil, nil, "", err
	}
	_, text, err := tufrepo.CheckRelease(releaseJSON, unsigned)
	return unsigned, previous, text, err
}

func openKey(e env, keyFile, passphraseFile string) (ed25519.PrivateKey, error) {
	sealed, err := safefile.ReadRegular(keyFile, maxKeyFile)
	if err != nil {
		return nil, fmt.Errorf("read the key file: %w", err)
	}
	secret, err := passphrase(e, "Targets key", passphraseFile, false)
	if err != nil {
		return nil, err
	}
	return tufrepo.Open(sealed, secret)
}
