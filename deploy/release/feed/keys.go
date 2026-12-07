package main

import (
	"context"
	"crypto/ed25519"
	"fmt"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

func keysInit(_ context.Context, args []string, e env) error {
	flags := newFlags("keys init")
	out := flags.String("out", "", "an empty directory on the offline machine for the targets key, the online keys and the public list")
	rootDirs := flags.String("root-dirs", "", "one empty directory for each root key, comma separated, one for each USB stick")
	threshold := flags.Int("root-threshold", tufrepo.MinRootThreshold, "how many root keys must sign a root change")
	test := flags.Bool("test-root", false, "mark the root as a test root, which the release gate refuses")
	files := flags.String("passphrase-files", "", "one passphrase file for each root key and then one for the targets key, comma separated")
	factor := flags.Int("work-factor", tufrepo.DefaultWorkFactor, "the scrypt work factor of the passphrases")
	if err := parse(flags, args, map[string]*string{"out": out, "root-dirs": rootDirs}); err != nil {
		return err
	}
	dirs := splitList(*rootDirs)
	labels := make([]string, 0, len(dirs)+1)
	for i := range dirs {
		labels = append(labels, fmt.Sprintf("Root key %d", i+1))
	}
	secrets, err := passphrases(e, append(labels, "Targets key"), splitList(*files), true)
	if err != nil {
		return err
	}
	result, err := tufrepo.InitKeys(tufrepo.InitOptions{
		Dir: *out, RootDirs: dirs, RootPassphrases: secrets[:len(dirs)], TargetsPassphrase: secrets[len(dirs)],
		Threshold: *threshold, WorkFactor: *factor, Test: *test, Now: e.now(),
	})
	if err != nil {
		return err
	}
	for _, name := range result.Files {
		_, _ = fmt.Fprintln(e.stdout, name)
	}
	return nil
}

func keysRotateRoot(_ context.Context, args []string, e env) error {
	flags := newFlags("keys rotate-root")
	rootPath := flags.String("root", "", "the current root file, the embedded root by default")
	keyFiles := flags.String("key-files", "", "the sealed root keys that sign, comma separated, at least the current threshold")
	oldFiles := flags.String("passphrase-files", "", "one passphrase file for each key in -key-files, comma separated")
	newDirs := flags.String("new-root-dirs", "", "one empty directory for each new root key, comma separated, empty to keep the root keys")
	newFiles := flags.String("new-passphrase-files", "", "one passphrase file for each new root key, comma separated")
	threshold := flags.Int("root-threshold", tufrepo.MinRootThreshold, "how many new root keys must sign a root change")
	factor := flags.Int("work-factor", tufrepo.DefaultWorkFactor, "the scrypt work factor of the new passphrases")
	out := flags.String("out", "", "an empty directory for the new root file")
	newTimestamp := flags.String("new-timestamp-key", "", "make a new timestamp key and write it to this file")
	newSnapshot := flags.String("new-snapshot-key", "", "make a new snapshot key and write it to this file")
	newTargets := flags.String("new-targets-key", "", "make a new targets key and write it, sealed, to this file")
	targetsFile := flags.String("new-targets-passphrase-file", "", "read the passphrase of the new targets key from this file")
	if err := parse(flags, args, map[string]*string{"key-files": keyFiles, "out": out}); err != nil {
		return err
	}
	root, err := loadRoot(*rootPath)
	if err != nil {
		return err
	}
	signers, err := openRootKeys(e, splitList(*keyFiles), splitList(*oldFiles))
	if err != nil {
		return err
	}
	dirs := splitList(*newDirs)
	labels := make([]string, 0, len(dirs))
	for i := range dirs {
		labels = append(labels, fmt.Sprintf("New root key %d", i+1))
	}
	secrets, err := passphrases(e, labels, splitList(*newFiles), true)
	if err != nil {
		return err
	}
	targetsSecret := ""
	if *newTargets != "" {
		if targetsSecret, err = passphrase(e, "New targets key", *targetsFile, *targetsFile == ""); err != nil {
			return err
		}
	}
	result, err := tufrepo.RotateRootKeys(tufrepo.RotateOptions{
		CurrentRoot: root, OldKeys: signers, NewDirs: dirs, NewPassphrases: secrets,
		Threshold: *threshold, WorkFactor: *factor, Out: *out, Now: e.now(),
		NewTimestampKey: *newTimestamp, NewSnapshotKey: *newSnapshot, NewTargetsKey: *newTargets, TargetsPassphrase: targetsSecret,
	})
	if err != nil {
		return err
	}
	for _, name := range result.Files {
		_, _ = fmt.Fprintln(e.stdout, name)
	}
	return nil
}

func keysPassphrase(_ context.Context, args []string, e env) error {
	flags := newFlags("keys passphrase")
	words := flags.Int("words", tufrepo.MinPassphraseWords+3, "how many words to make")
	if err := parse(flags, args, nil); err != nil {
		return err
	}
	if *words < tufrepo.MinPassphraseWords {
		return usageError{"-words must be at least 7"}
	}
	phrase, err := tufrepo.GeneratePassphrase(*words)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(e.stdout, phrase)
	return nil
}

func openRootKeys(e env, keyFiles, passFiles []string) ([]ed25519.PrivateKey, error) {
	labels := make([]string, 0, len(keyFiles))
	for i := range keyFiles {
		labels = append(labels, fmt.Sprintf("Current root key %d", i+1))
	}
	secrets, err := passphrases(e, labels, passFiles, false)
	if err != nil {
		return nil, err
	}
	keys := make([]ed25519.PrivateKey, 0, len(keyFiles))
	for i, path := range keyFiles {
		sealed, err := safefile.ReadRegular(path, maxKeyFile)
		if err != nil {
			return nil, fmt.Errorf("read the key file: %w", err)
		}
		key, err := tufrepo.Open(sealed, secrets[i])
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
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
	if err := updatefeed.CheckReleaseRoot(root); err != nil {
		return fmt.Errorf("the root is not fit for a release, run the key ceremony and commit the real %s: %w", updatefeed.RootPath, err)
	}
	_, _ = fmt.Fprintln(e.stdout, "root=real")
	return nil
}
