package app

import (
	"errors"
	"flag"
	"io"
)

const (
	CommandUpdate  = "update"
	UpdateApply    = "apply"
	UpdateStatus   = "status"
	UpdateRollback = "rollback"
	UpdateRecover  = "recover"
	UpdateGate     = "gate"
	updateUsage    = "usage: dhow-server update apply | status | gate | rollback [--confirm VERSION] | recover [--no-start] [--manual]; " +
		"apply, rollback and recover run as root, and apply reads the request that the server wrote"
)

var ErrUpdateUsage = errors.New(updateUsage)

type UpdateOptions struct {
	Command string
	Confirm string
	NoStart bool
	Manual  bool
}

func ParseUpdateArgs(args []string) (UpdateOptions, error) {
	if len(args) == 0 {
		return UpdateOptions{}, ErrUpdateUsage
	}
	opts := UpdateOptions{Command: args[0]}
	flags := flag.NewFlagSet(CommandUpdate+" "+opts.Command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch opts.Command {
	case UpdateApply, UpdateStatus, UpdateGate:
	case UpdateRollback:
		flags.StringVar(&opts.Confirm, "confirm", "", "")
	case UpdateRecover:
		flags.BoolVar(&opts.NoStart, "no-start", false, "")
		flags.BoolVar(&opts.Manual, "manual", false, "")
	default:
		return UpdateOptions{}, ErrUpdateUsage
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return UpdateOptions{}, ErrUpdateUsage
	}
	return opts, nil
}
