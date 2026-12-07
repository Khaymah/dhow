package app

import (
	"strings"

	lint "github.com/Khaymah/dhow/apps/cli/internal/Lint"
	migrate "github.com/Khaymah/dhow/apps/cli/internal/Migrate"
	output "github.com/Khaymah/dhow/apps/cli/internal/Output"
)

const (
	optionCheck = "check"
	optionWrite = "write"
)

type migrateOptions struct {
	path  string
	lang  string
	check bool
	write bool
	help  bool
}

func runMigrate(args []string, env Env) int {
	return runMigrateWindow(args, env, migrate.CurrentWindow())
}

func runMigrateWindow(args []string, env Env, window migrate.Window) int {
	opts, bad := parseMigrate(args)
	c := catalog(opts.lang, env)
	if opts.help {
		return usage(env.Out, c, ExitValid)
	}
	if bad != nil {
		msg := c.T(bad.key)
		if bad.arg != "" {
			msg = c.T(bad.key, output.Printable(bad.arg))
		}
		say(env.Err, msg, c.T(output.KeyHint))
		return ExitUsage
	}
	path := lint.Resolve(opts.path)
	res, err := migrate.File(path, window)
	if err != nil {
		say(env.Err, c.T(fileErrorKey(err), output.Printable(path)))
		return ExitUsage
	}
	shown := output.Printable(path)
	switch res.Status {
	case migrate.StatusCurrent:
		say(env.Out, c.T(output.KeyMigrateCurrent, shown, res.Version))
		return ExitValid
	case migrate.StatusNeeded:
		if opts.write && !opts.check {
			say(env.Err, c.T(output.KeyMigrateNoWrite, shown, res.Version))
			return ExitUsage
		}
		say(env.Out, c.T(output.KeyMigrateNeeded, shown, res.Version))
		return ExitInvalid
	case migrate.StatusUnsupported:
		say(env.Out, c.T(output.KeyMigrateUnsupported, shown, res.Version))
		return ExitInvalid
	default:
		say(env.Out, c.T(output.KeyMigrateInvalid, shown))
		return ExitInvalid
	}
}

func parseMigrate(args []string) (migrateOptions, *usageError) {
	var opts migrateOptions
	var bad *usageError
	note := func(e *usageError) {
		if bad == nil {
			bad = e
		}
	}
	var paths []string
	onlyPaths := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if onlyPaths || arg == "-" || !strings.HasPrefix(arg, "-") {
			paths = append(paths, arg)
			continue
		}
		if arg == "--" {
			onlyPaths = true
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		switch {
		case (name == "h" || name == "help") && !hasValue:
			opts.help = true
		case name == optionCheck && !hasValue:
			opts.check = true
		case name == optionWrite && !hasValue:
			opts.write = true
		case name != optionLang:
			note(&usageError{key: output.KeyMigrateUnknownOpt, arg: arg})
		case !hasValue && i+1 >= len(args):
			note(&usageError{key: output.KeyMigrateOptionValue, arg: "--" + name})
		default:
			if !hasValue {
				i++
				value = args[i]
			}
			opts.lang = value
		}
	}
	if opts.lang != "" && !output.ValidLang(opts.lang) {
		note(&usageError{key: output.KeyLangInvalid})
	}
	if len(paths) > 1 {
		note(&usageError{key: output.KeyMigrateTooMany})
	}
	if len(paths) > 0 {
		opts.path = paths[0]
	}
	return opts, bad
}
