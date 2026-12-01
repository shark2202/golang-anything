package profile

import (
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
