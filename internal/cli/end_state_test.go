package cli

import (
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/gotarget"
)

// bridge --end-state：写入 manifest 的 end_state（rust 的 bridge::set_end_state），
// 取值错误在写盘之前就拒绝。
func TestBridgeEndState(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/python", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "textkit/slug.py", "--out", port, "--end-state", "scaffold"); code != 0 {
		t.Fatalf("bridge --end-state scaffold 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if m.EndState != "scaffold" {
		t.Fatalf("manifest end_state = %q，期望 scaffold", m.EndState)
	}
	bad := filepath.Join(t.TempDir(), "bad")
	if code := run(t, "bridge", repo, "textkit/slug.py", "--out", bad, "--end-state", "nope"); code != 2 {
		t.Fatalf("--end-state nope 退出码 = %d，期望 2", code)
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("--end-state 取值错误时不应写出端口")
	}
}
