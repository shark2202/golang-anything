package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// 沙箱必须真的拒绝写仓库、允许写 scratch；缺工具时测试跳过而不是假绿。
func TestSandboxReadOnlyRepoWritableScratch(t *testing.T) {
	if _, err := Tool(); err != nil {
		t.Skip(err)
	}
	repo := t.TempDir()
	scratch := t.TempDir()
	marker := filepath.Join(repo, "marker")
	if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(script string) error {
		cmd := exec.Command("/bin/sh", "-c", script)
		cmd.Dir = repo
		wrapped, err := Wrap(cmd, Options{ReadOnly: repo, Scratch: scratch})
		if err != nil {
			t.Fatal(err)
		}
		return wrapped.Run()
	}
	if err := run("touch " + filepath.Join(repo, "written")); err == nil {
		t.Fatal("沙箱内写仓库应该失败")
	}
	if err := run("touch " + filepath.Join(scratch, "written")); err != nil {
		t.Fatalf("沙箱内写 scratch 应该成功：%v", err)
	}
	if err := run("cat " + marker); err != nil {
		t.Fatalf("沙箱内读仓库应该成功：%v", err)
	}
	// 没有 loopback 时网络必须被拒绝。用 python 的 socket 连接，避免依赖 curl。
	if py, err := exec.LookPath("python3"); err == nil {
		cmd := exec.Command(py, "-c", "import socket; socket.create_connection(('1.1.1.1', 80), 2)")
		cmd.Dir = repo
		wrapped, err := Wrap(cmd, Options{ReadOnly: repo, Scratch: scratch})
		if err != nil {
			t.Fatal(err)
		}
		if err := wrapped.Run(); err == nil {
			t.Fatal("沙箱内联网应该失败")
		}
	}
}
