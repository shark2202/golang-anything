//go:build !unix

package app

import (
	"fmt"
	"os"
)

// effectExitStatus 在非 Unix 系统上只能可靠地拿到退出码。
func effectExitStatus(ps *os.ProcessState, code int) string {
	if code >= 0 {
		return fmt.Sprintf("exit status: %d", code)
	}
	if ps != nil {
		return ps.String()
	}
	return "exit status: unknown"
}
