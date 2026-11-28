// Package proc 在时间限制内运行外部程序并捕获输出。
// 子进程的 stdout 走管道，绝不写到本进程的 stdout。
package proc

import (
	"bytes"
	"fmt"
	"os/exec"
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
