package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func keysInit(_ context.Context, args []string, e env) error {
	flags := newFlags("keys init")
	out := flags.String("out", "", "an empty directory on the offline machine")
	test := flags.Bool("test-root", false, "mark the root as a test root, which the release gate refuses")
	file := flags.String("passphrase-file", "", "read the passphrase from this file instead of asking")
	factor := flags.Int("work-factor", tufrepo.DefaultWorkFactor, "the scrypt work factor of the passphrase")
	if err := parse(flags, args, map[string]*string{"out": out}); err != nil {
		return err
	}
	secret, err := passphrase(e, *file, *file == "")
	if err != nil {
		return err
	}
	result, err := tufrepo.InitKeys(tufrepo.InitOptions{Dir: *out, Passphrase: secret, WorkFactor: *factor, Test: *test, Now: e.now()})
	if err != nil {
		return err
	}
	for _, name := range result.Files {
		_, _ = fmt.Fprintln(e.stdout, filepath.Join(*out, name))
	}
	return nil
}

func checkRoot(_ context.Context, args []string, e env) error {
	flags := newFlags("check-root")
	rootPath := flags.String("root", "", "the root file, the embedded root by default")
	if err := parse(flags, args, nil); err != nil {
		return err
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	test, err := updatefeed.IsTestRoot(root)
	if err != nil {
		return err
	}
	if test {
		return fmt.Errorf("the embedded root is the test root: run the key ceremony and commit the real %s before a release", updatefeed.RootPath)
	}
	_, _ = fmt.Fprintln(e.stdout, "root=real")
	return nil
}
