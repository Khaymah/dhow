package main

import (
	"fmt"
	"os"
)

const usage = "usage: feedgen init -state DIR -root-out FILE -tls-out DIR -host IP\n       feedgen publish -state DIR -out DIR VERSION=BINARY...\n       feedgen serve -state DIR -dir DIR -bins DIR -cert FILE -key FILE -addr ADDRESS\n"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "feedgen: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch args[0] {
	case "init":
		return initState(args[1:])
	case "publish":
		return publish(args[1:])
	case "serve":
		return serve(args[1:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
		return nil
	}
}
