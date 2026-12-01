package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func writeFixture(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementsFilesIncludeAndSkipNonRegistry(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "requirements.txt", `# runtime
Requests>=2
-r extra.txt
--requirement more.txt
git+https://example.com/x.git
./vendor/foo.whl
click==8
-e .
`)
	writeFixture(t, root, "extra.txt", "PyYAML>=5\n")
	writeFixture(t, root, "more.txt", "requests[socks]\n")
	got := DeclaredDependencies(root, model.Python)
	want := []string{"click", "pyyaml", "requests"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("deps = %v, want %v", got, want)
	}
}

func TestSetupCfgAndPoetryDependencies(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "setup.cfg", `[metadata]
name = My_Pkg

[options]
install_requires =
    requests>=2
    click
`)
	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 || pkgs[0].Name != "my-pkg" {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "click,requests" {
		t.Fatalf("deps = %s", got)
	}

	poetry := t.TempDir()
	writeFixture(t, poetry, "pyproject.toml", `[tool.poetry.dependencies]
python = "^3.9"
PyYAML = "^6"
`)
	got := DeclaredDependencies(poetry, model.Python)
	if strings.Join(got, ",") != "pyyaml" {
		t.Fatalf("poetry deps = %v", got)
	}
}

func TestGradleCommentsAreNotDependencies(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "build.gradle.kts", `// implementation("commented:dep:1")
/* implementation("blocked:dep:1") */
android {
    packaging { resources { excludes += "META-INF/*" } }
}
dependencies {
    implementation("com.google.code.gson:gson:2.11.0")
    testImplementation("junit:junit:4.13.2")
}
`)
	got := DeclaredDependencies(root, model.Java)
	if strings.Join(got, ",") != "com.google.code.gson:gson" {
		t.Fatalf("deps = %v", got)
	}
	if stripped := withoutSlashComments(`excludes += "META-INF/*"`); !strings.Contains(stripped, "META-INF/*") {
		t.Fatalf("glob was stripped: %q", stripped)
	}
}

func TestRubyGroupAndDevelopmentDependencies(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "Gemfile", `source 'https://rubygems.org'
gem "sinatra"
group :test do
  gem "rspec"
end
`)
	writeFixture(t, root, "demo.gemspec", `Gem::Specification.new do |s|
  s.add_dependency "thor", "~> 1"
  s.add_development_dependency "rake"
end
`)
	pkgs := discoverPackages(root, model.Ruby)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "sinatra,thor" {
		t.Fatalf("deps = %s", got)
	}
	if got := strings.Join(pkgs[0].DevDeps, ","); got != "rspec,rake" {
		t.Fatalf("dev deps = %s", got)
	}
}

