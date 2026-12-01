//go:build linux && !(386 || amd64 || arm || arm64)

package app

import "syscall"

// Rust 不在这些架构上命名 SIGSTKFLT。
func linuxArchSignalName(syscall.Signal) string { return "" }
