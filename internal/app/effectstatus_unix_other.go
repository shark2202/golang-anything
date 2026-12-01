//go:build unix && !linux && !darwin && !ios && !dragonfly && !freebsd && !netbsd && !openbsd

package app

import "syscall"

// 这些平台没有额外于公共列表的 Rust 信号名。
func platformSignalName(syscall.Signal) string {
	return ""
}
