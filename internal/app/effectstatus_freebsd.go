//go:build freebsd

package app

import "syscall"

// FreeBSD 还给 SIGTHR 和 SIGLIBRT 名字；Rust 的列表同样只在这些平台包含它们。
func platformSignalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGEMT:
		return "SIGEMT"
	case syscall.SIGINFO:
		return "SIGINFO"
	case syscall.SIGTHR:
		return "SIGTHR"
	case syscall.SIGLIBRT:
		return "SIGLIBRT"
	}
	return ""
}