// 清单优先级与 rust-anything 相同：go.mod、构建文件、.NET、Python、
// Gemfile、composer.json，最后才是 package.json。
func TestManifestLanguagePrecedence(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "package.json", `{"name":"app"}`)
	writeFixture(t, root, "pyproject.toml", "[project]\nname = \"app\"\n")
	writeFixture(t, root, "app.py", "def f(x):\n    return x\n")
	writeFixture(t, root, "app.ts", "export function f(x: number) { return x; }\n")
	report, err := Analyze(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "python" {
		t.Fatalf("language = %q", report.Language)
	}

	// 嵌套清单不改变整仓默认语言（清单只看仓库根）。
	nested := t.TempDir()
	writeFixture(t, nested, "package.json", `{"name":"app"}`)
	writeFixture(t, nested, "app.ts", "export function f(x: number) { return x; }\n")
	writeFixture(t, nested, "sub/go.mod", "module example.com/sub\n")
	writeFixture(t, nested, "sub/main.go", "package main\n\nfunc main() {}\n")
	report, err = Analyze(nested, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "ts" {
		t.Fatalf("nested manifest changed language = %q", report.Language)
	}
}

func TestGitignoreAwareAnalyze(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, ".gitignore", "generated/\n")
	writeFixture(t, root, "generated/ignored.py", "def f(x):\n    return x\n")
	writeFixture(t, root, "src/kept.py", "def g(x):\n    return x\n")
	report, err := Analyze(root, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.SourceFiles != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if len(report.Units) != 1 || report.Units[0].ID != "src/kept.py" {
		t.Fatalf("units = %+v", report.Units)
	}

	hidden := t.TempDir()
	writeFixture(t, hidden, ".gitignore", "*.py\n")
	writeFixture(t, hidden, "a.py", "def f(x):\n    return x\n")
	report, err = Analyze(hidden, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.SourceFiles != 0 || !hasWarning(report.Warnings, "excluded by ignore rules") {
		t.Fatalf("report = %+v %v", report.Summary, report.Warnings)
	}
}

func TestCompiledAndTargetLanguageWarnings(t *testing.T) {
	empty := t.TempDir()
	writeFixture(t, empty, "README.md", "nothing\n")
	report, err := Analyze(empty, "")
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarning(report.Warnings, "supported language") {
		t.Fatalf("empty warnings = %v", report.Warnings)
	}

	compiled := t.TempDir()
	writeFixture(t, compiled, "app.jar", "binary")
	report, err = Analyze(compiled, model.Python)
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarning(report.Warnings, "compiled or packaged") {
		t.Fatalf("warnings = %v", report.Warnings)
	}

	goRepo := t.TempDir()
	writeFixture(t, goRepo, "go.mod", "module example.com/x\n")
	writeFixture(t, goRepo, "main.go", "package main\n\nfunc main() {}\n")
	report, err = Analyze(goRepo, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "go" || !hasWarning(report.Warnings, "target language") {
		t.Fatalf("report = %q %v", report.Language, report.Warnings)
	}
	if report.Summary.ParseErrors != 0 || len(report.Units) != 0 {
		t.Fatalf("go plan = %+v %+v", report.Summary, report.Units)
	}
	if _, err := Analyze(goRepo, model.Python); err == nil || !strings.Contains(err.Error(), "looks like go") {
		t.Fatalf("requested python error = %v", err)
	}
}

// setup.cfg 的 install_requires 可以写在一行；poetry 的依赖键可以带引号。
func TestSetupCfgSingleLineAndPoetryQuotedKeys(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "setup.cfg", `[metadata]
name = My_Pkg

[options]
install_requires = Requests>=2  # runtime
`)
	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 || pkgs[0].Name != "my-pkg" {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "requests" {
		t.Fatalf("deps = %s", got)
	}

	poetry := t.TempDir()
	writeFixture(t, poetry, "pyproject.toml", `[tool.poetry.dependencies]
python = "^3.9"
"PyYAML" = "^6"  # quoted key
`)
	got := DeclaredDependencies(poetry, model.Python)
	if strings.Join(got, ",") != "pyyaml" {
		t.Fatalf("poetry deps = %v", got)
	}
}

// Gradle 版本目录（libs.versions.toml）、add(...) 和 group/name 写法都能解析。
func TestGradleVersionCatalogAndDynamicDeclarations(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "gradle/libs.versions.toml", `[libraries]
gson = { module = "com.google.code.gson:gson", version.ref = "gson" }
junit = "junit:junit:4.13.2"
toml-add = { group = "com.example", name = "core", version = "1" }
`)
	writeFixture(t, root, "build.gradle.kts", `dependencies {
    implementation(libs.gson)
    testImplementation(libs.junit)
    implementation(libs.toml.add)
    add("implementation", "org.example:extra:1.0")
    implementation(group = "com.acme", name = "widget", version = "2")
}
`)
	got := DeclaredDependencies(root, model.Java)
	want := "com.acme:widget,com.example:core,com.google.code.gson:gson,org.example:extra"
	if strings.Join(got, ",") != want {
		t.Fatalf("deps = %v, want %s", got, want)
	}
	pkgs := discoverPackages(root, model.Java)
	dev := strings.Join(pkgs[0].DevDeps, ",")
	if dev != "junit:junit" {
		t.Fatalf("dev deps = %q", dev)
	}
}

// Gradle 版本目录的 bundles（数组可跨行）、plugin 别名和 libs.bundles.*
// 引用：一个 bundle 展开成多个依赖，plugin 别名解析成构建插件 id。
func TestGradleBundlesPluginsAndMultilineCatalog(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "gradle/libs.versions.toml", `[libraries]
gson = { module = "com.google.code.gson:gson", version.ref = "gson" }
core = "com.example:core:1"
junit = "junit:junit:4.13.2"

[bundles]
common = [
    "gson",
    "core",
]

[plugins]
kotlin = { id = "org.jetbrains.kotlin.jvm", version.ref = "kotlin" }
shorthand = "org.example.build:1.2"
`)
	writeFixture(t, root, "build.gradle.kts", `plugins {
    alias(libs.plugins.kotlin)
    alias(libs.plugins.shorthand)
}
dependencies {
    implementation(libs.bundles.common)
    testImplementation(libs.junit)
}
`)
	pkgs := discoverPackages(root, model.Java)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "com.example:core,com.google.code.gson:gson" {
		t.Fatalf("deps = %s", got)
	}
	if got := strings.Join(pkgs[0].DevDeps, ","); got != "junit:junit,org.example.build,org.jetbrains.kotlin.jvm" {
		t.Fatalf("dev deps = %s", got)
	}
}

// pyproject 的可选依赖组和 dynamic 依赖：optional-dependencies 是开发/可选
// 依赖，setuptools 的 dynamic file 列表静态读取。
func TestPythonOptionalAndDynamicDependencies(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "pyproject.toml", `[project]
name = "Demo_Pkg"
dynamic = ["dependencies"]

[project.optional-dependencies]
dev = [
    "pytest>=7",
    "ruff",
]
socks = ["PySocks"]

[tool.setuptools.dynamic]
dependencies = {file = ["requirements-prod.txt"]}
`)
	writeFixture(t, root, "requirements-prod.txt", "requests>=2\n# a comment\n")
	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 || pkgs[0].Name != "demo-pkg" {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "requests" {
		t.Fatalf("deps = %s", got)
	}
	if got := strings.Join(pkgs[0].DevDeps, ","); got != "pysocks,pytest,ruff" {
		t.Fatalf("dev deps = %s", got)
	}
}

// setup.py 的列表/字典变量、extras_require 可选组、tests_require 和静态可读
// 的 read_requirements(...) 文件。
func TestSetupPyOptionalAndDynamicGroups(t *testing.T) {
	root := t.TempDir()
	src := `from setuptools import setup

INSTALL = [
    "requests[socks]>=2",
    "click",
]
EXTRAS = {
    "dev": ["pytest", "ruff"],
    "socks": ["PySocks"],
}

setup(
    name="My_App",
    install_requires=INSTALL,
    extras_require=EXTRAS,
    tests_require=["coverage"],
    setup_requires=["setuptools>=68"],
)
`
	writeFixture(t, root, "setup.py", src)
	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "click,requests" {
		t.Fatalf("deps = %s", got)
	}
	if got := strings.Join(pkgs[0].DevDeps, ","); got != "coverage,pysocks,pytest,ruff,setuptools" {
		t.Fatalf("dev deps = %s", got)
	}

	dynamic := t.TempDir()
	writeFixture(t, dynamic, "setup.py", `from setuptools import setup
setup(name="x", install_requires=read_requirements("requirements-extra.txt"))
`)
	writeFixture(t, dynamic, "requirements-extra.txt", "click==8\n")
	dynPkgs := discoverPackages(dynamic, model.Python)
	if len(dynPkgs) != 1 || strings.Join(dynPkgs[0].Deps, ",") != "click" {
		t.Fatalf("dynamic deps = %+v", dynPkgs)
	}
}

// pyproject 的 dynamic attr、flit/hatch/poetry/pdm 后端配置里能静态读到的
// 依赖都读取；不执行构建后端。
func TestPyprojectDynamicAttrAndBackendHooks(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "pyproject.toml", `[project]
name = "demo"
dynamic = ["dependencies"]

[tool.setuptools.dynamic]
dependencies = {attr = "demo.deps.REQUIRES"}

[tool.flit.metadata]
requires = ["flitdep>=1"]

[tool.flit.metadata.requires-extra]
test = ["coverage"]

[tool.hatch.metadata.hooks.requirements_txt]
files = ["requirements-extra.txt"]

[tool.poetry.group.dev.dependencies]
pytest = "^8"

[tool.pdm.dev-dependencies]
lint = ["ruff"]
`)
	writeFixture(t, root, "demo/deps.py", `REQUIRES = [
    "requests>=2",
    "attrs; python_version >= '3.8'",
]
`)
	writeFixture(t, root, "requirements-extra.txt", "httpx\n")
	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "attrs,flitdep,httpx,requests" {
		t.Fatalf("deps = %s", got)
	}
	if got := strings.Join(pkgs[0].DevDeps, ","); got != "coverage,pytest,ruff" {
		t.Fatalf("dev deps = %s", got)
	}
}

