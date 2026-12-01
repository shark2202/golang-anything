package app

import (
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

func TestShellStartErrorNamesMissingProgram(t *testing.T) {
	err := shellStartError("true", &exec.Error{Name: "sh", Err: exec.ErrNotFound})
	want := "`sh` not found on PATH; run `golang-anything doctor`"
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestShellErrorDetailUsesRustOSErrorShape(t *testing.T) {
	if got := shellErrorDetail(syscall.Errno(2)); !strings.HasSuffix(got, " (os error 2)") {
		t.Fatalf("detail = %q", got)
	}
}
