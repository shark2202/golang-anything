package obligations

import (
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/a.py", "def a(x):\n    return x\n\ndef b(x):\n    return x\n")
	port := filepath.Join(root, "go", "a")
	if err := os.MkdirAll(port, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gotarget.WriteManifest(port, model.Manifest{
		Lang: model.Python, Root: root, Unit: "src/a.py", SourceRoot: filepath.Join(root, "src"),
		Module: "a", Package: "a", GoModule: "golang-anything.local/a",
		Functions: []model.Func{
			{Name: "a", GoName: "A", Fallible: true},
			{Name: "b", GoName: "B", Fallible: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	write("go/a/cases.jsonl", `{"fn":"a","args":[1],"ok":1}`+"\n")
	return root
}

func TestBuildAndEvidence(t *testing.T) {
	root := fixture(t)
	ledger, err := Build(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if ledger.Language != model.Python || ledger.Shape != "library" {
		t.Fatalf("ledger = %+v", ledger)
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	for _, id := range []string{"export:src/a.py#a", "export:src/a.py#b"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if e := ev.For("export:src/a.py#a"); e == nil || e.Uncovered || len(e.Covered) == 0 {
		t.Fatalf("a evidence = %+v", e)
	}
	if e := ev.For("export:src/a.py#b"); e == nil || !e.Uncovered {
		t.Fatalf("b evidence = %+v", e)
	}
}

func TestWaiveAttestStanding(t *testing.T) {
	root := fixture(t)
	ledger, err := Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	if standing := Check(ledger, ev, dec); standing.Passed {
		t.Fatal("nothing recorded and nothing attested should not stand")
	}
	if _, err := Waive(root, []string{"export:src/a.py#a"}, "made up"); err == nil {
		t.Fatal("waiving a covered obligation was accepted")
	}
	if _, err := Waive(root, []string{"export:src/a.py#b"}, " "); err == nil {
		t.Fatal("empty reason was accepted")
	}
	waived, err := Waive(root, []string{"export:*#b"}, "kept in Python")
	if err != nil {
		t.Fatal(err)
	}
	if len(waived) != 1 || waived[0] != "export:src/a.py#b" {
		t.Fatalf("waived = %v", waived)
	}
	if _, err := Attest(root, []Family{FamilyExport}, "all"); err == nil {
		t.Fatal("attesting the complete export family was accepted")
	}
	for _, family := range []Family{FamilyCommand, FamilyFlag, FamilyRoute, FamilyEnv, FamilyErrorPath} {
		if _, err := Attest(root, []Family{family}, "checked by hand"); err != nil {
			t.Fatalf("attest %s: %v", family, err)
		}
	}
	dec, err = LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err = Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err = CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if standing := Check(ledger, ev, dec); !standing.Passed {
		t.Fatalf("standing blockers = %+v", standing.Blockers)
	}
	if _, err := Attest(root, []Family{FamilyCommand}, "again"); err == nil {
		t.Fatal("attesting the same ledger twice was accepted")
	}
	// A changed family invalidates its attestation: add a recorded command.
	appDir := filepath.Join(root, "go", "app-cases")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "golang-anything.json"), []byte(`{"schema":"golang-anything/app-cases@1","name":"a","run":["python3","app.py"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "cases.jsonl"), []byte(`{"name":"run","args":["serve"],"expect":{"exit":0}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger, err = Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	dec, err = LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	ev, err = CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	standing := Check(ledger, ev, dec)
	found := false
	for _, b := range standing.Blockers {
		if b.Kind == "attest" && b.Family == FamilyCommand {
			found = true
		}
	}
	if !found {
		t.Fatalf("changed ledger did not invalidate attestation: %+v", standing.Blockers)
	}
}

func TestBindAndWrite(t *testing.T) {
	root := fixture(t)
	bound, err := Bind(root, []string{"export:src/a.py#b"}, "the original kept it")
	if err != nil {
		t.Fatal(err)
	}
	if len(bound) != 1 {
		t.Fatalf("bound = %v", bound)
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	if !dec.Bound("export:src/a.py#b") {
		t.Fatal("bind was not readable")
	}
	if _, err := os.Stat(filepath.Join(root, BindingsFile)); err != nil {
		t.Fatalf("bindings file: %v", err)
	}
	ledger, err := Build(root, "")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteLedger(root, ledger); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteEvidence(root, ev); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{LedgerFile, EvidenceFile} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
}
