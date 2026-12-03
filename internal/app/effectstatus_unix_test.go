//go:build unix

package app

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
)

// Rust 的 ExitStatus 显示把认识的名字放进括号；不认识的信号只写编号。
func TestSignalNamesMatchRust(t *testing.T) {
	cases := []struct {
		sig  syscall.Signal
		name string
	}{
		{syscall.SIGHUP, "SIGHUP"},
		{syscall.SIGINT, "SIGINT"},
		{syscall.SIGQUIT, "SIGQUIT"},
		{syscall.SIGILL, "SIGILL"},
		{syscall.SIGTRAP, "SIGTRAP"},
		{syscall.SIGABRT, "SIGABRT"},
		{syscall.SIGBUS, "SIGBUS"},
		{syscall.SIGFPE, "SIGFPE"},
		{syscall.SIGKILL, "SIGKILL"},
		{syscall.SIGUSR1, "SIGUSR1"},
		{syscall.SIGSEGV, "SIGSEGV"},
		{syscall.SIGUSR2, "SIGUSR2"},
		{syscall.SIGPIPE, "SIGPIPE"},
		{syscall.SIGALRM, "SIGALRM"},
		{syscall.SIGTERM, "SIGTERM"},
		{syscall.SIGCHLD, "SIGCHLD"},
		{syscall.SIGCONT, "SIGCONT"},
		{syscall.SIGSTOP, "SIGSTOP"},
		{syscall.SIGTSTP, "SIGTSTP"},
		{syscall.SIGTTIN, "SIGTTIN"},
		{syscall.SIGTTOU, "SIGTTOU"},
		{syscall.SIGURG, "SIGURG"},
		{syscall.SIGXCPU, "SIGXCPU"},
		{syscall.SIGXFSZ, "SIGXFSZ"},
		{syscall.SIGVTALRM, "SIGVTALRM"},
		{syscall.SIGPROF, "SIGPROF"},
		{syscall.SIGWINCH, "SIGWINCH"},
		{syscall.SIGIO, "SIGIO"},
		{syscall.SIGSYS, "SIGSYS"},
	}
	for _, c := range cases {
		if got := signalName(c.sig); got != c.name {
			t.Errorf("signalName(%d) = %q, want %q", int(c.sig), got, c.name)
		}
		want := fmt.Sprintf("signal: %d (%s)", int(c.sig), c.name)
		if got := signalStatus(c.sig); got != want {
			t.Errorf("signalStatus(%d) = %q, want %q", int(c.sig), got, want)
		}
	}
	// A signal Rust does not name gets no parenthesised description.
	if got := signalStatus(syscall.Signal(0)); got != "signal: 0" {
		t.Fatalf("unnamed signal = %q", got)
	}
	// A core-dumping signal keeps Rust's trailing `(core dumped)`.
	if got := signalStatusCore(syscall.SIGABRT, true); got != "signal: 6 (SIGABRT) (core dumped)" {
		t.Fatalf("core-dumped signal = %q", got)
	}
	if got := signalStatusCore(syscall.Signal(0), true); got != "signal: 0 (core dumped)" {
		t.Fatalf("unnamed core-dumped signal = %q", got)
	}
}

// Uncommon terminating signals keep Rust's names in real DB failure text.
func TestUncommonSignalsInDatabaseErrorsMatchRust(t *testing.T) {
	cases := []struct {
		name string
		sig  syscall.Signal
	}{
		{"XCPU", syscall.SIGXCPU},
		{"XFSZ", syscall.SIGXFSZ},
		{"VTALRM", syscall.SIGVTALRM},
		{"PROF", syscall.SIGPROF},
		{"SYS", syscall.SIGSYS},
	}
	for _, c := range cases {
		sink := &EventSink{config: &EffectsConfig{DBReset: fmt.Sprintf("kill -%d $$", int(c.sig))}}
		err := sink.Reset(t.TempDir(), t.TempDir())
		// Linux 可以在信号后追加 " (core dumped)"；只要求前缀一致。
		want := fmt.Sprintf("failed (signal: %d (SIG%s)", int(c.sig), c.name)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: error = %v, want text %q", c.name, err, want)
		}
	}
}
