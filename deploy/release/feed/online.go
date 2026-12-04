package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/safefile"
)

const maxKeyFile = 4 << 10

func readOnlineKey(path string) (ed25519.PrivateKey, error) {
	data, err := safefile.ReadRegular(path, maxKeyFile)
	if err != nil {
		return nil, fmt.Errorf("read a key file: %w", err)
	}
	return tufrepo.ParseSeed(string(data))
}

func signOnline(ctx context.Context, args []string, e env) error {
	flags := newFlags("sign-online")
	meta := flags.String("meta", "", "the metadata directory, a checkout of the tuf-metadata branch")
	snapshot := flags.String("snapshot-key", "", "the file with the online snapshot key")
	timestamp := flags.String("timestamp-key", "", "the file with the online timestamp key")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	if err := parse(flags, args, map[string]*string{"meta": meta, "snapshot-key": snapshot, "timestamp-key": timestamp}); err != nil {
		return err
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	snapshotKey, err := readOnlineKey(*snapshot)
	if err != nil {
		return err
	}
	timestampKey, err := readOnlineKey(*timestamp)
	if err != nil {
		return err
	}
	result, err := tufrepo.SignOnline(ctx, *meta, root, tufrepo.OnlineKeys{Snapshot: snapshotKey, Timestamp: timestampKey}, e.now())
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(e.stdout, "targets=%d\nsnapshot=%d\ntimestamp=%d\nexpires=%s\n", result.TargetsVersion, result.SnapshotVersion, result.TimestampVersion, result.Expires.Format("2006-01-02T15:04:05Z"))
	return nil
}

func site(ctx context.Context, args []string, e env) error {
	flags := newFlags("site")
	docs := flags.String("docs", "", "the built documentation site")
	meta := flags.String("meta", "", "the metadata directory, left out when the branch does not exist yet")
	out := flags.String("out", "", "the Pages directory to create")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	if err := parse(flags, args, map[string]*string{"docs": docs, "out": out}); err != nil {
		return err
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	report, err := tufrepo.Assemble(ctx, tufrepo.SiteOptions{Docs: *docs, Meta: *meta, Out: *out, Root: root, Now: e.now()})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(e.stdout, "docs=%d\nupdates=%t\nmetadata=%s\n", report.DocsFiles, report.MetaIncluded, strings.Join(report.MetaFiles, ","))
	for _, name := range report.Skipped {
		_, _ = fmt.Fprintf(e.stderr, "dhow-feed site: skipped %s, it is not a metadata file\n", name)
	}
	if report.MetaExpired {
		_, _ = fmt.Fprintln(e.stderr, "dhow-feed site: warning: the metadata has expired, it is published as it is")
	}
	return nil
}

func checkExpiry(ctx context.Context, args []string, e env) error {
	flags := newFlags("check-expiry")
	meta := flags.String("meta", "", "the metadata directory")
	issue := flags.String("issue-file", "", "write the text of the issue here when a role is low")
	live := flags.String("live-url", "", "also fetch the metadata from this address and compare it with the directory")
	liveIssue := flags.String("live-issue-file", "", "write the text of the issue here when the live metadata differs")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	if err := parse(flags, args, map[string]*string{"meta": meta}); err != nil {
		return err
	}
	report, err := tufrepo.CheckExpiry(*meta, e.now())
	if err != nil {
		return err
	}
	for _, role := range report.Roles {
		_, _ = fmt.Fprintf(e.stderr, "%-9s version %d, %s left, limit %s, low=%t\n", role.Role, role.Version, role.Remaining.Round(0), role.Warning, role.Low)
	}
	if err := writeIssue(*issue, report.Issue); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(e.stdout, "low=%t\nresign=%t\n", report.Issue != nil, report.NeedsResign)
	if *live == "" {
		return nil
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	source, err := tufrepo.LiveSource(*live)
	if err != nil {
		return err
	}
	found, err := tufrepo.CheckLive(ctx, source, *meta, root, e.now())
	if err != nil {
		return err
	}
	if err := writeIssue(*liveIssue, found); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(e.stdout, "live_mismatch=%t\n", found != nil)
	return nil
}

func monitor(ctx context.Context, args []string, e env) error {
	flags := newFlags("monitor")
	meta := flags.String("meta", "", "the metadata directory")
	sums := flags.String("sums-dir", "", "a directory with vX.Y.Z/SHA256SUMS for each release, checked with cosign first")
	list := flags.Bool("list", false, "print the release tags of the verified targets and stop")
	images := flags.Bool("images", false, "print each release tag with its image repository and digest from the signed release file, and stop")
	issue := flags.String("issue-file", "", "write the text of the issue here when something does not match")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	if err := parse(flags, args, map[string]*string{"meta": meta}); err != nil {
		return err
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	if *list {
		result, err := tufrepo.Verify(ctx, tufrepo.DirSource{Dir: *meta}, root, e.now())
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(e.stdout, strings.Join(tufrepo.Tags(result.Targets), "\n"))
		return nil
	}
	if *sums == "" {
		return usageError{"-sums-dir is required"}
	}
	if *images {
		lines, err := tufrepo.Images(ctx, *meta, *sums, root, e.now())
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(e.stdout, strings.Join(lines, "\n"))
		return nil
	}
	problems, found, err := tufrepo.Monitor(ctx, *meta, *sums, root, e.now())
	if err != nil {
		return err
	}
	if err := writeIssue(*issue, found); err != nil {
		return err
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	_, _ = fmt.Fprintln(e.stdout, "mismatch=false")
	return nil
}
