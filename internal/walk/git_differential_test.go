package walk

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestWalkMatchesGitCheckIgnore is a differential test against git itself. The
// corpus exercises comments, negation, directory rules, anchoring, `?`,
// character classes, `**`, escaped spaces and markers, nested ignore files and
// hidden files, and every file is checked with `git check-ignore`.
func TestWalkMatchesGitCheckIgnore(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	isolateGit(t)

	write(t, root, ".gitignore", `# a comment
build/
*.log
!keep.log
generated.*
!src/generated.keep.ts
src/[ab].ts
src/?ingle.ts
**/gen/**
/rootonly.txt
docs/**/draft.md
trailing\ space.txt
\#hash.txt
\!bang.txt
[!x]class.txt
escaped\.dot.txt
`)
	write(t, root, "nested/.gitignore", "inner.txt\n")
	for _, rel := range []string{
		"build/out.txt",
		"debug.log",
		"keep.log",
		"generated.old",
		"src/generated.keep.ts",
		"src/a.ts",
		"src/c.ts",
		"src/single.ts",
		"src/gen/x.ts",
		"deep/gen/y.ts",
		"rootonly.txt",
		"sub/rootonly.txt",
		"docs/draft.md",
		"docs/a/draft.md",
		"docs/a/other.md",
		"trailing space.txt",
		"#hash.txt",
		"!bang.txt",
		"aclass.txt",
		"xclass.txt",
		"escaped.dot.txt",
		"escapedXdot.txt",
		"nested/inner.txt",
		"nested/other.txt",
		".hidden/secret.txt",
	} {
		write(t, root, rel, "")
	}

	runGit(t, git, root, "init", "-q")

	kept := map[string]bool{}
	if err := WalkHidden(root, func(name string) bool { return name == ".git" }, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		kept[filepath.ToSlash(rel)] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	candidates := treeFiles(t, root)
	var mismatches []string
	for _, rel := range candidates {
		gitIgnored := gitCheckIgnore(t, git, root, rel)
		ourIgnored := !kept[rel]
		if gitIgnored != ourIgnored {
			mismatches = append(mismatches, rel+" git="+boolText(gitIgnored)+" walk="+boolText(ourIgnored))
		}
	}
	if len(mismatches) > 0 {
		t.Fatalf("walk disagrees with git check-ignore:\n%s", strings.Join(mismatches, "\n"))
	}
}

func isolateGit(t *testing.T) {
	t.Helper()
	iso := t.TempDir()
	empty := filepath.Join(iso, "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"GIT_CONFIG_GLOBAL":   empty,
		"GIT_CONFIG_SYSTEM":   empty,
		"GIT_CONFIG_NOSYSTEM": "1",
		"HOME":                iso,
		"USERPROFILE":         iso,
		"XDG_CONFIG_HOME":     iso,
	} {
		t.Setenv(key, value)
	}
}

func runGit(t *testing.T, git, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command(git, append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func gitCheckIgnore(t *testing.T, git, root, rel string) bool {
	t.Helper()
	cmd := exec.Command(git, "-C", root, "check-ignore", "-q", "--no-index", "--", rel)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	err := cmd.Run()
	if err == nil {
		return true
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	t.Fatalf("git check-ignore %s: %v", rel, err)
	return false
}

// treeFiles lists every regular file under root except the repository metadata.
func treeFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func boolText(value bool) string {
	if value {
		return "ignored"
	}
	return "kept"
}
