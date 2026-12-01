package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func writeFile(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 顶层 language/summary/packages/dependencies 与 rust-anything 同形；
// units[] 按源文件夹分组，internal_deps/wave/bridge 从导入推导。
func TestAnalyzeTopLevelAndDependencies(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "lib/util.py", "import sys\nimport requests\n\ndef double(x):\n    return x * 2\n\ndef head(s):\n    return s[:1]\n")
	writeFile(t, root, "app/run.py", "from lib.util import double\n\ndef run(x):\n    return double(x)\n")
	writeFile(t, root, "tests/test_app.py", "from app.run import run\n\ndef test_run():\n    assert run(2) == 4\n")

	report, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "python" {
		t.Fatalf("language = %q", report.Language)
	}
	if report.Summary.SourceFiles != 2 || report.Summary.TestFiles != 1 || report.Summary.UIFiles != 0 {
		t.Fatalf("summary files = %+v", report.Summary)
	}
	if report.Summary.Units != 2 || report.Summary.Ready != 2 {
		t.Fatalf("summary units = %+v", report.Summary)
	}
	if report.Summary.Packages != 1 || len(report.Packages) != 1 {
		t.Fatalf("packages = %+v", report.Packages)
	}
	pkg := report.Packages[0]
	if pkg.Dir != "" || pkg.Name != filepath.Base(root) || pkg.Order != 1 || pkg.TestFiles != 1 {
		t.Fatalf("package = %+v", pkg)
	}
	if len(pkg.Units) != 2 || pkg.Units[0] != "app/" || pkg.Units[1] != "lib/" {
		t.Fatalf("package units = %+v", pkg.Units)
	}
	if len(report.Dependencies) != 1 {
		t.Fatalf("dependencies = %+v", report.Dependencies)
	}
	dep := report.Dependencies[0]
	if dep.Name != "requests" || dep.UsedBy != 1 || dep.Fit != "partial" {
		t.Fatalf("dependency = %+v", dep)
	}
	if dep.Crates == nil || *dep.Crates != "net/http" {
		t.Fatalf("dependency crates = %+v", dep.Crates)
	}
	units := map[string]UnitReport{}
	for _, u := range report.Units {
		units[u.ID] = u
	}
	app, util := units["app/"], units["lib/"]
	if app.Wave != 1 || len(app.InternalDeps) != 1 || app.InternalDeps[0] != "lib/" {
		t.Fatalf("app wave/deps = %+v", app)
	}
	if app.Bridge != "pyo3" || app.DirectTests != 1 {
		t.Fatalf("app bridge/tests = %+v", app)
	}
	if len(app.Files) != 1 || app.Files[0] != "app/run.py" {
		t.Fatalf("app files = %+v", app.Files)
	}
	if util.Wave != 0 || util.FanIn != 1 || len(util.ExternalDeps) != 1 || util.ExternalDeps[0] != "requests" {
		t.Fatalf("util = %+v", util)
	}
	// 标准库不应作为外部依赖出现。
	for _, name := range util.ExternalDeps {
		if name == "sys" {
			t.Fatalf("sys counted as a dependency: %+v", util.ExternalDeps)
		}
	}
	// risks 同时有 rust-anything 的 risk/samples 和 Go 的 title/line 形状。
	if len(util.Risks) == 0 {
		t.Fatalf("util has no risks: %+v", util)
	}
	for _, r := range util.Risks {
		if r.Title == "" || r.Risk == "" || r.Severity == "" || r.Count == 0 {
			t.Fatalf("risk lost fields: %+v", r)
		}
		if len(r.Samples) == 0 || !strings.Contains(r.Samples[0], "lib/util.py:") {
			t.Fatalf("risk samples = %+v", r.Samples)
		}
	}
	// file_units 保留逐文件视图，供 bridge/record 选择单元。
	if len(report.FileUnits) != 2 {
		t.Fatalf("file_units = %+v", report.FileUnits)
	}
	for _, u := range report.FileUnits {
		if u.ID != u.Path || len(u.Files) != 1 || u.Files[0] != u.Path {
			t.Fatalf("file unit should keep one path: %+v", u)
		}
	}
}

