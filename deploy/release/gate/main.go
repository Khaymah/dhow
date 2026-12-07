package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/Khaymah/dhow/deploy/release/relgit"
)

const (
	usage             = "usage: gate -tag vX.Y.Z [-sha COMMIT] [-dir DIR] [-migrations PATH]\n"
	defaultMigrations = "apps/server/internal/Database/Migrations"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("gate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("dir", ".", "the git repository")
	tag := flags.String("tag", "", "the release tag")
	sha := flags.String("sha", "", "the commit the tag must point at, normally GITHUB_SHA")
	migrations := flags.String("migrations", defaultMigrations, "the migrations directory, relative to the repository root")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		_, _ = io.WriteString(stderr, usage)
		return 2
	}
	to, err := relgit.ParseTag(*tag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
		return 2
	}
	if err = relgit.Resolve(ctx, *dir, to, *sha); err != nil {
		_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
		return 1
	}
	kind, previous, failures, err := evaluate(ctx, *dir, *migrations, to)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "gate: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "kind=%s\nprevious=%s\n", kind, previous)
	for _, failure := range failures {
		_, _ = fmt.Fprintf(stderr, "gate: FAIL %s\n", failure)
	}
	if len(failures) > 0 {
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "gate: %s is a %s release and passes every gate\n", to.Tag(), kind)
	return 0
}

func evaluate(ctx context.Context, dir, migrations string, to relgit.Version) (relgit.Kind, string, []string, error) {
	tags, err := relgit.Tags(ctx, dir)
	if err != nil {
		return "", "", nil, err
	}
	exists := false
	for _, tag := range tags {
		exists = exists || tag == to
	}
	if !exists {
		return "", "", nil, fmt.Errorf("the tag %s does not exist in %s", to.Tag(), dir)
	}
	prev, hasPrev := relgit.Previous(tags, to)
	kind := relgit.KindOf(prev, hasPrev, to)
	var from *relgit.Version
	previous := ""
	if hasPrev {
		from, previous = &prev, prev.Tag()
	}
	names, changed, err := releasedMigrations(ctx, dir, migrations, from, to)
	if err != nil {
		return "", "", nil, err
	}
	items, err := readMigrations(ctx, dir, names, to)
	if err != nil {
		return "", "", nil, err
	}
	failures := checkImmutable(changed)
	failures = append(failures, checkDirectives(items)...)
	failures = append(failures, checkPatchPhases(kind, items)...)
	failures = append(failures, checkFloors(items, tags, to)...)
	failures = append(failures, checkNotes(ctx, dir, to)...)
	return kind, previous, failures, nil
}
