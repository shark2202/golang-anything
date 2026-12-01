//go:build unix

package app

import (
	"os/exec"
	"syscall"
)

// setEffectProcessGroup 把 shell 放进自己的进程组，与 Rust `process::spawn`
// 的 `process_group(0)` 一致；超时时整组一起停止，不留子进程。
func setEffectProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killEffectProcess(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
