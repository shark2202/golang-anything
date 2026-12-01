//go:build linux

package app

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
)

// Rust names SIGPWR on every Linux target; SIGSTKFLT only on the architectures
// listed in effectstatus_linux_stkflt.go.
func TestLinuxExtraSignalNamesMatchRust(t *testing.T) {
	if got := signalName(syscall.SIGPWR); got != "SIGPWR" {
		t.Fatalf("signalName(SIGPWR) = %q", got)
	}
}

// Uncommon Linux signals keep Rust's names in real DB failure text.
func TestLinuxUncommonSignalsInDatabaseErrorsMatchRust(t *testing.T) {
	cases := []struct {
		name string
		sig  syscall.Signal
	}{
		{"PWR", syscall.SIGPWR},
	}
	for _, c := range cases {
		sink := &EventSink{config: &EffectsConfig{DBReset: fmt.Sprintf("kill -%d $$", int(c.sig))}}
		err := sink.Reset(t.TempDir(), t.TempDir())
		want := fmt.Sprintf("failed (signal: %d (SIG%s)):", int(c.sig), c.name)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: error = %v, want text %q", c.name, err, want)
		}
	}
}
