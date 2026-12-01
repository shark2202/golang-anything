package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeWalkFile(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func treeFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out
}

// --fresh 从仓库复制时按忽略规则跳过生成文件，保留隐藏文件；.git 不复制。
// 复制已录制的快照（CopyTreeAll）不再过滤，因为录制时已经过滤过。
func TestCopyTreeIgnoreRules(t *testing.T) {
	src := t.TempDir()
	writeWalkFile(t, src, ".gitignore", "gen/\n")
	writeWalkFile(t, src, "keep.txt", "k")
	writeWalkFile(t, src, ".env", "secret")
	writeWalkFile(t, src, "gen/out.txt", "g")
	writeWalkFile(t, src, ".git/HEAD", "ref")

	filtered := t.TempDir()
	if err := CopyTree(src, filtered); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(treeFiles(t, filtered), ","); got != ".env,.gitignore,keep.txt" {
		t.Fatalf("CopyTree = %s", got)
	}

	all := t.TempDir()
	if err := CopyTreeAll(src, all); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(treeFiles(t, all), ","); got != ".env,.gitignore,gen/out.txt,keep.txt" {
		t.Fatalf("CopyTreeAll = %s", got)
	}
}

// --fresh 直接点名一个被 .gitignore 忽略的文件时仍然复制它：显式路径胜过
// 目录遍历的忽略规则（目录复制仍然跳过其中的被忽略文件）。
func TestFreshCopiesDirectlyNamedIgnoredFile(t *testing.T) {
	repo := t.TempDir()
	writeWalkFile(t, repo, ".gitignore", "gen/\n")
	writeWalkFile(t, repo, "gen/secret.txt", "s3cret")
	writeWalkFile(t, repo, "cli.py", `import pathlib
print(pathlib.Path("gen/secret.txt").read_text())
`)
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10,
		NoTraps: true, NoDocs: true, Fresh: []string{"gen/secret.txt"},
	}); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(CasesPath(repo), "files", "gen", "secret.txt")
	b, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatalf("named ignored file was not snapshotted: %v", err)
	}
	if string(b) != "s3cret" {
		t.Fatalf("snapshot = %q", b)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || !strings.Contains(cases[0].Expect.Stdout, "s3cret") {
		t.Fatalf("case did not run from the fresh copy: %+v", cases)
	}
}

// 快照记录应用写出的文件，按忽略规则跳过生成目录，但保留隐藏文件。
func TestSnapshotIgnoreRules(t *testing.T) {
	root := t.TempDir()
	writeWalkFile(t, root, ".gitignore", "gen/\n")
	writeWalkFile(t, root, "out.txt", "o")
	writeWalkFile(t, root, ".hidden", "h")
	writeWalkFile(t, root, "gen/ignored.txt", "g")
	got := snapshot(root, nil)
	if _, ok := got["gen/ignored.txt"]; ok {
		t.Fatalf("ignored file recorded: %v", got)
	}
	if _, ok := got[".hidden"]; !ok {
		t.Fatalf("hidden file missing: %v", got)
	}
	if _, ok := got["out.txt"]; !ok {
		t.Fatalf("output file missing: %v", got)
	}
}
