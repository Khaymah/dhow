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

const usage = "usage: changelog -tag vX.Y.Z [-from vA.B.C] [-dir DIR] [-sha COMMIT] [-repo OWNER/NAME]\n"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("changelog", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("dir", ".", "the git repository")
	tag := flags.String("tag", "", "the release tag")
	fromTag := flags.String("from", "", "the tag to start after; default is the previous stable tag")
	sha := flags.String("sha", "", "the commit the tag must point at, normally GITHUB_SHA")
	repo := flags.String("repo", "Khaymah/dhow", "the GitHub repository for the links")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		_, _ = io.WriteString(stderr, usage)
		return 2
	}
	body, err := build(ctx, *dir, *tag, *fromTag, *repo, *sha)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "changelog: %v\n", err)
		return 1
	}
	_, _ = io.WriteString(stdout, body)
	return 0
}

func build(ctx context.Context, dir, tag, fromTag, repo, sha string) (string, error) {
	if !repoPattern.MatchString(repo) {
		return "", fmt.Errorf("the repository must look like owner/name, got %q", repo)
	}
	to, err := relgit.ParseTag(tag)
	if err != nil {
		return "", err
	}
	if err = relgit.Resolve(ctx, dir, to, sha); err != nil {
		return "", err
	}
	var from *relgit.Version
	if fromTag != "" {
		parsed, parseErr := relgit.ParseTag(fromTag)
		if parseErr != nil {
			return "", parseErr
		}
		from = &parsed
	} else {
		tags, tagsErr := relgit.Tags(ctx, dir)
		if tagsErr != nil {
			return "", tagsErr
		}
		if prev, ok := relgit.Previous(tags, to); ok {
			from = &prev
		}
	}
	entries, err := collect(ctx, dir, from, to)
	if err != nil {
		return "", err
	}
	return render(entries, repo, from, to), nil
}
