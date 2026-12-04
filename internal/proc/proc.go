// Package proc 在时间限制内运行外部程序并捕获输出。
// 子进程的 stdout 走管道，绝不写到本进程的 stdout。
package proc

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Run 启动 cmd，等待结束并返回合并输出。超过
// 超时的命令会被杀死并作为错误报告。
func Run(cmd *exec.Cmd, timeout time.Duration) (string, error) {
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	select {
	case err := <-done:
		return buf.String(), err
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
		return buf.String(), fmt.Errorf("超时（%s）", timeout)
	}
}

// FindPython 返回可用的 Python 解释器。Windows 的官方 Python 安装通常只
// 提供 python.exe，没有 python3.exe，所以两个名字都找；GOLANG_ANYTHING_PYTHON
// 可以显式指定。Windows 的 App Execution Alias 会让 shutil 找到 python3.exe
// 却一运行就失败，所以像 FindJava 一样只接受能启动的解释器。
func FindPython() (string, bool) {
	var candidates []string
	if override := os.Getenv("GOLANG_ANYTHING_PYTHON"); override != "" {
		candidates = append(candidates, override)
	}
	candidates = append(candidates, "python3", "python")
	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err != nil || !runsPython(path) {
			continue
		}
		return path, true
	}
	return "", false
}

func runsPython(path string) bool {
	cmd := exec.Command(path, "--version")
	_, err := Run(cmd, 10*time.Second)
	return err == nil
}

// FindJava 返回可运行的 java/javac 组合。macOS 自带的是会失败的桩，因此只有
// 在 -version 成功时才接受该路径；PATH 之后会尝试 Homebrew 的默认位置。
func FindJava() (string, string, bool) {
	candidates := [][2]string{
		{"java", "javac"},
		{"/opt/homebrew/opt/openjdk/bin/java", "/opt/homebrew/opt/openjdk/bin/javac"},
		{"/usr/local/opt/openjdk/bin/java", "/usr/local/opt/openjdk/bin/javac"},
	}
	for _, c := range candidates {
		java, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		javac, err := exec.LookPath(c[1])
		if err != nil {
			continue
		}
		if !runs(java) || !runs(javac) {
			continue
		}
		return java, javac, true
	}
	return "", "", false
}

func runs(path string) bool {
	cmd := exec.Command(path, "-version")
	_, err := Run(cmd, 10*time.Second)
	return err == nil
}

// FindDotnet 返回可运行的 .NET SDK。`dotnet --version` 必须在超时内回答，
// 这样只有运行时没有 SDK 的机器不会被当成可录制 C#。
// FindSwift 返回可运行的 swiftc。
func FindSwift() (string, bool) {
	var candidates []string
	if override := os.Getenv("GOLANG_ANYTHING_SWIFT"); override != "" {
		candidates = append(candidates, override)
	}
	candidates = append(candidates, "swiftc", "/usr/bin/swiftc")
	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, "--version")
		if output, err := Run(cmd, 20*time.Second); err == nil && strings.Contains(output, "Swift") {
			return path, true
		}
	}
	return "", false
}

func dotnetRootPath() string {
	if root := os.Getenv("DOTNET_ROOT"); root != "" {
		return root + "/dotnet"
	}
	return ""
}

func FindDotnet() (string, bool) {
	var candidates []string
	if override := os.Getenv("GOLANG_ANYTHING_DOTNET"); override != "" {
		candidates = append(candidates, override)
	}
	candidates = append(candidates,
		"dotnet",
		dotnetRootPath(),
		"/usr/share/dotnet/dotnet",
		"/usr/local/share/dotnet/dotnet",
		"/opt/homebrew/share/dotnet/dotnet",
		os.Getenv("HOME")+"/.dotnet/dotnet",
	)
	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, "--version")
		if output, err := Run(cmd, 20*time.Second); err == nil && strings.TrimSpace(output) != "" {
			return path, true
		}
	}
	return "", false
}
