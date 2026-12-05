package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThePgToolGetsAnOpenStdinAndStdoutWhenTheCallerPassesNone(t *testing.T) {
	tool := filepath.Join(t.TempDir(), "fake-pg-restore")
	body := "#!/bin/sh\n[ -e /proc/self/fd/0 ] || exit 4\nprintf 'toc\\n' >&1 || exit 5\n"
	if err := os.WriteFile(tool, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	target := pgTarget{dbname: "postgres://dhow@127.0.0.1/none"}
	if err := target.run(t.Context(), []string{tool}, []string{"--list"}, nil, nil); err != nil {
		t.Fatalf("the tool saw a closed stdin or stdout, as pg_restore --list did on a real host: %v", err)
	}
}
