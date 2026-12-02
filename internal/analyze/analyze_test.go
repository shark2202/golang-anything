package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
)

func makePort(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gotarget.WriteManifest(dir, model.Manifest{
		Lang:    model.Python,
		Unit:    "slug.py",
		Package: "slug",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cases.jsonl"), []byte("{}\n{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPortsWithExtraCrates(t *testing.T) {
	root := t.TempDir()
	makePort(t, filepath.Join(root, "go", "inside"))
	extra := t.TempDir()
	makePort(t, filepath.Join(extra, "outside"))
	ports, err := PortsWith(root, []string{extra})
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 {
		t.Fatalf("ports = %#v", ports)
	}
	var inside, outside bool
	for _, port := range ports {
		if port.Dir == "go/inside" && port.Cases == 2 {
			inside = true
		}
		if filepath.IsAbs(port.Dir) && strings.HasSuffix(port.Dir, filepath.Join("outside")) {
			outside = true
		}
	}
	if !inside || !outside {
		t.Fatalf("ports = %#v", ports)
	}
	file := filepath.Join(extra, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := PortsWith(root, []string{file}); err == nil {
		t.Fatal("--crates 文件应报错")
	}
}

// analyze 与 bridge/profile 用同一套状态外泄口径：调用读时钟的 helper 的
// 函数也要标成保留，理由沿调用链写清。
func TestAnalyzeJavaStateThroughCalls(t *testing.T) {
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
	write("demo/Helper.java", `package demo;

public final class Helper {
    private Helper() {}
    public static long now() { return System.currentTimeMillis(); }
}
`)
	write("demo/App.java", `package demo;

public final class App {
    private App() {}
    public static String stamp() { return Long.toString(Helper.now()); }
    public static String echo(String s) { return s; }
}
`)
	report, err := Analyze(root, model.Java)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, u := range report.FileUnits {
		if !strings.HasSuffix(u.ID, "App.java") {
			continue
		}
		for _, k := range u.Kept {
			if k.Name == "stamp" {
				found = strings.Contains(k.Reason, "calls `Helper.now`, which reads the clock")
			}
		}
	}
	if !found {
		t.Fatalf("App.java 的 kept 没有调用链理由：%+v", report.FileUnits)
	}
}
