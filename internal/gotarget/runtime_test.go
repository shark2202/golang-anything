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
