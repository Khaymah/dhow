package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Khaymah/dhow/deploy/release/feed/tufrepo"
	"github.com/Khaymah/dhow/internal/safefile"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	usage = `usage: dhow-feed COMMAND [flags]

commands:
  keys init      create the root keys, the targets key, the online keys and the first root (the ceremony)
  keys passphrase  make a random passphrase from the word list
  keys rotate-root  sign the next root with the current root keys, and with new ones if they change
  build          build dhow-release.json and the unsigned targets file from a release
  sign-targets   sign the targets file with the offline targets key
  sign-online    sign the snapshot and the timestamp with the online keys
  site           put the documentation and the signed metadata in one Pages site
  check-expiry   report how long each role has left and write the issue text
  monitor        compare the signed targets with the signed SHA256SUMS of each release
  check-root     fail when the embedded root is the test root
`
	maxPassphraseFile = 4 << 10
	maxRootFile       = 64 << 10
)

type env struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	now    func() time.Time
	prompt func(label string) (string, error)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	e := env{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, now: time.Now, prompt: terminalPrompt}
	code := run(ctx, os.Args[1:], e)
	stop()
	os.Exit(code)
}

func terminalPrompt(label string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("there is no terminal to ask for the passphrase: use -passphrase-file")
	}
	if _, err := fmt.Fprint(os.Stderr, label); err != nil {
		return "", err
	}
	text, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(os.Stderr)
	return string(text), err
}

func run(ctx context.Context, args []string, e env) int {
	if len(args) == 0 {
		_, _ = io.WriteString(e.stderr, usage)
		return 2
	}
	name, rest := args[0], args[1:]
	if name == "keys" {
		if len(rest) == 0 || (rest[0] != "init" && rest[0] != "rotate-root" && rest[0] != "passphrase") {
			_, _ = io.WriteString(e.stderr, usage)
			return 2
		}
		name, rest = "keys-"+rest[0], rest[1:]
	}
	commands := map[string]func(context.Context, []string, env) error{
		"keys-init": keysInit, "keys-rotate-root": keysRotateRoot, "keys-passphrase": keysPassphrase, "build": build, "sign-targets": signTargets, "sign-online": signOnline,
		"site": site, "check-expiry": checkExpiry, "monitor": monitor, "check-root": checkRoot,
	}
	command, ok := commands[name]
	if !ok {
		_, _ = io.WriteString(e.stderr, usage)
		return 2
	}
	if err := command(ctx, rest, e); err != nil {
		_, _ = fmt.Fprintf(e.stderr, "dhow-feed %s: %v\n", name, err)
		var bad usageError
		if errors.As(err, &bad) {
			return 2
		}
		return 1
	}
	return 0
}

type usageError struct{ message string }

func (u usageError) Error() string { return u.message }

func newFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

func parse(flags *flag.FlagSet, args []string, required map[string]*string) error {
	if err := flags.Parse(args); err != nil {
		return usageError{err.Error()}
	}
	if flags.NArg() != 0 {
		return usageError{"unexpected arguments"}
	}
	for name, value := range required {
		if *value == "" {
			return usageError{"-" + name + " is required"}
		}
	}
	return nil
}

func loadRoot(path string) ([]byte, error) {
	if path == "" {
		return updatefeed.EmbeddedRoot(), nil
	}
	return safefile.ReadRegular(path, maxRootFile)
}

func passphrase(e env, label, file string, confirm bool) (string, error) {
	if file != "" {
		data, err := safefile.ReadRegular(file, maxPassphraseFile)
		if err != nil {
			return "", fmt.Errorf("read the passphrase file: %w", err)
		}
		return strings.TrimRight(string(data), "\r\n"), nil
	}
	first, err := e.prompt(label + " passphrase: ")
	if err != nil {
		return "", err
	}
	if confirm {
		again, err := e.prompt(label + " passphrase again: ")
		if err != nil {
			return "", err
		}
		if again != first {
			return "", errors.New("the two passphrases are different")
		}
	}
	return first, nil
}

func splitList(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func passphrases(e env, labels []string, files []string, confirm bool) ([]string, error) {
	if len(files) != 0 && len(files) != len(labels) {
		return nil, usageError{fmt.Sprintf("-passphrase-files needs %d files, one for each key in the order of the directories", len(labels))}
	}
	out := make([]string, 0, len(labels))
	for i, label := range labels {
		file := ""
		if len(files) != 0 {
			file = files[i]
		}
		secret, err := passphrase(e, label, file, confirm && file == "")
		if err != nil {
			return nil, err
		}
		out = append(out, secret)
	}
	return out, nil
}

func confirmed(e env, yes bool) error {
	if yes {
		return nil
	}
	_, _ = io.WriteString(e.stderr, "Type yes after you compared the list above with the release log on another device: ")
	line, err := bufio.NewReader(e.stdin).ReadString('\n')
	if err != nil && line == "" {
		return errors.New("no confirmation was given")
	}
	if strings.TrimSpace(line) != "yes" {
		return errors.New("the list was not confirmed")
	}
	return nil
}

func writeIssue(path string, issue *tufrepo.Issue) error {
	if path == "" || issue == nil {
		return nil
	}
	return tufrepo.WriteFile(filepath.Dir(path), filepath.Base(path), []byte(issue.Body))
}
