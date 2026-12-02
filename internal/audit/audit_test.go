package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/version"
)

func TestAppendReadAndText(t *testing.T) {
	repo := t.TempDir()
	if ok := Record(repo, Entry{Command: "enable", Change: "on", Functions: []string{"slug"}, Files: []string{"mod.py"}}); !ok {
		t.Fatal("Record failed")
	}
	if ok := Gate(repo, false, 2, 3, []string{"behavior"}, []string{"note"}, &Count{Matched: 3, Total: 4}); !ok {
		t.Fatal("Gate failed")
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if log.Schema != "golang-anything/log@1" || len(log.Entries) != 2 || log.Unreadable != 0 {
		t.Fatalf("log = %+v", log)
	}
	first := log.Entries[0]
	if first.Time == "" || first.Version != version.Version || first.Command != "enable" || first.Change != "on" {
		t.Fatalf("entry = %+v", first)
	}
	text := Text(log)
	for _, want := range []string{"enable", "switched on", "gate failed: 2/3 checks", "note"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text 缺少 %q：\n%s", want, text)
		}
	}
}

func TestAppendRepairsTornLineAndCountsUnreadable(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, File)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"time":"x"`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok := Record(repo, Entry{Command: "gate", Change: "gate"}); !ok {
		t.Fatal("Record failed")
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if log.Unreadable != 1 || len(log.Entries) != 1 || log.Entries[0].Command != "gate" {
		t.Fatalf("log = %+v", log)
	}
}

func TestReadMissingLogIsEmpty(t *testing.T) {
	log, err := Read(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Entries) != 0 || log.Unreadable != 0 {
		t.Fatalf("log = %+v", log)
	}
}
