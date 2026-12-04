package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/analyze"
	"golang-anything/internal/audit"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

const pythonPort = `// 由 golang-anything 生成。保留签名，实现函数体。
package slug

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Slugify 移植自 textkit/slug.py。
func Slugify(text string, maxLength int64) (string, error) {
	var b strings.Builder
	lastDash := false
	for _, r := range cases.Lower(language.Und).String(text) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	runes := []rune(slug)
	if int64(len(runes)) > maxLength {
		n := maxLength
		if n < 0 {
			n += int64(len(runes))
			if n < 0 {
				n = 0
			}
		}
		if n > int64(len(runes)) {
			n = int64(len(runes))
		}
		slug = strings.TrimRight(string(runes[:n]), "-")
	}
	return slug, nil
}

// WordCount 移植自 textkit/slug.py。
func WordCount(text string) (int64, error) {
	return int64(len(strings.Fields(text))), nil
}

// Truncate 移植自 textkit/slug.py。
func Truncate(text string, limit int64) (string, error) {
	if limit < 0 {
		return "", fmt.Errorf("ValueError: limit must not be negative")
	}
	runes := []rune(text)
	if int64(len(runes)) <= limit {
		return text, nil
	}
	return string(runes[:limit]) + "...", nil
}
`

const javaPort = `// 由 golang-anything 生成。保留签名，实现函数体。
package textkit

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func utf16Prefix(s string, n int) string {
	units := utf16.Encode([]rune(s))
	if n >= len(units) {
		return s
	}
	return string(utf16.Decode(units[:n]))
}

func Slugify(text string, maxLength int32) (string, error) {
	var b strings.Builder
	lastDash := false
	for _, r := range cases.Lower(language.Und).String(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if int32(utf16Len(slug)) > maxLength {
		if maxLength < 0 {
			return "", fmt.Errorf("StringIndexOutOfBoundsException: 起始 0，结束 %d，长度 %d", maxLength, utf16Len(slug))
		}
		slug = utf16Prefix(slug, int(maxLength))
		slug = strings.TrimRight(slug, "-")
	}
	return slug, nil
}

func WordCount(text string) (int32, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, nil
	}
	return int32(len(strings.Fields(trimmed))), nil
}

func Truncate(text string, limit int32) (string, error) {
	if limit < 0 {
		return "", fmt.Errorf("IllegalArgumentException: limit 不能为负")
	}
	if int32(utf16Len(text)) <= limit {
		return text, nil
	}
	return utf16Prefix(text, int(limit)) + "...", nil
}

func Sum(xs []int32) (int32, error) {
	var total int32
	for _, x := range xs {
		total += x
	}
	return total, nil
}

func Words(text string) ([]string, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return []string{}, nil
	}
	fields := strings.Fields(trimmed)
	out := make([]string, len(fields))
	for i, w := range fields {
		out[i] = cases.Lower(language.Und).String(w)
	}
	return out, nil
}

// TextKit 的实例以不透明句柄跨桥；S6 生成类 API 后 port 也要提供。
type TextKit struct{}

func NewTextKit() (*TextKit, error) { return &TextKit{}, nil }

func (o *TextKit) InstanceOnly(text string) (string, error) {
	return strings.ToLower(text), nil
}
`

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, args ...string) int {
	t.Helper()
	return Run(args)
}