// setup.py 的字符串字面量可以带环境变量标记（内含另一种引号），
// open(...).read().splitlines() 读文件也是静态可读的。
func TestSetupPyMarkersAndOpenedRequirements(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "setup.py", `from setuptools import setup

setup(
    name="demo",
    install_requires=[
        "requests>=2",
        "pywin32; sys_platform == 'win32'",
        "importlib-metadata; python_version < \"3.8\"",
    ],
)
`)
	pkgs := discoverPackages(root, model.Python)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "importlib-metadata,pywin32,requests" {
		t.Fatalf("marker deps = %s", got)
	}

	opened := t.TempDir()
	writeFixture(t, opened, "setup.py", `import io
from setuptools import setup

REQS = open("requirements.txt").read().splitlines()
MORE = io.open("more.txt").read().splitlines()

setup(name="x", install_requires=REQS)
setup(name="y", install_requires=MORE)
`)
	writeFixture(t, opened, "requirements.txt", "click==8\n")
	writeFixture(t, opened, "more.txt", "rich\n")
	got := DeclaredDependencies(opened, model.Python)
	if strings.Join(got, ",") != "click,rich" {
		t.Fatalf("opened deps = %v", got)
	}
}

func TestPomPropertiesResolveCoordinates(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "pom.xml", `<project>
  <groupId>com.example</groupId>
  <artifactId>app</artifactId>
  <properties>
    <lib.group>com.google.code.gson</lib.group>
    <gson.version>2.11</gson.version>
  </properties>
  <dependencies>
    <dependency>
      <groupId>${lib.group}</groupId>
      <artifactId>gson</artifactId>
      <version>${gson.version}</version>
    </dependency>
    <dependency>
      <groupId>${project.groupId}</groupId>
      <artifactId>util</artifactId>
      <scope>test</scope>
    </dependency>
  </dependencies>
</project>
`)
	pkgs := discoverPackages(root, model.Java)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v", pkgs)
	}
	if got := strings.Join(pkgs[0].Deps, ","); got != "com.google.code.gson:gson" {
		t.Fatalf("deps = %s", got)
	}
	if got := strings.Join(pkgs[0].DevDeps, ","); got != "com.example:util" {
		t.Fatalf("dev deps = %s", got)
	}
}
