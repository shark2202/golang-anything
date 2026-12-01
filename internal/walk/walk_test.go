package walk

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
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

func files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	if err := Walk(root, nil, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// 仓库上层的 .gitignore 不生效；仓库根和子目录的 .gitignore 生效。
func TestIgnoreFilesAboveRepositoryAreNotRead(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "home", "proj")
	write(t, tmp, "home/.gitignore", "*\n")
	write(t, repo, "src/a.ts", "")
	write(t, repo, "src/gen/b.ts", "")

	if got := files(t, repo); len(got) != 2 {
		t.Fatalf("not a repository: %v", got)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, repo, ".gitignore", "/src/gen/\n")
	if got := files(t, repo); len(got) != 1 || got[0] != "src/a.ts" {
		t.Fatalf("repository root: %v", got)
	}
	if got := files(t, filepath.Join(repo, "src")); len(got) != 1 || got[0] != "a.ts" {
		t.Fatalf("folder inside the repository: %v", got)
	}
}

// 嵌套 .gitignore 相对自己的目录，negation 可以重新包含，.ignore 也生效。
func TestNestedRulesNegationAndIgnoreFile(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".gitignore", "build/\n*.log\n!keep.log\n")
	write(t, root, ".ignore", "tmp/\n")
	write(t, root, "src/.gitignore", "generated.ts\n!generated.ts\n")
	write(t, root, "src/app.ts", "")
	write(t, root, "src/generated.ts", "")
	write(t, root, "build/out.ts", "")
	write(t, root, "tmp/out.ts", "")
	write(t, root, "debug.log", "")
	write(t, root, "keep.log", "")

	got := files(t, root)
	want := []string{"keep.log", "src/app.ts", "src/generated.ts"}
	if len(got) != len(want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("files = %v, want %v", got, want)
		}
	}
}

// 隐藏文件与目录像 ignore 的 hidden(true) 一样跳过。
func TestHiddenEntriesAreSkipped(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".hidden.ts", "")
	write(t, root, ".config/settings.ts", "")
	write(t, root, "src/app.ts", "")
	got := files(t, root)
	if len(got) != 1 || got[0] != "src/app.ts" {
		t.Fatalf("files = %v", got)
	}
}

// ** 与字符类遵循 gitignore。
func TestGlobstarAndClasses(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".gitignore", "**/gen/**\nsrc/[ab].ts\n")
	write(t, root, "src/a.ts", "")
	write(t, root, "src/c.ts", "")
	write(t, root, "src/gen/x.ts", "")
	write(t, root, "deep/gen/y.ts", "")
	got := files(t, root)
	want := []string{"src/c.ts"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

// .git/info/exclude 也生效，且 .gitignore 的 negation 优先于它。
func TestGitInfoExclude(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, repo, ".git/info/exclude", "*.tmp\nbuild/\n")
	write(t, repo, ".gitignore", "!keep.tmp\n")
	write(t, repo, "a.tmp", "")
	write(t, repo, "keep.tmp", "")
	write(t, repo, "build/x.ts", "")
	write(t, repo, "src/a.ts", "")
	got := files(t, repo)
	want := []string{"keep.tmp", "src/a.ts"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

// WalkHidden 保留隐藏文件；map 用它来找隐藏目录里的端口。
func TestWalkHidden(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".hidden/port.json", "{}")
	write(t, root, "src/a.ts", "")
	var got []string
	if err := WalkHidden(root, nil, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		got = append(got, filepath.ToSlash(rel))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{".hidden/port.json", "src/a.ts"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("hidden walk = %v, want %v", got, want)
	}
}

// IgnoredFiles 只数被忽略规则隐藏的源文件。
func TestIgnoredFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".gitignore", "gen/\n")
	write(t, root, "src/a.py", "")
	write(t, root, "gen/b.py", "")
	write(t, root, "gen/readme.txt", "")
	if got := IgnoredFiles(root, nil, []string{"py"}); got != 1 {
		t.Fatalf("ignored = %d, want 1", got)
	}
}

// git 的全局 exclude 文件（core.excludesFile）在仓库内生效，规则相对进程
// 工作目录（与 ignore crate 一致），且排在 .gitignore 之后；仓库外不读。
func TestGlobalExcludesApplyInsideRepository(t *testing.T) {
	home := t.TempDir()
	global := filepath.Join(home, "global-ignore")
	if err := os.WriteFile(global, []byte("*.gen\n!src/keep.gen\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, ".gitconfig")
	text := "[core]\n\texcludesFile = " + global + "\n"
	if err := os.WriteFile(config, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)

	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "src/a.py", "")
	write(t, repo, "src/x.gen", "")
	write(t, repo, "src/keep.gen", "")
	write(t, repo, ".gitignore", "!src/keep.gen\n")
	chdir(t, repo)
	got := files(t, repo)
	want := []string{"src/a.py", "src/keep.gen"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", got, want)
	}

	// 同一个全局规则在仓库外不生效：那里没有 git 上下文。
	outside := t.TempDir()
	write(t, outside, "a.gen", "")
	chdir(t, outside)
	if got := files(t, outside); len(got) != 1 || got[0] != "a.gen" {
		t.Fatalf("outside repository = %v", got)
	}
}

// 全局规则的锚点跟随进程工作目录，而不是仓库根：从仓库外扫描时
// `src/*.gen` 不匹配，进入仓库后才匹配。
func TestGlobalExcludesAnchorAtCWD(t *testing.T) {
	home := t.TempDir()
	global := filepath.Join(home, "global-ignore")
	if err := os.WriteFile(global, []byte("src/*.gen\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, ".gitconfig")
	if err := os.WriteFile(config, []byte("[core]\n\texcludesFile = "+global+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)

	parent := t.TempDir()
	repo := filepath.Join(parent, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "src/a.py", "")
	write(t, repo, "src/x.gen", "")

	chdir(t, parent)
	if got := files(t, repo); strings.Join(got, ",") != "src/a.py,src/x.gen" {
		t.Fatalf("from parent, global pattern should not anchor to repo root: %v", got)
	}
	chdir(t, repo)
	if got := files(t, repo); strings.Join(got, ",") != "src/a.py" {
		t.Fatalf("from repo, src/*.gen should apply: %v", got)
	}
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// WalkAll 不读忽略规则也不跳过隐藏项，复制快照时使用。
func TestWalkAllKeepsIgnoredAndHidden(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".gitignore", "gen/\n")
	write(t, root, ".hidden/a.txt", "")
	write(t, root, "gen/b.txt", "")
	write(t, root, "src/c.txt", "")
	var got []string
	if err := WalkAll(root, nil, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		got = append(got, filepath.ToSlash(rel))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{".gitignore", ".hidden/a.txt", "gen/b.txt", "src/c.txt"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("WalkAll = %v, want %v", got, want)
	}
}
