//go:build unix

package app

import (
	"fmt"
	"os"
	"syscall"
)

// effectExitStatus 给出与 Rust `std::process::ExitStatus` 相同的显示文本：
// 正常退出是 `exit status: N`，被信号终止是 `signal: N (SIGNAME)`。
func effectExitStatus(ps *os.ProcessState, code int) string {
	if ps != nil {
		if status, ok := ps.Sys().(syscall.WaitStatus); ok {
			if status.Signaled() {
				return signalStatusCore(status.Signal(), status.CoreDump())
			}
			if status.Exited() {
				return fmt.Sprintf("exit status: %d", status.ExitStatus())
			}
		}
	}
	if code >= 0 {
		return fmt.Sprintf("exit status: %d", code)
	}
	return "exit status: unknown"
}

// signalStatus 与 Rust 一样：认识的名字放在括号里，不认识时只写编号。
func signalStatus(sig syscall.Signal) string {
	return signalStatusCore(sig, false)
}

// signalStatusCore 在 Rust `ExitStatus` 的显示文本后追加 `(core dumped)`。
func signalStatusCore(sig syscall.Signal, coreDumped bool) string {
	text := fmt.Sprintf("signal: %d", int(sig))
	if name := signalName(sig); name != "" {
		text += fmt.Sprintf(" (%s)", name)
	}
	if coreDumped {
		text += " (core dumped)"
	}
	return text
}

// signalName 返回 Rust `ExitStatus` 显示的名字。Rust 的列表见
// library/std/src/sys/pal/unix/process/process_unix.rs；SIGEMT/SIGINFO
// 只在定义它们的平台出现。
func signalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	case syscall.SIGILL:
		return "SIGILL"
	case syscall.SIGTRAP:
		return "SIGTRAP"
	case syscall.SIGABRT:
		return "SIGABRT"
	case syscall.SIGBUS:
		return "SIGBUS"
	case syscall.SIGFPE:
		return "SIGFPE"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGUSR1:
		return "SIGUSR1"
	case syscall.SIGSEGV:
		return "SIGSEGV"
	case syscall.SIGUSR2:
		return "SIGUSR2"
	case syscall.SIGPIPE:
		return "SIGPIPE"
	case syscall.SIGALRM:
		return "SIGALRM"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGCHLD:
		return "SIGCHLD"
	case syscall.SIGCONT:
		return "SIGCONT"
	case syscall.SIGSTOP:
		return "SIGSTOP"
	case syscall.SIGTSTP:
		return "SIGTSTP"
	case syscall.SIGTTIN:
		return "SIGTTIN"
	case syscall.SIGTTOU:
		return "SIGTTOU"
	case syscall.SIGURG:
		return "SIGURG"
	case syscall.SIGXCPU:
		return "SIGXCPU"
	case syscall.SIGXFSZ:
		return "SIGXFSZ"
	case syscall.SIGVTALRM:
		return "SIGVTALRM"
	case syscall.SIGPROF:
		return "SIGPROF"
	case syscall.SIGWINCH:
		return "SIGWINCH"
	case syscall.SIGIO:
		return "SIGIO"
	case syscall.SIGSYS:
		return "SIGSYS"
	}
	return platformSignalName(sig)
}
