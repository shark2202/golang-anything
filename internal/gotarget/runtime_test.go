package gotarget

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeCheck(t *testing.T) {
	cases := []struct {
		name string
		src  string
		pass bool
	}{
		{"plugin", "package p\n\nimport \"plugin\"\n\nfunc F() { _, _ = plugin.Open(\"x.so\") }\n", false},
		{"outside", "package p\n\nimport \"os\"\n\nfunc F() { _, _ = os.ReadFile(\"../original.py\") }\n", false},
		{"absolute", "package p\n\nimport \"os\"\n\nfunc F() { _, _ = os.ReadFile(\"/etc/hosts\") }\n", false},
		{"inside", "package p\n\nimport \"os\"\n\nfunc F() { _, _ = os.ReadFile(\"data.txt\") }\n", true},
		{"no-read", "package p\n\nfunc F() int { return 1 }\n", true},
	}
	for _, c := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, "port.go")
		if err := os.WriteFile(path, []byte(c.src), 0o644); err != nil {
			t.Fatal(err)
		}
		check := runtimeCheck([]string{path})
		if check.Passed != c.pass {
			t.Fatalf("%s: %+v", c.name, check)
		}
	}
}

func TestRuntimeCheckRejectsDlopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "port.go")
	src := "package p\n\nimport \"syscall\"\n\nfunc F() { _, _ = syscall.Dlopen(\"x.dylib\") }\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := runtimeCheck([]string{path}); c.Passed {
		t.Fatalf("Dlopen 未被拒绝：%+v", c)
	}
}

func TestRuntimeCheckIgnoresCommentsAndResolvesAliases(t *testing.T) {
	dir := t.TempDir()
	comment := filepath.Join(dir, "comment.go")
	if err := os.WriteFile(comment, []byte("package p\n\n// os.ReadFile(\"../original.py\") 只是注释\nfunc F() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := runtimeCheck([]string{comment}); !c.Passed {
		t.Fatalf("注释里的调用不应触发：%+v", c)
	}
	alias := filepath.Join(dir, "alias.go")
	src := "package p\n\nimport o \"os\"\n\nfunc F() { _, _ = o.ReadFile(\"../original.py\") }\n"
	if err := os.WriteFile(alias, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := runtimeCheck([]string{alias}); c.Passed {
		t.Fatalf("别名 import 的外部读取未被拒绝：%+v", c)
	}
}
