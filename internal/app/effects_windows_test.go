//go:build windows

package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Go's exec env dedup special-cases a leading "="; an empty --effect-env name
// must survive that pass and reach the child environment block.
func TestEmptyEffectEnvNameSurvivesWindowsEnvDedup(t *testing.T) {
	sinks, err := StartSinks(&EffectsConfig{HTTP: true, Env: map[string]string{"": "http-url"}})
	if err != nil {
		t.Fatal(err)
	}
	defer sinks.Close()
	want := ""
	for _, entry := range sinks.Env() {
		if strings.HasPrefix(entry, "=") {
			want = entry
		}
	}
	if want == "" {
		t.Fatalf("no empty-name entry in %#v", sinks.Env())
	}
	cmd := exec.Command("cmd", "/C", "exit 0")
	cmd.Env = append(os.Environ(), sinks.Env()...)
	found := false
	for _, entry := range cmd.Environ() {
		if entry == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("cmd.Environ() lost %q: %#v", want, cmd.Environ())
	}
}
