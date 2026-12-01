package app

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
)

// shellErrorDetail 把启动失败的操作系统错误写成 Rust `std::io::Error` 的显示文本：
// `No such file or directory (os error 2)`。Go 的 errno 文本只有首字母大小写
// 与 libc strerror 不同，其余相同。
func shellErrorDetail(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		text := errno.Error()
		if text != "" {
			text = strings.ToUpper(text[:1]) + text[1:]
		}
		return fmt.Sprintf("%s (os error %d)", text, int(errno))
	}
	return err.Error()
}
