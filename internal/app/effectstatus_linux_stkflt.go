//go:build linux && (386 || amd64 || arm || arm64)

package app

import "syscall"

// Rust 只在 Linux 的 x86/x86_64/arm/aarch64 上把信号 16 命名为 SIGSTKFLT。
func linuxArchSignalName(sig syscall.Signal) string {
	if sig == syscall.SIGSTKFLT {
		return "SIGSTKFLT"
	}
	return ""
}
