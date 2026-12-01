//go:build !unix

package app

import "os/exec"

// Windows 没有进程组信号；超时只停止 shell 本身，与 Rust 在 Windows 上调用
// `Child::kill` 的行为一致。
func setEffectProcessGroup(*exec.Cmd) {}

func killEffectProcess(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
