package podman

import (
	"encoding/json"
	"slices"
	"testing"
)

type seccompArg struct {
	Index    int
	Value    uint64
	ValueTwo uint64
	Op       string
}

type seccompRule struct {
	Names    []string
	Action   string
	ErrnoRet *int
	Args     []seccompArg
}

type seccompArch struct {
	Architecture     string
	SubArchitectures []string
}

type seccompDoc struct {
	DefaultAction   string
	DefaultErrnoRet int
	ArchMap         []seccompArch
	Syscalls        []seccompRule
}

const (
	actErrno = "SCMP_ACT_ERRNO"
	actAllow = "SCMP_ACT_ALLOW"
	eperm    = 1
	enosys   = 38
)

var adr0043Blocked = []string{
	"add_key", "bpf", "io_uring_enter", "io_uring_register", "io_uring_setup", "keyctl", "mount", "perf_event_open",
	"pivot_root", "ptrace", "request_key", "setns", "umount2", "unshare", "userfaultfd",
}

func loadProfile(t *testing.T) seccompDoc {
	t.Helper()
	var doc seccompDoc
	if err := json.Unmarshal(seccompProfile, &doc); err != nil {
		t.Fatalf("the embedded seccomp profile does not parse: %v", err)
	}
	return doc
}

func TestTheDefaultActionDeniesWithENOSYS(t *testing.T) {
	doc := loadProfile(t)
	if doc.DefaultAction != actErrno || doc.DefaultErrnoRet != enosys {
		t.Fatalf("the default action must be ENOSYS, got %s/%d", doc.DefaultAction, doc.DefaultErrnoRet)
	}
}

func TestEverySyscallADR0043RequiresBlockedIsBlocked(t *testing.T) {
	blocked := blockedWithEPERM(t)
	for _, name := range adr0043Blocked {
		if !slices.Contains(blocked, name) {
			t.Errorf("ADR-0043 requires %s to be blocked, but the profile does not block it with EPERM", name)
		}
	}
}

func TestExtraMountSyscallsBeyondADR0043AreAlsoBlocked(t *testing.T) {
	blocked := blockedWithEPERM(t)
	for _, name := range []string{"fsopen", "fsmount", "fsconfig", "fspick", "move_mount", "open_tree", "mount_setattr", "umount"} {
		if !slices.Contains(blocked, name) {
			t.Errorf("ADR-0055 also blocks %s so the new mount API cannot stand in for mount()", name)
		}
	}
}

func TestTheBlockedListMatchesTheEmbeddedProfile(t *testing.T) {
	doc := loadProfile(t)
	var dedicated []string
	for _, r := range doc.Syscalls {
		if r.Action == actErrno && r.ErrnoRet != nil && *r.ErrnoRet == eperm && len(r.Args) == 0 &&
			slices.Contains(r.Names, "ptrace") && slices.Contains(r.Names, "bpf") {
			dedicated = r.Names
		}
	}
	want := append([]string(nil), BlockedSyscalls...)
	got := append([]string(nil), dedicated...)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(want, got) {
		t.Fatalf("BlockedSyscalls (%v) does not match the dedicated EPERM rule (%v)", want, got)
	}
	for _, name := range adr0043Blocked {
		if !slices.Contains(BlockedSyscalls, name) {
			t.Errorf("BlockedSyscalls is missing the ADR-0043 syscall %s", name)
		}
	}
}

func TestClone3ReturnsENOSYSAndCloneIsNamespaceRestricted(t *testing.T) {
	doc := loadProfile(t)
	var clone3ok, cloneMasked bool
	for _, r := range doc.Syscalls {
		if slices.Contains(r.Names, "clone3") && r.Action == actErrno && r.ErrnoRet != nil && *r.ErrnoRet == enosys {
			clone3ok = true
		}
		if slices.Contains(r.Names, "clone") && r.Action == actAllow {
			for _, a := range r.Args {
				if a.Op == "SCMP_CMP_MASKED_EQ" && a.Value != 0 {
					cloneMasked = true
				}
			}
		}
	}
	if !clone3ok {
		t.Error("clone3 must return ENOSYS so libc falls back to the filterable clone")
	}
	if !cloneMasked {
		t.Error("clone must be allowed only when it creates no new namespace (a masked-equal arg)")
	}
}

func TestNoAllowRuleReopensABlockedSyscall(t *testing.T) {
	doc := loadProfile(t)
	forbidden := append([]string(nil), BlockedSyscalls...)
	forbidden = append(forbidden, "clone3")
	for _, r := range doc.Syscalls {
		if r.Action != actAllow || len(r.Args) > 0 {
			continue
		}
		for _, name := range r.Names {
			if slices.Contains(forbidden, name) {
				t.Errorf("an unconditional allow rule reopens the blocked syscall %s", name)
			}
		}
	}
}

func blockedWithEPERM(t *testing.T) []string {
	doc := loadProfile(t)
	var out []string
	for _, r := range doc.Syscalls {
		if r.Action == actErrno && r.ErrnoRet != nil && *r.ErrnoRet == eperm && len(r.Args) == 0 {
			out = append(out, r.Names...)
		}
	}
	return out
}

func TestSocketIsAllowedOnlyForUnixInetAndNetlink(t *testing.T) {
	doc := loadProfile(t)
	allowed := []uint64{1, 2, 10, 16}
	found := 0
	for _, r := range doc.Syscalls {
		if r.Action != actAllow || !slices.Contains(r.Names, "socket") {
			continue
		}
		found++
		var family *seccompArg
		for i := range r.Args {
			if r.Args[i].Index == 0 && r.Args[i].Op == "SCMP_CMP_EQ" {
				family = &r.Args[i]
			}
		}
		if family == nil || !slices.Contains(allowed, family.Value) {
			t.Errorf("an allow rule for socket does not pin the address family to unix, inet, inet6 or netlink: %+v", r.Args)
		}
	}
	if found == 0 {
		t.Fatal("no allow rule for socket")
	}
}

func TestThirtyTwoBitX86IsOutOfTheProfileSoSocketcallCannotBypassTheSocketFilter(t *testing.T) {
	doc := loadProfile(t)
	for _, a := range doc.ArchMap {
		if slices.Contains(a.SubArchitectures, "SCMP_ARCH_X86") || a.Architecture == "SCMP_ARCH_X86" {
			t.Errorf("32-bit x86 reaches sockets through socketcall, whose address family the filter cannot see: %+v", a)
		}
	}
	for _, r := range doc.Syscalls {
		if slices.Contains(r.Names, "socketcall") {
			t.Errorf("no rule may name socketcall: libseccomp builds it from the socket rules, and a second rule makes crun refuse the profile: %+v", r)
		}
	}
	if slices.Contains(BlockedSyscalls, "socketcall") {
		t.Error("BlockedSyscalls must not list socketcall")
	}
}
