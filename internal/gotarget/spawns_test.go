package gotarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func spawnsPort(t *testing.T, original, port string) Check {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "calc.py"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	portFile := filepath.Join(root, "port.go")
	if err := os.WriteFile(portFile, []byte(port), 0o644); err != nil {
		t.Fatal(err)
	}
	return spawnsCheck(model.Manifest{Root: root, Lang: model.Python}, []string{portFile})
}

func TestSpawnsCheck(t *testing.T) {
	execPort := `package calc

import "os/exec"

func Add() { _, _ = exec.Command("python3", "-c", "print(1)").Output() }
`
	// 原程序只在注释/字符串里提到 subprocess：不能解锁端口。
	for _, original := range []string{
		"# subprocess is mentioned in a comment only\n",
		"x = \"subprocess\"\n",
	} {
		if c := spawnsPort(t, original, execPort); c.Passed {
			t.Fatalf("注释/字符串不应解锁 spawns：%+v", c)
		}
		if c := spawnsPort(t, original, execPort+"// SPAWNS: fixture\n"); c.Passed {
			t.Fatalf("原程序不起进程时标记也不应放行：%+v", c)
		}
	}
	// 原程序真的 import subprocess：文件级标记放行（import 行或调用行都行）。
	original := "import subprocess\nsubprocess.run(['ls'])\n"
	for _, marked := range []string{
		execPort + "// SPAWNS: fixture\n",
		`package calc

// SPAWNS: fixture
import "os/exec"

func Add() { _, _ = exec.Command("python3", "-c", "print(1)").Output() }
`,
	} {
		if c := spawnsPort(t, original, marked); !c.Passed {
			t.Fatalf("原程序起进程时标记应放行：%+v", c)
		}
	}
	// syscall 的 exec 路径也要抓。
	sysPort := `package calc

import "syscall"

func Add() { _, _, _ = syscall.Syscall(syscall.SYS_EXECVE, 0, 0, 0) }
`
	if c := spawnsPort(t, "x = 1\n", sysPort); c.Passed {
		t.Fatalf("syscall.SYS_EXECVE 应被抓住：%+v", c)
	}
	// syscall/unix 的四种绕法也必须抓住。
	for _, port := range []string{
		`package calc

import "syscall"

func Add() { _, _, _ = syscall.RawSyscall(syscall.SYS_EXECVE, 0, 0, 0) }
`,
		`package calc

import "syscall"

func Add() { _, _, _ = syscall.Syscall6(syscall.SYS_EXECVE, 0, 0, 0, 0, 0) }
`,
		`package calc

import "golang.org/x/sys/unix"

func Add() { _ = unix.Exec("/bin/sh", nil, nil) }
`,
		`package calc

import "os"

func Add() { _, _ = os.StartProcess("/bin/sh", nil, nil) }
`,
	} {
		if c := spawnsPort(t, "x = 1\n", port); c.Passed {
			t.Fatalf("应抓住进程启动：%+v", c)
		}
	}
	// 函数值与常量间接：同样算启动进程。
	for _, port := range []string{
		`package calc

import "os/exec"

func Add() { c := exec.Command; _ = c }
`,
		`package calc

import "syscall"

const e = syscall.SYS_EXECVE

func Add() { _, _, _ = syscall.Syscall(e, 0, 0, 0) }
`,
		`package calc

import "os/exec"

func helper(f func(string, ...string) any) {}

func Add() { helper(exec.Command) }
`,
	} {
		if c := spawnsPort(t, "x = 1\n", port); c.Passed || !strings.Contains(c.Detail, "需人工确认") {
			t.Fatalf("函数值/常量间接应 unknown 且说明人工确认：%+v", c)
		}
	}
	// 端口只有注释里的 token：放行。
	commentPort := `package calc

// exec.Command is mentioned in a comment only
func Add() {}
`
	if c := spawnsPort(t, "x = 1\n", commentPort); !c.Passed {
		t.Fatalf("注释里的 token 不应算：%+v", c)
	}
}
