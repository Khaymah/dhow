package main

import (
	"flag"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const noNewPrivsChild = "dhow-no-new-privs-child"

func TestNoNewPrivsIsReadFromTheStatusFile(t *testing.T) {
	cases := map[string]struct {
		status string
		want   bool
	}{
		"on":      {status: "Name:\tdhow-server\nNoNewPrivs:\t1\nSeccomp:\t2\n", want: true},
		"off":     {status: "Name:\tdhow-server\nNoNewPrivs:\t0\n", want: false},
		"missing": {status: "Name:\tdhow-server\n", want: false},
		"garbage": {status: "NoNewPrivs:\t10\n", want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := noNewPrivsOn([]byte(tc.status)); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTheDryRunTurnsOnNoNewPrivsForTheWholeProcess(t *testing.T) {
	out, err := exec.Command(os.Args[0], "-test.run=^TestNoNewPrivsChildProcess$", "--", noNewPrivsChild).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(string(out), "threads with no_new_privs: all") {
		t.Fatalf("the restarted process has a thread without no_new_privs: %s", out)
	}
}

func TestNoNewPrivsChildProcess(t *testing.T) {
	if flag.Arg(0) != noNewPrivsChild {
		t.Skip("runs only as the child of TestTheDryRunTurnsOnNoNewPrivsForTheWholeProcess")
	}
	if err := dropNewPrivileges(); err != nil {
		t.Fatal(err)
	}
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		status, err := os.ReadFile("/proc/self/task/" + task.Name() + "/status")
		if err != nil {
			t.Fatal(err)
		}
		if !noNewPrivsOn(status) {
			t.Fatalf("thread %s has no_new_privs off", task.Name())
		}
	}
	if _, err := os.Stdout.WriteString("threads with no_new_privs: all\n"); err != nil {
		t.Fatal(err)
	}
}
