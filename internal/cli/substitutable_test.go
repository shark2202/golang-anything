package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/proc"
)

// TestSubstitutabilityS1 验证 S1：原 Python 调用点不变，宿主通过 ctypes
// 加载 c-shared 回桥，行为与直接调用原实现一致。
func TestSubstitutabilityS1(t *testing.T) {
	python, ok := proc.FindPython()
	if !ok {
		t.Skip("no python3 or python")
	}
	requireCShared(t)

	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub1", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "textkit/slug.py", "--kind", "c-shared", "--out", port); code != 0 {
		t.Fatalf("bridge --kind c-shared 退出码 = %d", code)
	}
	addXText(t, port)
	manifest, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(manifest))
	header := strings.TrimSuffix(lib, filepath.Ext(lib)) + ".h"
	if _, err := os.Stat(lib); err != nil {
		t.Fatalf("共享库：%v", err)
	}
	hdr, err := os.ReadFile(header)
	if err != nil {
		t.Fatalf("C 头文件：%v", err)
	}
	for _, symbol := range []string{"GoCall", "GoFree"} {
		if !bytes.Contains(hdr, []byte(symbol)) {
			t.Fatalf("头文件缺少 %s：\n%s", symbol, hdr)
		}
	}

	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "build", port, "--kind", "c-shared"); code != 0 {
		t.Fatalf("build --kind c-shared 退出码 = %d", code)
	}

	app := filepath.Join(repo, "app.py")
	before, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	original := runPython(t, python, repo, app)
	bridged := runPython(t, python, filepath.Join(port, gotarget.WrapperDir)+string(os.PathListSeparator)+repo, app)
	if original != bridged {
		t.Fatalf("调用点输出不同：\n原实现：\n%s\nGo 回桥：\n%s", original, bridged)
	}
	after, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("调用点 app.py 被修改")
	}
	if !strings.Contains(bridged, "ValueError: limit must not be negative") {
		t.Fatalf("错误映射没有到达调用点：\n%s", bridged)
	}

	// 用 record 的同一驱动把每条录制用例分别交给原模块和 wrapper：
	// 导入方式不变，只换 sys.path 的第一项。
	driver := filepath.Join(port, ".golang-anything", "record_driver.py")
	cases := filepath.Join(port, "cases.jsonl")
	origReplay := filepath.Join(t.TempDir(), "original.jsonl")
	goReplay := filepath.Join(t.TempDir(), "go.jsonl")
	runPythonDriver(t, python, driver, repo, cases, origReplay)
	runPythonDriver(t, python, driver, filepath.Join(port, gotarget.WrapperDir), cases, goReplay)
	origLines, err := os.ReadFile(origReplay)
	if err != nil {
		t.Fatal(err)
	}
	goLines, err := os.ReadFile(goReplay)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origLines, goLines) {
		t.Fatalf("回放不一致：\n原实现：\n%s\nGo 回桥：\n%s", origLines, goLines)
	}

	checks, err := gotarget.Gate(port)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range checks {
		if !check.Passed {
			t.Fatalf("gate %s 失败：%+v", check.Name, check)
		}
	}
	passed := false
	for _, check := range checks {
		if check.Name == "abi" {
			passed = check.Passed
		}
	}
	if !passed {
		t.Fatalf("gate 没有 ABI 检查：%+v", checks)
	}
}

func TestCSharedBridgeLanguages(t *testing.T) {
	requireCShared(t)
	for _, tc := range []struct{ fixture, unit, wrapper string }{
		{"../../testdata/ts", "textkit/slug.ts", "node/textkit/slug.ts"},
		{"../../testdata/java", "demo/src/main/java/com/example/TextKit.java", "java/com/example/TextKit.java"},
	} {
		t.Run(strings.TrimPrefix(filepath.Ext(tc.unit), "."), func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "repo")
			copyTree(t, tc.fixture, repo)
			port := filepath.Join(t.TempDir(), "port")
			if code := run(t, "bridge", repo, tc.unit, "--kind", "c-shared", "--out", port); code != 0 {
				t.Fatalf("bridge --kind c-shared 退出码 = %d", code)
			}
			m, err := gotarget.ReadManifest(port)
			if err != nil {
				t.Fatal(err)
			}
			lib := filepath.Join(port, gotarget.SharedLibName(m))
			header := strings.TrimSuffix(lib, filepath.Ext(lib)) + ".h"
			for _, path := range []string{lib, header, filepath.Join(port, gotarget.WrapperDir, tc.wrapper)} {
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("缺少 %s：%v", path, err)
				}
			}
		})
	}
}

func pythonEnv(pythonPath string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PYTHONPATH=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PYTHONPATH="+pythonPath)
}

func runPython(t *testing.T, python, pythonPath, script string) string {
	t.Helper()
	cmd := exec.Command(python, script)
	cmd.Env = pythonEnv(pythonPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python %s：%v\n%s", script, err, out)
	}
	return string(out)
}

func runPythonDriver(t *testing.T, python, driver, sourceRoot, cases, out string) {
	t.Helper()
	cmd := exec.Command(python, driver, sourceRoot, "textkit.slug", cases, out)
	cmd.Env = pythonEnv(sourceRoot)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("回放驱动：%v\n%s", err, output)
	}
}
