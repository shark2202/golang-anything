package gotarget

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrRecordingBusy 表示另一个进程正持有录制的写锁。
var ErrRecordingBusy = errors.New("recording is busy")

// RecordingLock 是端口录制的独占锁：record 会替换 cases.jsonl，fuzz/held-out 会
// 往里追加新用例，两个写者同时跑会让录制互相覆盖。锁文件在 .golang-anything/ 下，
// 由操作系统文件锁保证跨进程互斥；进程退出（包括被杀）时自动释放。
//
// 与 rust-anything 的 fuzz::RecordingLock 同一目的：写者必须互斥，读到被中断的
// fuzz 留下的临时用例时要能恢复。
type RecordingLock struct {
	release func()
}

const (
	recordingLockFile = "recording.lock"
	restoreDirName    = "fuzz-restore"
	restoreListFile   = "list"
)

// TakeRecordingLock 取得录制的独占锁；另一个进程持有时最多等待 wait。
func TakeRecordingLock(portDir string, wait time.Duration) (*RecordingLock, error) {
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(work, recordingLockFile)
	deadline := time.Now().Add(wait)
	for {
		release, err := acquireFileLock(path)
		if err == nil {
			return &RecordingLock{release: release}, nil
		}
		if !isLockBusy(err) {
			return nil, err
		}
		if wait <= 0 || time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: 另一个 record/fuzz 正在使用 %s（锁 %s）；等它结束后重试", ErrRecordingBusy, portDir, path)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Release 释放锁；重复调用无副作用。
func (l *RecordingLock) Release() {
	if l == nil || l.release == nil {
		return
	}
	l.release()
	l.release = nil
}

// RecoverInterrupted 把一次被中断的 fuzz 留下的临时用例换回录制。它只在拿得到
// 锁时动手：另一个进程正在写录制时，那些用例可能是它正要保留的，不能覆盖。
// 返回说明文字（没有恢复时为 ""）。调用方负责打印到 stderr。
func RecoverInterrupted(portDir string) (string, error) {
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(portDir, WorkDir, restoreDirName)
	if _, err := os.Stat(dir); err != nil {
		return "", nil
	}
	lock, err := TakeRecordingLock(portDir, 0)
	if err != nil {
		if errors.Is(err, ErrRecordingBusy) {
			// 另一个写者持有锁：它自己的录制不该被我们换掉。
			return "", nil
		}
		return "", err
	}
	defer lock.Release()
	restored, err := restoreLocked(portDir)
	if err != nil {
		return "", err
	}
	return restored, nil
}

// restoreLocked 假设调用方已经持有锁。
func restoreLocked(portDir string) (string, error) {
	dir := filepath.Join(portDir, WorkDir, restoreDirName)
	list, err := os.ReadFile(filepath.Join(dir, restoreListFile))
	if err != nil {
		if os.IsNotExist(err) {
			// 副本还没写完，录制没有被改过；丢掉半成品。
			return "", os.RemoveAll(dir)
		}
		return "", err
	}
	saved := map[string]bool{}
	for _, name := range splitLines(string(list)) {
		saved[name] = true
	}
	// 这一轮只写 cases.jsonl；名字表里没有的文件如果出现在端口里，说明是这一轮
	// 新建的，恢复时要删掉。
	roundFiles := []string{"cases.jsonl"}
	changed := false
	for _, name := range roundFiles {
		dst := filepath.Join(portDir, name)
		if saved[name] {
			src := filepath.Join(dir, name)
			data, err := os.ReadFile(src)
			if err != nil {
				return "", err
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return "", err
			}
			changed = true
		} else if err := os.Remove(dst); err == nil {
			changed = true
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if !changed {
		return "", nil
	}
	return "上次 fuzz/held-out 被中断，cases.jsonl 已恢复成录制时的内容", nil
}

// saveRestorePoint 在 fuzz 准备往 cases.jsonl 追加之前保存一份副本；副本目录最后
// 写 list，保证“没有 list”等于“录制还没被动过”。
func saveRestorePoint(portDir string) error {
	dir := filepath.Join(portDir, WorkDir, restoreDirName)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var present []string
	if data, err := os.ReadFile(filepath.Join(portDir, "cases.jsonl")); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "cases.jsonl"), data, 0o644); err != nil {
			return err
		}
		present = append(present, "cases.jsonl")
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(filepath.Join(dir, restoreListFile), []byte(joinLines(present)), 0o644)
}

// discardRestorePoint 在 fuzz 正常结束后丢弃副本：这次追加的用例是要保留的。
func discardRestorePoint(portDir string) error {
	return os.RemoveAll(filepath.Join(portDir, WorkDir, restoreDirName))
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '\n' {
			if line := s[start:i]; line != "" {
				out = append(out, line)
			}
			start = i + 1
		}
	}
	return out
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
