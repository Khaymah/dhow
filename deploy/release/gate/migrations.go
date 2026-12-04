package main

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/Khaymah/dhow/deploy/release/relgit"
)

const beforeRelease = "0.0.0"

var (
	phasePattern = regexp.MustCompile(`(?im)^--\s*dhow:phase\s+(\S+)\s*$`)
	floorPattern = regexp.MustCompile(`(?im)^--\s*dhow:floor\s+(\S+)\s*$`)
	floorSemver  = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

type migration struct {
	Name   string
	Phases []string
	Floors []string
}

func addedMigrations(ctx context.Context, dir, migrations string, from *relgit.Version, to relgit.Version) ([]string, error) {
	var out string
	var err error
	if from == nil {
		out, err = relgit.Git(ctx, dir, "ls-tree", "-r", "--name-only", "--end-of-options", to.Tag(), "--", migrations)
	} else {
		out, err = relgit.Git(ctx, dir, "diff", "--name-only", "--diff-filter=A", "--end-of-options", from.Tag(), to.Tag(), "--", migrations)
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range strings.Split(out, "\n") {
		if strings.HasSuffix(name, ".sql") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

func readMigrations(ctx context.Context, dir string, names []string, to relgit.Version) ([]migration, error) {
	found := make([]migration, 0, len(names))
	for _, name := range names {
		text, err := relgit.Git(ctx, dir, "show", "--end-of-options", to.Tag()+":"+name)
		if err != nil {
			return nil, err
		}
		item := migration{Name: path.Base(name)}
		for _, m := range phasePattern.FindAllStringSubmatch(text, -1) {
			item.Phases = append(item.Phases, strings.ToLower(m[1]))
		}
		for _, m := range floorPattern.FindAllStringSubmatch(text, -1) {
			item.Floors = append(item.Floors, m[1])
		}
		found = append(found, item)
	}
	return found, nil
}

func checkPatchPhases(kind relgit.Kind, items []migration) []string {
	if kind != relgit.KindPatch {
		return nil
	}
	var failures []string
	for _, item := range items {
		if len(item.Phases) != 1 || item.Phases[0] != "expand" {
			failures = append(failures, fmt.Sprintf("a patch release may only add expand migrations, but %s has the phase %s", item.Name, describePhases(item.Phases)))
		}
	}
	return failures
}

func describePhases(phases []string) string {
	if len(phases) == 0 {
		return "(none)"
	}
	return strings.Join(phases, ", ")
}

func checkFloors(items []migration, tags []relgit.Version, to relgit.Version) []string {
	var failures []string
	for _, item := range items {
		for _, floor := range item.Floors {
			if msg := checkFloor(floor, tags, to); msg != "" {
				failures = append(failures, fmt.Sprintf("%s: %s", item.Name, msg))
			}
		}
	}
	return failures
}

func checkFloor(floor string, tags []relgit.Version, to relgit.Version) string {
	if !floorSemver.MatchString(floor) {
		return fmt.Sprintf("the floor %q must be X.Y.Z", floor)
	}
	if floor == beforeRelease {
		return ""
	}
	v, err := relgit.ParseTag("v" + floor)
	if err != nil {
		return fmt.Sprintf("the floor %q is not a version: %v", floor, err)
	}
	if relgit.CompareCore(v, to) > 0 {
		return fmt.Sprintf("the floor %s is newer than the release %s", floor, to)
	}
	for _, tag := range tags {
		if tag == v {
			return ""
		}
	}
	return fmt.Sprintf("the floor %s does not match an existing tag %s", floor, v.Tag())
}
