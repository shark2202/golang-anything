package analyze

import (
	"strings"
	"testing"

	"golang-anything/internal/model"
)

// 分组按源文件夹：同目录多个文件是一个单元，包源码根目录下的文件以完整
// 路径自成单元，src/ 之外的文件按所在目录分组。
func TestUnitGroupingBySourceFolder(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "src/a/one.py", "def one(x):\n    return x\n")
	writeFile(t, root, "src/a/two.py", "def two(x):\n    return x\n")
	writeFile(t, root, "src/main.py", "def main(x):\n    return x\n")
	writeFile(t, root, "scripts/tool.py", "def tool(x):\n    return x\n")

	report, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	units := map[string]UnitReport{}
	for _, u := range report.Units {
		units[u.ID] = u
	}
	if got := units["src/a/"].Files; len(got) != 2 || got[0] != "src/a/one.py" || got[1] != "src/a/two.py" {
		t.Fatalf("src/a/ files = %v", got)
	}
	if _, ok := units["src/main.py"]; !ok {
		t.Fatalf("root-level file should be its own unit: %v", units)
	}
	if _, ok := units["scripts/"]; !ok {
		t.Fatalf("file outside src should group by folder: %v", units)
	}
	if len(report.Units) != 3 || report.Summary.Units != 3 {
		t.Fatalf("units = %d summary %d", len(report.Units), report.Summary.Units)
	}
	if len(report.FileUnits) != 4 {
		t.Fatalf("file_units = %d", len(report.FileUnits))
	}
}

// 就绪度/优先级公式与 rust-anything 一致：风险权重×ln(1+count)、规模、
// fan-in、未知/无等价依赖、测试加成；优先级再按密度、测试和规模加权。
func TestReadinessAndPriorityFormula(t *testing.T) {
	a := newAgg("unit/", 0)
	a.loc = 400
	a.fanIn = 10
	a.loops = 10 // density = 10*100/400 = 2.5
	a.externalDeps["unknown-pkg"] = true
	a.risks["string-offsets"] = &riskAgg{
		title: "字符串偏移与切片", key: "string-offsets", severity: "high", count: 3,
	}
	ctx := &scoreContext{
		lang: model.Ts, packages: []packageInfo{{Name: "pkg"}},
		packageTests: []int{0}, all: []*unitAgg{a},
	}
	report := scoreAgg(a, ctx)
	// 100 - 6*ln(4) - 400/40 - min(10*1.5,15) - 4(unknown) = 62.68 -> 63
	if report.Readiness != 63 {
		t.Fatalf("readiness = %d, want 63 (%+v)", report.Readiness, report.Notes)
	}
	// value = min((10+3)*100/400*4,50)=13 + 0 tests + size(400)=20 = 33
	// priority = round(62.68*0.5 + 33*0.5) = 48
	if report.Priority != 48 {
		t.Fatalf("priority = %d, want 48", report.Priority)
	}
	joined := strings.Join(report.Notes, "\n")
	for _, want := range []string{"not in the crate table", "No tests found", "Leaf"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("notes missing %q: %v", want, report.Notes)
		}
	}
	// 测试覆盖把加成换成 30 分价值。
	a.directTests = 2
	withTests := scoreAgg(a, ctx)
	if withTests.Readiness != 73 {
		t.Fatalf("readiness with tests = %d, want 73", withTests.Readiness)
	}
	if withTests.Priority != 68 {
		t.Fatalf("priority with tests = %d, want 68", withTests.Priority)
	}
}

// summary.loc 是逻辑行，parse_errors 对明显损坏的文件非零。
func TestLogicalLOCAndParseErrors(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "good.py", "# a comment\n\ndef add(a, b):\n    # inner comment\n    return a + b\n")
	writeFile(t, root, "bad.py", "def broken(:\n    return (1\n")
	report, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.LOC != 4 {
		t.Fatalf("loc = %d, want 4", report.Summary.LOC)
	}
	if report.Summary.ParseErrors != 1 {
		t.Fatalf("parse_errors = %d, want 1", report.Summary.ParseErrors)
	}
	if len(report.Units) != 2 {
		t.Fatalf("units = %+v", report.Units)
	}
}

