package main

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/Khaymah/dhow/deploy/release/directives"
	"github.com/Khaymah/dhow/deploy/release/relgit"
)

const beforeRelease = "0.0.0"

var floorSemver = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

type migration struct {
	Name   string
	Phases []string
	Floors []string
	Err    error
}

func releasedMigrations(ctx context.Context, dir, migrations string, from *relgit.Version, to relgit.Version) (added []string, changed []string, err error) {
	if from == nil {
		out, lsErr := relgit.Git(ctx, dir, "ls-tree", "-r", "-z", "--name-only", "--end-of-options", to.Ref(), "--", migrations)
		if lsErr != nil {
			return nil, nil, lsErr
		}
		return sqlFiles(strings.Split(out, "\x00")), nil, nil
	}
	out, err := relgit.Git(ctx, dir, "diff", "-z", "--no-renames", "--name-status", "--end-of-options", from.Ref(), to.Ref(), "--", migrations)
	if err != nil {
		return nil, nil, err
	}
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status, name := fields[i], fields[i+1]
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		if status == "A" {
			added = append(added, name)
		} else {
			changed = append(changed, fmt.Sprintf("%s was %s since %s", path.Base(name), describeStatus(status), from.Tag()))
		}
	}
	sort.Strings(added)
	sort.Strings(changed)
	return added, changed, nil
}

func describeStatus(status string) string {
	switch status {
	case "M":
		return "modified"
	case "D":
		return "deleted"
	default:
		return "changed (" + status + ")"
	}
}

func sqlFiles(names []string) []string {
	var out []string
	for _, name := range names {
		if strings.HasSuffix(name, ".sql") {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func readMigrations(ctx context.Context, dir string, names []string, to relgit.Version) ([]migration, error) {
	found := make([]migration, 0, len(names))
	for _, name := range names {
		text, err := relgit.Git(ctx, dir, "show", "--end-of-options", to.Ref()+":"+name)
		if err != nil {
			return nil, err
		}
		parsed, parseErr := directives.Parse(text)
		found = append(found, migration{Name: path.Base(name), Phases: parsed.Phases, Floors: parsed.Floors, Err: parseErr})
	}
	return found, nil
}

func checkImmutable(changed []string) []string {
	failures := make([]string, 0, len(changed))
	for _, item := range changed {
		failures = append(failures, "a released migration is immutable: "+item)
	}
	return failures
}

func checkDirectives(items []migration) []string {
	var failures []string
	for _, item := range items {
		if item.Err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", item.Name, item.Err))
		}
	}
	return failures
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
