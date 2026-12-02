package spec

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewApproveCheckFlow(t *testing.T) {
	root := filepath.Join(t.TempDir(), "hello-app")
	out, err := New(root, "hello-app")
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "hello-app" || len(out.Files) == 0 {
		t.Fatalf("new = %+v", out)
	}
	first, err := Check(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Done {
		t.Fatalf("未实现的应用不应 done：%+v", first)
	}
	approve, err := Approve(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(approve.Approved) != 1 || approve.Approved[0].Name != "hello" {
		t.Fatalf("approve = %+v", approve)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"),
		[]byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"Hello, world!\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := Check(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if !second.Done || second.Approved.Passed != 1 || second.Approved.Total != 1 {
		t.Fatalf("check = %+v", second)
	}
	// 编辑批准过的用例后必须重新批准。
	if err := os.WriteFile(filepath.Join(root, CasesDir, "hello.stdout"), []byte("bye\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := Check(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if third.Done || len(third.Failures) == 0 {
		t.Fatalf("用例改动后不应 done：%+v", third)
	}
	found := false
	for _, c := range third.Cases {
		if c.Name == "hello" && c.Standing == Changed {
			found = true
		}
	}
	if !found {
		t.Fatalf("standing 应为 changed：%+v", third.Cases)
	}
}

// spec check 的 Go 对应检查：unsafe 与 TODO 必须让 done=false，而不是只看用例。
func TestSpecChecksRejectUnsafeAndPlaceholders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "unsafe-app")
	if _, err := New(root, "unsafe-app"); err != nil {
		t.Fatal(err)
	}
	bad := `package main

import (
	"fmt"
	"unsafe"
)

func main() { fmt.Println(unsafe.Sizeof(1)); panic("TODO") }
`
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Approve(root, nil); err != nil {
		t.Fatal(err)
	}
	out, err := Check(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Done {
		t.Fatalf("unsafe/TODO 不应 done：%+v", out)
	}
	failed := map[string]bool{}
	for _, raw := range out.Checks {
		if c, ok := raw.(map[string]any); ok {
			if passed, _ := c["passed"].(bool); !passed {
				failed[c["name"].(string)] = true
			}
		}
	}
	if !failed["unsafe"] || !failed["placeholders"] {
		t.Fatalf("失败检查 = %v", failed)
	}

	// TODO 最常见的写法是注释；注释形态也必须命中。
	commentOnly := `package main

import "fmt"

// TODO: implement the real thing
func main() { fmt.Println("Hello, world!") }
`
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(commentOnly), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = Check(root, "")
	if err != nil {
		t.Fatal(err)
	}
	failed = map[string]bool{}
	for _, raw := range out.Checks {
		if c, ok := raw.(map[string]any); ok {
			if passed, _ := c["passed"].(bool); !passed {
				failed[c["name"].(string)] = true
			}
		}
	}
	if !failed["placeholders"] {
		t.Fatalf("注释 TODO 应命中 placeholders：%v", failed)
	}
}
