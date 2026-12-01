//go:build darwin || ios || dragonfly || netbsd || openbsd

package app

import "syscall"

// platformSignalName 补充 Rust 在这些平台认识的信号名。
func platformSignalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGEMT:
		return "SIGEMT"
	case syscall.SIGINFO:
		return "SIGINFO"
	}
	return ""
}
