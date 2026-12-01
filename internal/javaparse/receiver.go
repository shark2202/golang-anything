package javaparse

import (
	"strings"

	"golang-anything/internal/model"
)

// Receiver 返回导出的声明类与方法名。Go 的 Java 解析器把类记录在
// Func.Receiver；若只有带点的名称，则按最后一个点拆开。
func Receiver(fn model.Func) (string, string) {
	if fn.Receiver != "" {
		return fn.Receiver, fn.Name
	}
	head := fn.Name
	if i := strings.IndexByte(head, '('); i >= 0 {
		head = head[:i]
	}
	if i := strings.LastIndexByte(head, '.'); i >= 0 {
		return head[:i], head[i+1:]
	}
	return "", head
}