// 包名、源码根、包间顺序来自 package.json；工作区依赖不当作外部依赖。
func TestPackageMetadataFromManifest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", `{"name":"root-app","dependencies":{"pkg-a":"1"}}`)
	writeFile(t, root, "src/main.ts", "import { a } from 'pkg-a';\nexport function run(): number { return a(); }\n")
	writeFile(t, root, "packages/a/package.json", `{"name":"pkg-a","dependencies":{"left-pad":"1"}}`)
	writeFile(t, root, "packages/a/src/index.ts", "import leftPad from 'left-pad';\nexport function a(): number { return leftPad(1); }\n")
	writeFile(t, root, "packages/b/package.json", `{"name":"pkg-b","dependencies":{"pkg-a":"1"}}`)
	writeFile(t, root, "packages/b/src/index.ts", "import { a } from 'pkg-a';\nexport function b(): number { return a(); }\n")

	report, err := Analyze(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.Packages != 3 {
		t.Fatalf("packages = %+v", report.Summary)
	}
	byName := map[string]PackageReport{}
	order := map[string]int{}
	for _, p := range report.Packages {
		byName[p.Name] = p
		order[p.Name] = p.Order
	}
	if byName["root-app"].Dir != "" || byName["pkg-a"].Dir != "packages/a" {
		t.Fatalf("package names/dirs = %+v", report.Packages)
	}
	if order["pkg-a"] >= order["pkg-b"] {
		t.Fatalf("pkg-a should come before pkg-b: %+v", order)
	}
	if got := byName["pkg-b"].WorkspaceDeps; len(got) != 1 || got[0] != "pkg-a" {
		t.Fatalf("pkg-b workspace deps = %v", got)
	}
	units := map[string]UnitReport{}
	for _, u := range report.Units {
		units[u.ID] = u
	}
	b := units["packages/b/src/index.ts"]
	if len(b.WorkspaceDeps) != 1 || b.WorkspaceDeps[0] != "pkg-a" {
		t.Fatalf("b workspace deps = %v", b.WorkspaceDeps)
	}
	if len(b.ExternalDeps) != 0 {
		t.Fatalf("workspace import counted as external: %v", b.ExternalDeps)
	}
	if len(report.Dependencies) != 1 || report.Dependencies[0].Name != "left-pad" {
		t.Fatalf("dependencies = %+v", report.Dependencies)
	}
}

// pyproject 的 project.name 按 PEP 503 归一化，src/ 成为源码根。
func TestPythonPackageMetadata(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pyproject.toml", `[project]
name = "My_Pkg"
dependencies = ["requests>=2", "click; python_version > '3'"]

[project.scripts]
demo = "my_pkg.cli:main"
`)
	writeFile(t, root, "src/my_pkg/cli.py", "import requests\n\ndef main():\n    return 1\n")
	report, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Packages) != 1 || report.Packages[0].Name != "my-pkg" {
		t.Fatalf("package = %+v", report.Packages)
	}
	if len(report.Units) != 1 || report.Units[0].ID != "src/my_pkg/" {
		t.Fatalf("unit = %+v", report.Units)
	}
	if deps := report.Packages[0].WorkspaceDeps; deps != nil && len(deps) != 0 {
		t.Fatalf("workspace deps = %v", deps)
	}
}

// Gradle 的 settings.gradle.kts 给包命名，src/main/java 成为源码根。
func TestGradlePackageMetadata(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "settings.gradle.kts", "rootProject.name = \"gradle-app\"\n")
	writeFile(t, root, "build.gradle.kts", "dependencies {\n    implementation(\"g:a:1\")\n}\n")
	writeFile(t, root, "src/main/java/com/example/A.java",
		"package com.example;\npublic class A {\n    public static int add(int a, int b) { return a + b; }\n}\n")
	report, err := Analyze(root, model.Java)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Packages) != 1 || report.Packages[0].Name != "gradle-app" {
		t.Fatalf("package = %+v", report.Packages)
	}
	if len(report.Units) != 1 || report.Units[0].ID != "src/main/java/com/example/" {
		t.Fatalf("unit = %+v", report.Units)
	}
}

// 混合语言：默认跟随数量最多的可分析语言；显式 --lang 不匹配时报告实际
// 检测到的语言，并警告另一部分没有被分析。
func TestMixedLanguageDetection(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "lib.py", "def f(x):\n    return x\n")
	writeFile(t, root, "lib.ts", "export function f(x: number): number { return x; }\n")
	writeFile(t, root, "port.go", "package main\n\nfunc main() {}\n")

	ts, err := Analyze(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if ts.Language != "ts" {
		t.Fatalf("default language = %q", ts.Language)
	}
	if !hasWarning(ts.Warnings, "python") || !hasWarning(ts.Warnings, "--lang python") {
		t.Fatalf("mixed warning = %v", ts.Warnings)
	}
	if !hasWarning(ts.Warnings, "go source file") || !hasWarning(ts.Warnings, "not analyzable") {
		t.Fatalf("unsupported warning = %v", ts.Warnings)
	}
	py, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if py.Language != "python" || !hasWarning(py.Warnings, "ts") {
		t.Fatalf("python plan = %q %v", py.Language, py.Warnings)
	}
	if _, err := Analyze(root, model.Java); err == nil || !strings.Contains(err.Error(), "looks like ts") {
		t.Fatalf("missing language error = %v", err)
	}
}

func hasWarning(warnings []string, needle string) bool {
	for _, w := range warnings {
		if strings.Contains(w, needle) {
			return true
		}
	}
	return false
}
