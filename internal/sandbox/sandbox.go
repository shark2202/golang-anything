// Package sandbox 把原程序放进一个受限进程：没有网络（macOS 可用 loopback），
// 仓库只读，另有 CPU 限制（Linux 还有内存限制）。macOS 用 sandbox-exec，
// Linux 用 bubblewrap；工具缺失时明确报错，绝不静默不沙箱。
package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Options 描述一次沙箱运行。
type Options struct {
	// ReadOnly 是原程序的仓库：可读、不可写。
	ReadOnly string
	// Scratch 是本次运行自己的可写目录；Linux 下也是 TMPDIR。
	Scratch string
	// Writable 是额外可写目录（录制的工作目录）。
	Writable []string
	// Loopback 允许本地回环（HTTP 服务或本地 effects sink）；Linux 不支持。
	Loopback bool
}

// Tool 返回可用的沙箱工具；缺失时给出安装提示。
func Tool() (string, error) {
	if runtime.GOOS == "darwin" {
		const tool = "/usr/bin/sandbox-exec"
		if info, err := os.Stat(tool); err != nil || info.IsDir() {
			return "", fmt.Errorf("--sandbox 需要 sandbox-exec（macOS 自带 %s），但它不可用", tool)
		}
		return tool, nil
	}
	if runtime.GOOS == "linux" {
		path, err := exec.LookPath("bwrap")
		if err != nil {
			return "", fmt.Errorf("--sandbox 需要 bubblewrap（bwrap）：sudo apt install bubblewrap；或去掉 --sandbox")
		}
		return path, nil
	}
	return "", fmt.Errorf("--sandbox 只支持 Linux（bubblewrap）与 macOS（sandbox-exec），当前是 %s", runtime.GOOS)
}

func cpuSeconds() int {
	if v, err := strconv.Atoi(os.Getenv("RUST_ANYTHING_SANDBOX_CPU")); err == nil && v > 0 {
		return v
	}
	return 600
}

func memoryMB() int {
	if v, err := strconv.Atoi(os.Getenv("RUST_ANYTHING_SANDBOX_MEMORY_MB")); err == nil && v > 0 {
		return v
	}
	return 4096
}

// Wrap 返回在沙箱里运行 cmd 的新命令；原命令的 Dir/Env/stdio 会继承。
func Wrap(cmd *exec.Cmd, opts Options) (*exec.Cmd, error) {
	tool, err := Tool()
	if err != nil {
		return nil, err
	}
	real := func(path string) (string, error) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			return resolved, nil
		}
		return abs, nil
	}
	readOnly, err := real(opts.ReadOnly)
	if err != nil {
		return nil, err
	}
	scratch, err := real(opts.Scratch)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return nil, err
	}
	var writable []string
	for _, w := range opts.Writable {
		abs, err := real(w)
		if err != nil {
			return nil, err
		}
		writable = append(writable, abs)
	}
	program, err := exec.LookPath(cmd.Path)
	if err != nil {
		program = cmd.Path
	}
	// ulimit 由 /bin/sh 设置；CPU 限制两个平台都有，内存限制只在 Linux 生效。
	limit := fmt.Sprintf("ulimit -t %d; ", cpuSeconds())
	if runtime.GOOS == "linux" {
		limit += fmt.Sprintf("ulimit -v %d; ", memoryMB()*1024)
	}
	inner := append([]string{"-c", limit + `exec "$@"`, "sh", program}, cmd.Args[1:]...)
	var wrapped *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		var profile strings.Builder
		profile.WriteString(`(version 1)(allow default)(deny network*)(deny file-write* (subpath (param "REPO")))`)
		profile.WriteString(`(allow file-write* (subpath (param "SCRATCH")))`)
		for i := range writable {
			profile.WriteString(fmt.Sprintf(`(allow file-write* (subpath (param "W%d")))`, i))
		}
		if opts.Loopback {
			profile.WriteString(`(allow network-outbound (remote ip "localhost:*"))(allow network-inbound (local ip "localhost:*"))(allow network-bind (local ip "localhost:*"))`)
		}
		args := []string{"-p", profile.String(), "-D", "REPO=" + readOnly, "-D", "SCRATCH=" + scratch}
		for i, w := range writable {
			args = append(args, "-D", fmt.Sprintf("W%d=%s", i, w))
		}
		args = append(args, "--", "/bin/sh")
		wrapped = exec.Command(tool, append(args, inner...)...)
	case "linux":
		if opts.Loopback {
			return nil, fmt.Errorf("--sandbox 在 Linux 上给原程序独立网络，不能与 HTTP 服务或本地 effects sink 共用回环；请去掉 --sandbox")
		}
		// 与 rust-anything 的 process.rs 同参数：不挂 tmpfs /tmp——仓库或 scratch
		// 本身就可能位于 /tmp，整块 tmpfs 会把它们盖掉（Docker 验收抓到的 Linux
		// bug）；用 TMPDIR 指向 scratch 即可。
		args := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
		for _, d := range append([]string{scratch}, writable...) {
			args = append(args, "--bind", d, d)
		}
		args = append(args, "--unshare-net", "--unshare-pid", "--unshare-ipc",
			"--die-with-parent", "--new-session", "--setenv", "TMPDIR", scratch)
		if cmd.Dir != "" {
			args = append(args, "--chdir", cmd.Dir)
		}
		args = append(args, "--", "/bin/sh")
		wrapped = exec.Command(tool, append(args, inner...)...)
	}
	wrapped.Dir = cmd.Dir
	if cmd.Env != nil {
		wrapped.Env = append(append([]string{}, cmd.Env...), "TMPDIR="+scratch)
	} else {
		wrapped.Env = append(os.Environ(), "TMPDIR="+scratch)
	}
	wrapped.Stdin, wrapped.Stdout, wrapped.Stderr = cmd.Stdin, cmd.Stdout, cmd.Stderr
	return wrapped, nil
}