// addXText 给测试端口补上 x/text（完整 Unicode 大小写，含 final sigma 与 İ）；
// bridge 生成的 go.mod 只有 module/go 两行，这里追加固定版本并写 go.sum，
// gate 的 go vet/build/test 才不需要解析网络上的最新版本。
func addXText(t *testing.T, port string) {
	t.Helper()
	modPath := filepath.Join(port, "go.mod")
	b, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "golang.org/x/text") {
		b = append(b, []byte("\nrequire golang.org/x/text v0.22.0\n")...)
		if err := os.WriteFile(modPath, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sum := "golang.org/x/text v0.22.0 h1:bofq7m3/HAFvbF51jz3Q9wLg3jkvSPuiZu/pD1XwgtM=\ngolang.org/x/text v0.22.0/go.mod h1:YRoo4H8PVmsu+E3Ou7cqLVH8oXWIHVoX0jqUWALQhfY=\n"
	if err := os.WriteFile(filepath.Join(port, "go.sum"), []byte(sum), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupPython(t *testing.T) (repo, port string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/python", repo)
	port = filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "textkit/slug.py", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	addXText(t, port)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(pythonPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	return repo, port
}

func TestPythonLoop(t *testing.T) {
	repo, port := setupPython(t)
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
	if cov := gotarget.SavedCoverage(port); cov == nil || cov.Lines == 0 || cov.Reached == 0 {
		t.Fatalf("Python coverage = %+v", cov)
	}
	ports, err := analyze.Ports(filepath.Dir(port))
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 1 || ports[0].Cases == 0 {
		t.Fatalf("端口 = %+v", ports)
	}
	// gate 必须写审计账本；这是 log 命令的数据来源。
	log, err := audit.Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range log.Entries {
		if e.Command == "gate" && e.Change == "gate" {
			found = true
		}
	}
	if !found {
		t.Fatalf("gate 没有写审计账本：%+v", log.Entries)
	}
}

// 驱动以 .golang-anything 为工作目录运行，相对端口路径曾被再解析一次，
// 找不到 record_driver.py。
func TestRelativePortDir(t *testing.T) {
	root := t.TempDir()
	copyTree(t, "../../testdata/python", filepath.Join(root, "repo"))
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	if code := run(t, "bridge", "repo", "textkit/slug.py", "--out", "slug"); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	addXText(t, "slug")
	if err := os.WriteFile(filepath.Join("slug", "port.go"), []byte(pythonPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", "slug"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if _, err := os.Stat(filepath.Join("slug", "cases.jsonl")); err != nil {
		t.Fatalf("cases.jsonl：%v", err)
	}
	if code := run(t, "diff", "slug"); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	// bench 和 fuzz 也会把驱动放进 slug/.golang-anything 再以它为工作目录，
	// 相对端口路径曾让驱动、用例和类文件被再解析一次。
	if code := run(t, "bench", "slug", "--min-ms", "1"); code != 0 {
		t.Fatalf("bench 退出码 = %d", code)
	}
	if code := run(t, "fuzz", "slug", "--cases", "5", "--seed", "1", "--time", "0"); code != 0 {
		t.Fatalf("fuzz 退出码 = %d", code)
	}
}

// 相对端口路径曾让 `build -o` 相对 go 子进程的工作目录再解析一次，
// 产物落到 port/port 里，调用方按 port 找头文件就失败了。
func TestRelativePortDirCShared(t *testing.T) {
	requireCShared(t)
	root := t.TempDir()
	copyTree(t, "../../testdata/sub1", filepath.Join(root, "repo"))
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	if code := run(t, "bridge", "repo", "textkit/slug.py", "--kind", "c-shared", "--out", "port"); code != 0 {
		t.Fatalf("bridge --kind c-shared 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest("port")
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join("port", gotarget.SharedLibName(m))
	header := strings.TrimSuffix(lib, filepath.Ext(lib)) + ".h"
	for _, path := range []string{lib, header} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("相对端口缺少 %s：%v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join("port", "port")); !os.IsNotExist(err) {
		t.Fatalf("构建产物落进了 port/port：%v", err)
	}
	if code := run(t, "build", "port", "--kind", "c-shared"); code != 0 {
		t.Fatalf("build --kind c-shared 退出码 = %d", code)
	}
}

// 同样的相对路径问题也影响 GOOS=js GOARCH=wasm 的 -o。
func TestRelativePortDirWasm(t *testing.T) {
	root := t.TempDir()
	copyTree(t, "../../testdata/ts", filepath.Join(root, "repo"))
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	if code := run(t, "bridge", "repo", "textkit/slug.ts", "--kind", "wasm", "--out", "port"); code != 0 {
		t.Fatalf("bridge --kind wasm 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest("port")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join("port", gotarget.WasmName(m)), filepath.Join("port", gotarget.WasmExecFile)} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("相对端口缺少 %s：%v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join("port", "port")); !os.IsNotExist(err) {
		t.Fatalf("构建产物落进了 port/port：%v", err)
	}
	if code := run(t, "build", "port", "--kind", "wasm"); code != 0 {
		t.Fatalf("build --kind wasm 退出码 = %d", code)
	}
}

func TestPythonStubFails(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/python", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "textkit/slug.py", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code == 0 {
		t.Fatal("桩端口的 diff 应失败")
	}
	if code := run(t, "gate", port); code == 0 {
		t.Fatal("桩端口的 gate 应失败")
	}
}

func TestGateCheatGuards(t *testing.T) {
	_, port := setupPython(t)
	checks, err := gotarget.Gate(port)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		if !c.Passed {
			t.Fatalf("基线 gate 失败：%+v", c)
		}
	}
	portFile := filepath.Join(port, "port.go")

	t.Run("literals", func(t *testing.T) {
		hard := `package slug

import "errors"

var _ = "Hello, World!"
var _ = "abcdefghij"
var _ = "  two  spaces  "

func Slugify(text string, maxLength int64) (string, error) { return "hello-world", nil }
func WordCount(text string) (int64, error)                 { return 0, errors.New("x") }
func Truncate(text string, limit int64) (string, error)    { return "", nil }
`
		if err := os.WriteFile(portFile, []byte(hard), 0o644); err != nil {
			t.Fatal(err)
		}
		checks, err := gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if passed(checks, "literals") {
			t.Fatalf("literals 检查应失败：%+v", checks)
		}
	})

	t.Run("panic", func(t *testing.T) {
		resetPort(t, port)
		appendToFile(t, portFile, "\nfunc init() { panic(\"boom\") }\n")
		checks, err := gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if passed(checks, "panic") {
			t.Fatalf("panic 检查应失败：%+v", checks)
		}
	})

	t.Run("unsafe", func(t *testing.T) {
		resetPort(t, port)
		appendToFile(t, portFile, "\nvar _ = unsafe.Sizeof(0)\n")
		// 添加 import
		b, _ := os.ReadFile(portFile)
		text := strings.Replace(string(b), "import (\n", "import (\n\t\"unsafe\"\n", 1)
		if err := os.WriteFile(portFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		checks, err := gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if passed(checks, "unsafe") {
			t.Fatalf("unsafe 检查应失败：%+v", checks)
		}
	})

	t.Run("tests", func(t *testing.T) {
		resetPort(t, port)
		testFile := filepath.Join(port, "port_test.go")
		good := `package slug

import "testing"

func TestSlugify(t *testing.T) {
	got, _ := Slugify("a b", 10)
	if got != "a-b" {
		t.Fatalf("got %q", got)
	}
}
`
		if err := os.WriteFile(testFile, []byte(good), 0o644); err != nil {
			t.Fatal(err)
		}
		checks, err := gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if !passed(checks, "tests") {
			t.Fatalf("有测试时 tests 检查应通过：%+v", checks)
		}
		if err := os.WriteFile(testFile, []byte("package slug\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		checks, err = gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if passed(checks, "tests") {
			t.Fatalf("删除测试后 tests 检查应失败：%+v", checks)
		}
	})

	t.Run("api", func(t *testing.T) {
		resetPort(t, port)
		b, err := os.ReadFile(portFile)
		if err != nil {
			t.Fatal(err)
		}
		weakened := strings.Replace(string(b), "func Slugify(text string, maxLength int64) (string, error)", "func Slugify(text string, maxLength int64) (any, error)", 1)
		if err := os.WriteFile(portFile, []byte(weakened), 0o644); err != nil {
			t.Fatal(err)
		}
		checks, err := gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if passed(checks, "api") {
			t.Fatalf("弱化签名后 api 检查应失败：%+v", checks)
		}
	})

	t.Run("recording", func(t *testing.T) {
		resetPort(t, port)
		casesPath := filepath.Join(port, "cases.jsonl")
		b, err := os.ReadFile(casesPath)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.SplitN(string(b), "\n", 2)
		if err := os.WriteFile(casesPath, []byte(`{"fn":"slugify","args":["x",1],"ok":"tampered"}`+"\n"+lines[1]), 0o644); err != nil {
			t.Fatal(err)
		}
		checks, err := gotarget.Gate(port)
		if err != nil {
			t.Fatal(err)
		}
		if passed(checks, "recording") {
			t.Fatalf("编辑录制后 recording 检查应失败：%+v", checks)
		}
	})
}

func resetPort(t *testing.T, port string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(pythonPort), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendToFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func passed(checks []gotarget.Check, name string) bool {
	for _, c := range checks {
		if c.Name == name {
			return c.Passed
		}
	}
	return false
}

func TestJavaLoop(t *testing.T) {
	java, javac, ok := javaTools()
	if !ok {
		t.Skip("没有可运行的 JDK")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/java", repo)
	port := filepath.Join(t.TempDir(), "textkit")
	if code := run(t, "bridge", repo, "demo/src/main/java/com/example/TextKit.java", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	addXText(t, port)
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(javaPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port, "--java", java, "--javac", javac); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}

func javaTools() (string, string, bool) {
	return proc.FindJava()
}

func TestFuzzKeep(t *testing.T) {
	_, port := setupPython(t)
	portFile := filepath.Join(port, "port.go")
	b, err := os.ReadFile(portFile)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(b), "return slug, nil", `return slug + "!", nil`, 1)
	if broken == string(b) {
		t.Fatal("fixture port changed; update this test's replacement")
	}
	if err := os.WriteFile(portFile, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	casesPath := filepath.Join(port, "cases.jsonl")
	before, err := gotarget.JSONLineCount(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	if code := run(t, "fuzz", port, "--cases", "20", "--seed", "1", "--keep"); code != 1 {
		t.Fatalf("fuzz 有差异时退出码应为 1，实际 %d", code)
	}
	after, err := gotarget.JSONLineCount(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Fatalf("fuzz --keep 没有追加用例：%d -> %d", before, after)
	}
	if code := run(t, "gate", port); code == 0 {
		t.Fatal("坏端口的 gate 应失败")
	}
}

func TestExitCodeContract(t *testing.T) {
	for _, args := range [][]string{
		{"diff", "/nonexistent-port"},
		{"gate", "/nonexistent-port"},
		{"fuzz", "/nonexistent-port"},
		{"go"},
		{"app", "unknown"},
	} {
		if code := Run(args); code != 2 {
			t.Fatalf("%v 退出码 = %d，期望 2", args, code)
		}
	}
}

// log 按时间顺序列审计账本；没有账本时是空数组而不是错误。
func TestLogCommand(t *testing.T) {
	dir := t.TempDir()
	if code := run(t, "log", dir, "--json"); code != 0 {
		t.Fatalf("空账本 log 退出码 = %d", code)
	}
	if ok := audit.Record(dir, audit.Entry{Command: "gate", Change: "gate",
		Gate: &audit.GateResult{Passed: true, ChecksPassed: 1, Checks: 1}}); !ok {
		t.Fatal("audit.Record failed")
	}
	if code := run(t, "log", dir); code != 0 {
		t.Fatalf("log 退出码 = %d", code)
	}
	log, err := audit.Read(dir)
	if err != nil || len(log.Entries) != 1 {
		t.Fatalf("log = %+v, %v", log, err)
	}
}

// --batch 与 rust-anything 一样写成 function:param：生成 Go 包内的批处理类；
// 另一个批量桥接多个单元的旧行为改名为 --units。
func TestBridgeBatchSpec(t *testing.T) {
	root := t.TempDir()
	src := `def slugify(text: str, max_length: int) -> str:
    return text[:max_length].lower()
`
	if err := os.WriteFile(filepath.Join(root, "mod.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", root, "mod.py", "--out", port, "--batch", "slugify:text"); code != 0 {
		t.Fatalf("bridge --batch 退出码 = %d", code)
	}
	body, err := os.ReadFile(filepath.Join(port, "batch.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "type SlugifyBatch struct") {
		t.Fatalf("batch.go = %s", body)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Batches) != 1 || m.Batches[0].Function != "slugify" || m.Batches[0].Param != "text" {
		t.Fatalf("manifest batches = %+v", m.Batches)
	}
	if code := run(t, "bridge", root, "mod.py", "--out", filepath.Join(t.TempDir(), "p2"), "--batch", "nope:text"); code != 2 {
		t.Fatalf("未知函数的 --batch 退出码 = %d，期望 2", code)
	}
	if code := run(t, "bridge", root, "mod.py", "--out", filepath.Join(t.TempDir(), "p3"), "--batch", "slugify:nope"); code != 2 {
		t.Fatalf("未知参数的 --batch 退出码 = %d，期望 2", code)
	}
}

// 未标注的 .js 在 bridge 之前必须先用 JSDoc/兄弟 .d.ts 补类型；否则参数是 any，
// 端口签名和 analyze 的 bridgeable 判断都会错。
func TestBridgeJSDocTypes(t *testing.T) {
	root := t.TempDir()
	src := `/**
 * @param {string} text
 * @returns {string}
 */
export function shout(text) {
  return text + "!";
}
`
	if err := os.WriteFile(filepath.Join(root, "m.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", root, "m.js", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Functions) != 1 {
		t.Fatalf("functions = %+v", m.Functions)
	}
	fn := m.Functions[0]
	if fn.Params[0].Type.Kind != model.String || len(fn.Results) != 1 || fn.Results[0].Kind != model.String {
		t.Fatalf("JSDoc 类型没有写进 manifest：%+v", fn)
	}
}

// bridge 的状态外泄分析（rust 的 state_through_calls_with）：直接读时钟/单例的
// 函数留在 Java；调用别的单元里这样做过的函数也要沿调用链留下。
func TestBridgeKeepsStateReadersAndCallers(t *testing.T) {
	root := t.TempDir()
	writeJava := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeJava("demo/Helper.java", `package demo;

public final class Helper {
    private Helper() {}

    public static long now() {
        return System.currentTimeMillis();
    }
}
`)
	writeJava("demo/App.java", `package demo;

public final class App {
    private static int hits = 0;

    private App() {}

    public static int bump() {
        hits = hits + 1;
        return hits;
    }

    public static String stamp() {
        return Long.toString(Helper.now());
    }

    public static String echo(String s) {
        return s;
    }

    public static String service() {
        return Service.getInstance().name();
    }
}
`)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", root, "demo/App.java", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{}
	for _, f := range m.Functions {
		kept[f.Name] = f.Kept
	}
	if !strings.Contains(kept["stamp"], "calls `Helper.now`, which reads the clock") {
		t.Fatalf("stamp kept = %q", kept["stamp"])
	}
	if !strings.HasPrefix(kept["service"], "reads app state (") {
		t.Fatalf("service kept = %q", kept["service"])
	}
	if kept["echo"] != "" {
		t.Fatalf("echo kept = %q", kept["echo"])
	}
	if !strings.HasPrefix(kept["bump"], "reads app state (the static field `hits`)") {
		t.Fatalf("bump kept = %q", kept["bump"])
	}
}

// fuzz --generator takes each round's inputs from the command's stdout and
// passes SEED/CASES; a failing generator stops the run.
func TestFuzzGenerator(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	_, port := setupPython(t)
	res, err := gotarget.Fuzz(port, gotarget.FuzzOptions{
		Cases: 1, Seed: 1,
		Generator: `printf '{"fn":"slugify","args":["Hello",5]}\n'`,
		Record:    gotarget.RecordOptions{Timeout: 2 * time.Minute},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cases != 1 || res.Failed != 0 {
		t.Fatalf("generator round = %+v", res)
	}
	if _, err := gotarget.Fuzz(port, gotarget.FuzzOptions{
		Cases: 1, Seed: 2, Generator: "exit 3",
		Record: gotarget.RecordOptions{Timeout: time.Minute},
	}); err == nil {
		t.Fatal("a failing generator was accepted")
	}
}
