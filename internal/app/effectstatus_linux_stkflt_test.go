//go:build linux && (386 || amd64 || arm || arm64)

package app

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
)

// Rust names signal 16 SIGSTKFLT on Linux x86/x86_64/arm/aarch64.
func TestLinuxStackFaultSignalNameMatchesRust(t *testing.T) {
	if got := signalName(syscall.SIGSTKFLT); got != "SIGSTKFLT" {
		t.Fatalf("signalName(SIGSTKFLT) = %q", got)
	}
	sink := &EventSink{config: &EffectsConfig{DBReset: fmt.Sprintf("kill -%d $$", int(syscall.SIGSTKFLT))}}
	err := sink.Reset(t.TempDir(), t.TempDir())
	want := fmt.Sprintf("failed (signal: %d (SIGSTKFLT)):", int(syscall.SIGSTKFLT))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want text %q", err, want)
	}
}
