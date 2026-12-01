package wholeapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang-anything/internal/analyze"
	"golang-anything/internal/model"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWholeAppPlanIsEmbedded(t *testing.T) {
	root := t.TempDir()
	write(t, root, "pyproject.toml", `[project]
dependencies = [
  "requests>=2",
  "click",
]

[project.scripts]
demo = "demo.cli:main"
`)
	write(t, root, "demo/cli.py", `import sys

def main() -> None:
    print(*sys.argv[1:])
`)
	report, err := Analyze(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "python" || report.WholeApp == nil {
		t.Fatalf("report = %#v", report)
	}
	plan := report.WholeApp
	if plan.Shape != "cli" {
		t.Fatalf("shape = %q", plan.Shape)
	}
	if len(plan.EntryPoints) == 0 {
		t.Fatal("应发现入口")
	}
	var deps []string
	for _, d := range plan.Dependencies {
		deps = append(deps, d.Name)
	}
	if !strings.Contains(strings.Join(deps, ","), "requests") || !strings.Contains(strings.Join(deps, ","), "click") {
		t.Fatalf("deps = %v", deps)
	}
	if len(plan.Decisions) < 3 {
		t.Fatalf("decisions = %#v", plan.Decisions)
	}
	// analyze 按源文件夹分组：demo/cli.py 属于单元 demo/。
	if len(plan.Pieces) != 1 || len(plan.Pieces[0].Units) != 1 || plan.Pieces[0].Units[0] != "demo/" {
		t.Fatalf("pieces = %#v", plan.Pieces)
	}
	md := RenderMarkdown(report)
	if !strings.Contains(md, "Whole-app port plan") || !strings.Contains(md, "demo") {
		t.Fatalf("markdown = %s", md)
	}

	// 普通 analyze 不输出 whole_app；--whole-app 的输出是普通 analyze
	// JSON 加上 whole_app 字段，而不是另一个 schema。
	plain, err := analyze.Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(plain)
	if strings.Contains(string(raw), `"whole_app"`) {
		t.Fatalf("plain analyze has whole_app: %s", raw)
	}
	raw, _ = json.Marshal(report)
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	if obj["schema"] != "rust-anything/analyze@1" {
		t.Fatalf("schema = %v", obj["schema"])
	}
	embedded, ok := obj["whole_app"].(map[string]any)
	if !ok {
		t.Fatalf("whole_app = %v", obj["whole_app"])
	}
	for _, key := range []string{"shape", "entry_points", "dependencies", "pieces", "decisions"} {
		if _, ok := embedded[key]; !ok {
			t.Fatalf("whole_app missing %q: %v", key, embedded)
		}
	}
	for _, key := range []string{"schema", "root", "lang"} {
		if _, ok := embedded[key]; ok {
			t.Fatalf("whole_app should not repeat %q: %v", key, embedded)
		}
	}
}

func TestManifestEntryPointsAndDependencyJoin(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"@me/tool","bin":"./bin/tool.js","dependencies":{"yaml":"1","js-yaml":"1"}}`)
	write(t, root, "bin/tool.js", "import yaml from 'yaml';\nexport function main() { return yaml; }\n")
	write(t, root, "src/lib.ts", "import { parse } from 'js-yaml';\nexport function f(x: string) { return parse(x); }\n")
	report, err := Analyze(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	plan := report.WholeApp
	if plan.Shape != "cli" {
		t.Fatalf("shape = %q", plan.Shape)
	}
	var paths []string
	for _, e := range plan.EntryPoints {
		paths = append(paths, e.Kind+":"+e.Path)
	}
	if len(paths) != 1 || paths[0] != "cli:bin/tool.js" {
		t.Fatalf("entry points = %v", paths)
	}
	if len(plan.Dependencies) != 1 {
		t.Fatalf("dependencies = %#v", plan.Dependencies)
	}
	dep := plan.Dependencies[0]
	if dep.Name != "js-yaml" || strings.Join(dep.Names, ",") != "js-yaml,yaml" || !dep.Declared {
		t.Fatalf("dep = %#v", dep)
	}
	if dep.Crates == nil || *dep.Crates != "gopkg.in/yaml.v3" || dep.Fit != "partial" {
		t.Fatalf("dep match = %#v", dep)
	}
	if dep.UsedBy != 2 {
		t.Fatalf("used_by = %d", dep.UsedBy)
	}
}

func TestServerAndLibraryShapes(t *testing.T) {
	server := t.TempDir()
	write(t, server, "server.js", "import express from 'express';\nconst app = express();\n")
	report, err := Analyze(server, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	if report.WholeApp.Shape != "server" {
		t.Fatalf("shape = %q", report.WholeApp.Shape)
	}

	library := t.TempDir()
	write(t, library, "lib.py", "def add(a, b):\n    return a + b\n")
	report, err = Analyze(library, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if report.WholeApp.Shape != "library" {
		t.Fatalf("shape = %q", report.WholeApp.Shape)
	}
	if len(report.WholeApp.EntryPoints) == 0 || report.WholeApp.EntryPoints[0].Kind != "library" {
		t.Fatalf("library entries = %#v", report.WholeApp.EntryPoints)
	}
}

func TestGoModuleDependencies(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", `module example.com/x

require (
	github.com/spf13/cobra v1.8.0
	golang.org/x/sys v0.1.0 // indirect
)
require github.com/google/uuid v1.6.0
`)
	write(t, root, "cmd/tool/main.go", "package main\n\nfunc main() {}\n")
	report, err := Analyze(root, model.Go)
	if err != nil {
		t.Fatal(err)
	}
	if report.WholeApp.Shape != "cli" {
		t.Fatalf("shape = %q", report.WholeApp.Shape)
	}
	var names []string
	for _, d := range report.WholeApp.Dependencies {
		names = append(names, d.Name)
	}
	if strings.Join(names, ",") != "github.com/google/uuid,github.com/spf13/cobra" {
		t.Fatalf("deps = %v", names)
	}
	found := false
	for _, e := range report.WholeApp.EntryPoints {
		if e.Path == "cmd/tool" {
			found = true
		}
	}
	if !found {
		t.Fatalf("entry points = %#v", report.WholeApp.EntryPoints)
	}
}

// 清单入口与 rust-anything 的 manifest_entries 对齐：package.json 的字符串/
// 对象 bin、pyproject 脚本、Go 的 cmd/、PHP 的 composer/front controller、
// C# 的 Web SDK/Exe、Ruby gemspec 的 executables。
func TestManifestEntryPointsMatchRust(t *testing.T) {
	cases := []struct {
		name  string
		lang  model.Lang
		files map[string]string
		want  []string
	}{
		{
			"package string bin", model.Ts,
			map[string]string{"package.json": `{"name":"@me/tool","bin":"./bin/tool.js"}`},
			[]string{"cli:bin/tool.js:tool"},
		},
		{
			"package object bin", model.Ts,
			map[string]string{"package.json": `{"name":"desk","bin":{"z":"./z.js","a":"./a.js"}}`},
			[]string{"cli:a.js:a", "cli:z.js:z"},
		},
		{
			"pyproject scripts", model.Python,
			map[string]string{"pyproject.toml": "[project.scripts]\n\"my tool\" = \"pkg.cli:main\"  # quoted\n"},
			[]string{"cli:pkg.cli:main:my tool"},
		},
		{
			"go cmd folders", model.Go,
			map[string]string{"cmd/b/main.go": "package main\n\nfunc main() {}\n", "cmd/a/main.go": "package main\n\nfunc main() {}\n"},
			[]string{"cli:cmd/a:a", "cli:cmd/b:b"},
		},
		{
			"php bin and front controller", model.Php,
			map[string]string{
				"composer.json":    `{"bin":["bin/tool","bin/other"]}`,
				"public/index.php": "<?php\n",
				"index.php":        "<?php\n",
			},
			[]string{"cli:bin/other:other", "cli:bin/tool:tool", "server:public/index.php:"},
		},
		{
			"csharp sdk", model.Csharp,
			map[string]string{
				"Web/Web.csproj":   `<Project Sdk="Microsoft.NET.Sdk.Web"></Project>`,
				"Tool/Tool.csproj": `<Project><PropertyGroup><OutputType>Exe</OutputType></PropertyGroup></Project>`,
			},
			[]string{"server:Web:Web", "cli:Tool:Tool"},
		},
		{
			"ruby executables", model.Ruby,
			map[string]string{"demo.gemspec": "Gem::Specification.new do |s|\n  s.executables = %w[one two]\nend\n"},
			[]string{"cli:exe/one:one", "cli:exe/two:two"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for rel, text := range tc.files {
				write(t, root, rel, text)
			}
			var got []string
			for _, e := range manifestEntries(root, tc.lang) {
				got = append(got, e.Kind+":"+e.Path+":"+e.Name)
			}
			sort.Strings(got)
			want := append([]string(nil), tc.want...)
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("entries = %v, want %v", got, want)
			}
		})
	}
}

// package.json 的 bin 对象保留文件里的键顺序，与 rust-anything 的
// preserve_order JSON 一致：不按名字排序。
func TestPackageBinObjectKeepsJSONOrder(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"@me/tool","bin":{"z":"./z.js","a":"./a.js","m":"./m.js"}}`)
	var got []string
	for _, bin := range packageBinEntries(root) {
		got = append(got, bin.name+"="+bin.path)
	}
	if strings.Join(got, ",") != "z=z.js,a=a.js,m=m.js" {
		t.Fatalf("bin order = %v", got)
	}
}

