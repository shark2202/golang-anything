package gotarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/model"
)

func TestRecordingLockExcludesOtherWriters(t *testing.T) {
	dir := t.TempDir()
	first, err := TakeRecordingLock(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TakeRecordingLock(dir, 0); err == nil {
		t.Fatal("第二个写者拿到了同一份录制的锁")
	}
	first.Release()
	second, err := TakeRecordingLock(dir, 0)
	if err != nil {
		t.Fatalf("释放后仍拿不到锁：%v", err)
	}
	second.Release()
}

func TestRecoverInterruptedRestoresCases(t *testing.T) {
	dir := t.TempDir()
	casesPath := filepath.Join(dir, "cases.jsonl")
	if err := os.WriteFile(casesPath, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveRestorePoint(dir); err != nil {
		t.Fatal(err)
	}
	// fuzz 追加了用例之后被杀：副本还在。
	if err := os.WriteFile(casesPath, []byte("original\nfuzz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msg, err := RecoverInterrupted(dir)
	if err != nil {
		t.Fatal(err)
	}
	if msg == "" {
		t.Fatal("恢复后没有说明文字")
	}
	body, err := os.ReadFile(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "original\n" {
		t.Fatalf("cases.jsonl = %q，期望恢复成 original", body)
	}
	if msg, err := RecoverInterrupted(dir); err != nil || msg != "" {
		t.Fatalf("第二次恢复 = %q, %v", msg, err)
	}
}

func TestRecoverInterruptedSkipsWhileWriterHoldsTheLock(t *testing.T) {
	dir := t.TempDir()
	casesPath := filepath.Join(dir, "cases.jsonl")
	if err := os.WriteFile(casesPath, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveRestorePoint(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(casesPath, []byte("original\nfuzz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	live, err := TakeRecordingLock(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if msg, err := RecoverInterrupted(dir); err != nil || msg != "" {
		t.Fatalf("写者持锁时不应恢复：%q, %v", msg, err)
	}
	body, _ := os.ReadFile(casesPath)
	if string(body) != "original\nfuzz\n" {
		t.Fatalf("写者持锁时 cases.jsonl 被改动：%q", body)
	}
	live.Release()
	if msg, err := RecoverInterrupted(dir); err != nil || msg == "" {
		t.Fatalf("写者释放后应恢复：%q, %v", msg, err)
	}
}

// 被杀掉的 fuzz --keep 会在 cases.jsonl 里留下录制之外的用例；gate 读录制之前
// 必须先换回原录制，否则 recording 检查会把整个 run 判红（rust 的 take_recovered）。
func TestGateRestoresInterruptedFuzzRecording(t *testing.T) {
	python3(t)
	root := t.TempDir()
	writeSource(t, root, "idmod.py", "def ident(x: int) -> int:\n    return x\n")
	port := t.TempDir()
	m := model.Manifest{
		Lang: model.Python, Root: root, Unit: "idmod.py", SourceRoot: root,
		Module: "idmod", Package: "mod", GoModule: "golang-anything.local/mod",
		Functions: []model.Func{
			{Name: "ident", GoName: "Ident", Params: []model.Param{{Name: "x", Type: model.Type{Kind: model.Int}}},
				Results: []model.Type{{Kind: model.Int}}, Fallible: true},
		},
	}
	if err := WritePort(m, port, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"),
		[]byte("package mod\n\nfunc Ident(x int64) (int64, error) { return x, nil }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(port, RecordOptions{Runs: 2, Count: 4, Timeout: 30 * time.Second}); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := saveRestorePoint(port); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "cases.jsonl"),
		append(append([]byte{}, original...), []byte(`{"fn":"ident","args":[999999],"ok":999999}`+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	checks, ctx, err := GateStreamWithContext(port, GateOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !OutcomeFrom(checks, ctx).Passed {
		for _, c := range checks {
			if !c.Passed {
				t.Fatalf("恢复后 gate 仍失败：%s: %s", c.Name, c.Detail)
			}
		}
	}
	restored, err := os.ReadFile(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(string(restored), string(original)) {
		t.Fatalf("gate 没有恢复录制：%q", restored)
	}
}
