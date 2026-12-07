package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

const defaultBase = "https://khaymah.github.io/dhow/"

func build(root, outDir, base string) error {
	s := newSite(root, outDir, base)
	if err := s.load(); err != nil {
		return fmt.Errorf("read the docs: %w", err)
	}
	s.checkStructure()
	s.renderAll()
	s.checkNav()
	if err := s.err(); err != nil {
		return err
	}
	return s.write()
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("docs-site", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root that holds docs/ and docs/en/")
	out := fs.String("out", "dist/docs-site", "directory the static site is written to")
	base := fs.String("base", defaultBase, "public URL of the site, used for canonical and alternate links")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := build(*root, *out, *base); err != nil {
		return report(stderr, 1, "docs-site: %v\n", err)
	}
	return report(stdout, 0, "docs-site: wrote %s\n", *out)
}

func report(w io.Writer, code int, format string, args ...any) int {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return 1
	}
	return code
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