// 决策的 id、顺序和 topic 与 rust-anything 相同；问题与建议文本按 Go 目标
// 调整（Go front door、go/research、Wails），但 topic 不本地化。
func TestDecisionTopicsMatchRust(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"desk","devDependencies":{"electron":"30"}}`)
	entries := []analyze.WholeAppEntryPoint{{Kind: "cli", Path: "z.js", Name: "z"}}
	report := analyze.Report{Units: []analyze.UnitReport{
		{ID: "keep/x", Status: "keep", Notes: []string{"no Go equivalent."}},
		{ID: "block/x", Status: "blocked", Notes: []string{"uses X."}},
	}}
	partial := "crate-c"
	deps := []analyze.WholeAppDependency{
		{Name: "a", Fit: "none"},
		{Name: "b", Fit: "unknown"},
		{Name: "c", Fit: "partial", Crates: &partial},
	}
	pieces := []analyze.WholeAppPiece{{Wave: 1, Units: []string{"keep/x", "block/x"}, LOC: 10, Tangled: true}}
	got := decisions("cli", entries, report, deps, pieces, root, model.Ts)
	var ids, topics []string
	for _, d := range got {
		ids = append(ids, d.ID)
		topics = append(topics, d.Topic)
	}
	wantIDs := []string{"D1", "D2", "D3", "D4", "D5", "D6", "D7", "D8"}
	wantTopics := []string{
		"shape", "desktop shell", "keep keep/x", "blocked block/x",
		"dependency a", "dependency b", "dependency c", "tangled units",
	}
	if strings.Join(ids, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("ids = %v", ids)
	}
	if strings.Join(topics, ",") != strings.Join(wantTopics, ",") {
		t.Fatalf("topics = %v", topics)
	}
}

// 没有任何包时给一个根库入口（rust-anything 此时没有 entry point；这是
// Go 的文档化扩展，保证 shape=library 的计划也有入口）。
func TestLibraryEntryFallbackWithoutPackages(t *testing.T) {
	root := t.TempDir()
	got := libraryEntries(root, analyze.Report{})
	if len(got) != 1 || got[0].Kind != "library" || got[0].Path != "." {
		t.Fatalf("library entries = %#v", got)
	}
}

// bin 是对象时入口保留 JSON 键顺序（rust-anything 的 serde_json 开了
// preserve_order），脚本名可以带空格，Electron 应用给出桌面外壳决定。
func TestEntryParityAndElectronDecision(t *testing.T) {
	root := t.TempDir()
	write(t, root, "package.json", `{"name":"desk","bin":{"z":"./z.js","a":"./a.js"},"devDependencies":{"electron":"30"}}`)
	write(t, root, "pyproject.toml", "[project.scripts]\n\"my tool\" = \"pkg.cli:main\"  # quoted\n")
	write(t, root, "src/app.ts", "export function f(x: number) { return x; }\n")
	report, err := Analyze(root, model.Ts)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range report.WholeApp.EntryPoints {
		if e.Kind == "cli" {
			names = append(names, e.Name)
		}
	}
	want := "z,a,my tool"
	if strings.Join(names, ",") != want {
		t.Fatalf("entry names = %v, want %s", names, want)
	}
	found := false
	for _, d := range report.WholeApp.Decisions {
		if d.Topic == "desktop shell" && strings.Contains(d.Question, "Electron") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no Electron decision: %#v", report.WholeApp.Decisions)
	}
}
