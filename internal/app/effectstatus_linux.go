//go:build linux

package app

import "syscall"

// platformSignalName 补充 Rust 在 Linux 上认识的 SIGPWR；SIGSTKFLT 只在
// Rust 列出它的架构上补充（见 effectstatus_linux_stkflt.go）。
func platformSignalName(sig syscall.Signal) string {
	if sig == syscall.SIGPWR {
		return "SIGPWR"
	}
	return linuxArchSignalName(sig)
}
