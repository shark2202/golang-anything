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

func TestMostlyWaits(t *testing.T) {
	high, low := 70.0, 10.0
	cases := []struct {
		name string
		hot  Hot
		want bool
	}{
		{"none", Hot{}, false},
		{"low", Hot{ChildPct: &low}, false},
		{"high", Hot{ChildPct: &high}, true},
	}
	for _, c := range cases {
		if got := c.hot.MostlyWaits(); got != c.want {
			t.Fatalf("%s: MostlyWaits = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProfilePythonChildWaits(t *testing.T) {
	py, ok := proc.FindPython()
	if !ok {
		t.Skip("python3/python 不可用")
	}
	repo := t.TempDir()
	source := `import subprocess

def fetch():
    subprocess.run(["sleep", "0.2"], check=True)

def main():
    fetch()
    print("done")

main()
`
	if err := os.WriteFile(filepath.Join(repo, "work.py"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{Repo: repo, Command: []string{py, "work.py"}, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	hot := findHot(res.Hot, "fetch")
	if hot == nil {
		t.Fatalf("没有 fetch 热点：%#v", res.Hot)
	}
	if hot.ChildPct == nil || *hot.ChildPct < 50 || !hot.MostlyWaits() {
		t.Fatalf("fetch childPct = %v, want >= 50 (hot=%+v procs=%+v)", hot.ChildPct, hot, res.ChildProcesses)
	}
	if len(res.ChildProcesses) == 0 || !strings.Contains(res.ChildProcesses[0].Command, "sleep") {
		t.Fatalf("child processes = %+v", res.ChildProcesses)
	}
}

func TestProfileNodeChildWaits(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用")
	}
	repo := t.TempDir()
	source := `const { execSync } = require('node:child_process')
function fetch() { execSync('sleep 0.2') }
function main() { fetch(); console.log('done') }
main()
`
	if err := os.WriteFile(filepath.Join(repo, "work.js"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{Repo: repo, Command: []string{node, "work.js"}, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	hot := findHot(res.Hot, "fetch")
	if hot == nil {
		t.Fatalf("没有 fetch 热点：%#v", res.Hot)
	}
	if hot.ChildPct == nil || *hot.ChildPct < 50 || !hot.MostlyWaits() {
		t.Fatalf("fetch childPct = %v, want >= 50 (hot=%+v procs=%+v)", hot.ChildPct, hot, res.ChildProcesses)
	}
}

func TestAnnotateWaitsMatchesRelativeAndURLPaths(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, "mod.py")
	hot := []Hot{{Name: "fetch", File: path, SelfMS: 10, CumMS: 100}}
	waits := []childWait{{
		MS: 80,
		Frames: []waitFrame{
			{File: "mod.py", Name: "fetch", Line: 4},
			{File: "file://" + path, Name: "fetch", Line: 4},
			{File: path, Name: "<module>", Line: 1},
		},
	}}
	procs := annotateWaits(hot, waits, repo)
	if hot[0].ChildPct == nil || *hot[0].ChildPct != 80 || !hot[0].MostlyWaits() {
		t.Fatalf("childPct = %v", hot[0].ChildPct)
	}
	if len(procs) != 1 || procs[0].Function != "fetch" || procs[0].MS != 80 {
		t.Fatalf("procs = %+v", procs)
	}
}

func findHot(hot []Hot, name string) *Hot {
	for i := range hot {
		if hot[i].Name == name {
			return &hot[i]
		}
	}
	return nil
}
