package profile

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/proc"
)

func TestProfilePythonCommand(t *testing.T) {
	py, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	res, err := Run(Options{Repo: t.TempDir(), Command: []string{py, "-c", "print(sum(range(100)))"}, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit != 0 || len(res.Hot) == 0 {
		t.Fatalf("profile = %#v", res)
	}
	if !strings.Contains(Markdown(res), "# Profile") {
		t.Fatal("Markdown 缺少标题")
	}
}

// Java 的 profile 走 JFR；LANGUAGE_ALIGNMENT 曾写“Java profile 未覆盖”，实际是
// 实现了却没有测试。这里用一个真的热点程序证明 tool 与 hot 归属都能出来。
func TestProfileJavaCommand(t *testing.T) {
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Skip("javac 不可用")
	}
	java, err := exec.LookPath("java")
	if err != nil {
		t.Skip("java 不可用")
	}
	if _, err := exec.LookPath("jfr"); err != nil {
		t.Skip("jfr 不可用")
	}
	dir := t.TempDir()
	src := `public class Main {
  static long work(int n) { long s = 0; for (int i = 0; i < n; i++) s += i % 7; return s; }
  static long hot() { long t = 0; for (int i = 0; i < 300000; i++) t += work(2000); return t; }
  public static void main(String[] a) { System.out.println(hot()); }
}
`
	if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := proc.Run(exec.Command(javac, "-d", dir, filepath.Join(dir, "Main.java")), time.Minute); err != nil {
		t.Fatalf("javac：%v\n%s", err, out)
	}
	res, err := Run(Options{Repo: dir, Lang: "java",
		Command: []string{java, "-cp", dir, "Main"}, Timeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if res.Tool != "java-jfr" || res.Exit != 0 {
		t.Fatalf("profile = %#v", res)
	}
	if len(res.Hot) == 0 || res.Hot[0].Name == "" {
		t.Fatalf("JFR 没有归属到热点函数：%#v", res.Hot)
	}
}

func TestProfileRubyCommand(t *testing.T) {
	ruby, err := exec.LookPath("ruby")
	if err != nil {
		t.Skip("ruby 不可用")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "work.rb")
	if err := os.WriteFile(script, []byte(`def slow(n)
  total = 0
  n.times { |i| total += i }
  total
end
200.times { slow(1000) }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{Repo: dir, Lang: "ruby", Command: []string{ruby, script}, Timeout: 60 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.Tool != "ruby-tracer" || res.Exit != 0 || len(res.Hot) == 0 {
		t.Fatalf("profile = %#v", res)
	}
	found := false
	for _, h := range res.Hot {
		if h.Name == "slow" {
			found = true
		}
	}
	if !found {
		t.Fatalf("slow not in %#v", res.Hot)
	}
}
