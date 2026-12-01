//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package app

import (
	"fmt"
	"syscall"
	"testing"
)

func TestBSDSignalNamesMatchRust(t *testing.T) {
	for _, c := range []struct {
		sig  syscall.Signal
		name string
	}{
		{syscall.SIGEMT, "SIGEMT"},
		{syscall.SIGINFO, "SIGINFO"},
	} {
		if got := signalName(c.sig); got != c.name {
			t.Fatalf("signalName(%d) = %q, want %q", int(c.sig), got, c.name)
		}
		want := fmt.Sprintf("signal: %d (%s)", int(c.sig), c.name)
		if got := signalStatus(c.sig); got != want {
			t.Fatalf("signalStatus(%d) = %q, want %q", int(c.sig), got, want)
		}
	}
}
