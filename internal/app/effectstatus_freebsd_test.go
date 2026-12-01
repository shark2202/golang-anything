//go:build freebsd

package app

import (
	"syscall"
	"testing"
)

// Rust names FreeBSD's SIGTHR and SIGLIBRT in addition to the BSD EMT/INFO.
func TestFreeBSDSignalNamesMatchRust(t *testing.T) {
	for _, c := range []struct {
		sig  syscall.Signal
		name string
	}{
		{syscall.SIGEMT, "SIGEMT"},
		{syscall.SIGINFO, "SIGINFO"},
		{syscall.SIGTHR, "SIGTHR"},
		{syscall.SIGLIBRT, "SIGLIBRT"},
	} {
		if got := signalName(c.sig); got != c.name {
			t.Fatalf("signalName(%d) = %q, want %q", int(c.sig), got, c.name)
		}
	}
}