// TS/JS：相对导入决定 wave，Node 平台选 napi-rs，UI 文件是 keep。
func TestAnalyzeTSBridgeWaveAndUI(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "lib/util.ts", "export function helper(x: number): number { return x + 1; }\n")
	writeFile(t, root, "main.ts", "import { helper } from './lib/util';\nexport function run(x: number): number { return helper(x); }\n")
	writeFile(t, root, "node.ts", "import fs from 'node:fs';\nexport function readIt(p: string): string { return fs.readFileSync(p, 'utf8'); }\n")
	writeFile(t, root, "Widget.tsx", "export function Widget() { return null; }\n")

	report, err := Analyze(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "ts" {
		t.Fatalf("language = %q", report.Language)
	}
	if report.Summary.SourceFiles != 3 || report.Summary.UIFiles != 1 || report.Summary.Keep != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	units := map[string]UnitReport{}
	for _, u := range report.Units {
		units[u.ID] = u
	}
	if units["lib/"].Wave != 0 || units["main.ts"].Wave != 1 {
		t.Fatalf("waves = util %d main %d", units["lib/"].Wave, units["main.ts"].Wave)
	}
	if units["lib/"].Bridge != "wasm-bindgen" || units["main.ts"].Bridge != "wasm-bindgen" {
		t.Fatalf("portable bridges = %q/%q", units["lib/"].Bridge, units["main.ts"].Bridge)
	}
	if units["node.ts"].Bridge != "napi-rs" {
		t.Fatalf("node bridge = %q", units["node.ts"].Bridge)
	}
	if units["Widget.tsx"].Status != "keep" || units["Widget.tsx"].Bridge != "keep-in-js" {
		t.Fatalf("UI unit = %+v", units["Widget.tsx"])
	}
}

func TestClassifyFile(t *testing.T) {
	cases := []struct {
		rel  string
		lang model.Lang
		want sourceKind
	}{
		{"pkg/util.py", model.Python, kindSource},
		{"tests/test_app.py", model.Python, kindTest},
		{"pkg/app_test.py", model.Python, kindTest},
		{"src/main/java/com/example/TextKitTest.java", model.Java, kindTest},
		{"src/main/java/com/example/Contest.java", model.Java, kindSource},
		{"main.ts", model.Ts, kindSource},
		{"main.test.ts", model.Ts, kindTest},
		{"Widget.tsx", model.Ts, kindUI},
		{"vue/App.vue", model.Ts, kindUI},
	}
	for _, c := range cases {
		if got := classifyFile(c.rel, c.lang); got != c.want {
			t.Fatalf("classifyFile(%q) = %v, want %v", c.rel, got, c.want)
		}
	}
}

func TestAnalyzeWarnsWhenEmpty(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "README.md", "nothing to port\n")
	report, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Warnings) == 0 {
		t.Fatalf("empty repo should warn: %+v", report)
	}
	if report.Summary.SourceFiles != 0 || len(report.Units) != 0 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if report.Packages == nil || report.Dependencies == nil {
		t.Fatalf("empty arrays should not be nil: %+v", report)
	}
}

// 每个当前语言解析器产生的风险标题都要映射到 rust-anything 的枚举，
// 不能落到 unknown：目录新增标题时这里会提醒补映射。
func TestRiskTitlesMapToCatalog(t *testing.T) {
	titles := []string{
		"动态代码（eval、exec）", "动态代码（eval）", "动态类型", "反射与原型",
		"异常", "哈希迭代顺序", "有序集合顺序", "整数宽度与溢出", "数字语义", "除法与取模",
		"时钟与随机数", "并发", "异步与 Promise", "生成器", "类继承",
		"JSON 往返", "字符串偏移与切片", "数组参数", "运行时修改代码",
		"已编译（numba、Cython、JAX）", "空引用", "回调", "动态正则",
		"Go regexp 缺少的正则特性", "日期解析", "Intl 与区域感知字符串",
		"URL 与编码 API",
	}
	for _, title := range titles {
		if RiskSlug(title) == "unknown" {
			t.Errorf("risk title %q has no catalog slug", title)
		}
	}
}
