package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOfficialVercelMS(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/vercel-ms", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/index.ts", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port, "--count", "120", "--inputs", filepath.Join(repo, "inputs.jsonl")); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port, "--held-out-seed", "1"); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
	// 新种子的输入不进录制；它抓到了 colorsys 的浮点结合顺序和 JDK 的 ß 大小写，
	// 所以固定 seed 留在这里防回归。
	if code := run(t, "fuzz", port, "--cases", "40", "--seed", "1"); code != 0 {
		t.Fatalf("fuzz 退出码 = %d", code)
	}
	if code := run(t, "bench", port, "--min-ms", "10"); code != 0 {
		t.Fatalf("bench 退出码 = %d", code)
	}
}

func TestOfficialColorsys(t *testing.T) {
	if _, ok := proc.FindPython(); !ok {
		t.Skip("no python3 or python")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/python-colorsys", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/colorsys_pkg/colorsys.py", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port, "--count", "120"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port, "--held-out-seed", "1"); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
	// 新种子的输入不进录制；它抓到了 colorsys 的浮点结合顺序和 JDK 的 ß 大小写，
	// 所以固定 seed 留在这里防回归。
	if code := run(t, "fuzz", port, "--cases", "40", "--seed", "1"); code != 0 {
		t.Fatalf("fuzz 退出码 = %d", code)
	}
	if code := run(t, "bench", port, "--min-ms", "10"); code != 0 {
		t.Fatalf("bench 退出码 = %d", code)
	}
}

func TestOfficialJDK(t *testing.T) {
	_, _, ok := proc.FindJava()
	if !ok {
		t.Skip("no runnable JDK")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/java-jdk", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/main/java/com/example/jdk/Jdk.java", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	// port 依赖 golang.org/x/text 做完整 Unicode 大小写；把固定版本的 go.mod 带过去，
	// 免得 go run -mod=mod 每次去解析最新版本。
	copyFile(t, filepath.Join(repo, "port-go.mod"), filepath.Join(port, "go.mod"))
	copyFile(t, filepath.Join(repo, "port-go.sum"), filepath.Join(port, "go.sum"))
	if code := run(t, "record", port, "--count", "120"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port, "--held-out-seed", "1"); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
	// 新种子的输入不进录制；它抓到了 colorsys 的浮点结合顺序和 JDK 的 ß 大小写，
	// 所以固定 seed 留在这里防回归。
	if code := run(t, "fuzz", port, "--cases", "40", "--seed", "1"); code != 0 {
		t.Fatalf("fuzz 退出码 = %d", code)
	}
	if code := run(t, "bench", port, "--min-ms", "10"); code != 0 {
		t.Fatalf("bench 退出码 = %d", code)
	}
}

func TestOfficialFuse(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/real/fuse", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "src/rust/relevance.ts", "--package", "relevance", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	copyFile(t, filepath.Join(repo, "nfd.go"), filepath.Join(port, "nfd.go"))
	copyFile(t, filepath.Join(repo, "cases.jsonl"), filepath.Join(port, "cases.jsonl"))
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	m.SourceLines = 1500
	if err := gotarget.WriteManifest(port, m); err != nil {
		t.Fatal(err)
	}
	srcHash, err := gotarget.SourceHash(m)
	if err != nil {
		t.Fatal(err)
	}
	casesHash, count, err := gotarget.CasesHash(filepath.Join(port, "cases.jsonl"), 0)
	if err != nil {
		t.Fatal(err)
	}
	rf := model.RecordedFrom{
		Schema:         "golang-anything/recorded-from@1",
		Lang:           model.Ts,
		Unit:           m.Unit,
		SourceHash:     srcHash,
		CasesHash:      casesHash,
		Cases:          count,
		FloatTolerance: 1e-15,
		RecordedAt:     "official",
	}
	b, err := json.MarshalIndent(rf, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(port, "recorded-from.json"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port, "--held-out-seed", "1"); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
	// 上游源码在 fixture 里，held-out 必须真的跑，不能再静默 skip。
	seed := uint64(1)
	checks, _, err := gotarget.GateStreamWithContext(port, gotarget.GateOptions{HeldOutCases: 50, HeldOutSeed: &seed}, nil)
	if err != nil {
		t.Fatal(err)
	}
	held := false
	for _, c := range checks {
		if c.Name != "held-out" {
			continue
		}
		held = true
		if !c.Passed {
			t.Fatalf("held-out 失败：%s", c.Detail)
		}
		if strings.HasPrefix(c.Detail, "skipped") {
			t.Fatalf("held-out 被跳过：%s", c.Detail)
		}
	}
	if !held {
		t.Fatal("gate 没有 held-out 检查")
	}
}
