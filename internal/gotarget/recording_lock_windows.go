//go:build windows

package gotarget

import (
	"errors"
	"syscall"
)

// acquireFileLock 用 CreateFile 的共享模式 0 独占锁文件；句柄关闭（进程退出也会）
// 释放锁。Windows 没有 flock，这是等价的原语。
func acquireFileLock(path string) (func(), error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, // 不共享：另一个进程拿不到这个句柄
		nil,
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0)
	if err != nil {
		return nil, err
	}
	if h == syscall.InvalidHandle {
		return nil, errors.New("CreateFile 返回无效句柄")
	}
	return func() { _ = syscall.CloseHandle(h) }, nil
}

func isLockBusy(err error) bool {
	// Windows 的 syscall 包没有为 ERROR_SHARING_VIOLATION 命名；32 是它的稳定值。
	const sharingViolation syscall.Errno = 32
	return errors.Is(err, sharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}
