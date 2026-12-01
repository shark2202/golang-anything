package gotarget

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/tetratelabs/wazero"
)

// WasmABI 是一个 Go WASM 回桥产物的结构摘要。它由 wazero 编译/加载模块后
// 从 import/export 表和 ABI 字符串得到，不需要 Node，也不需要实例化
// gojs 运行时（那是 wasm_exec.js 的职责）。
type WasmABI struct {
	Size      int      `json:"size"`
	Imports   []string `json:"imports"`
	Exports   []string `json:"exports"`
	GoJS      bool     `json:"gojs"`
	SyscallJS bool     `json:"syscallJs"`
	Entry     bool     `json:"entry"`
	Memory    bool     `json:"memory"`
	GoCall    bool     `json:"goCall"`
	GoFree    bool     `json:"goFree"`
}

// VerifyWasmABI 加载并校验一个 Go WASM 回桥文件。wazero 负责解析、验证和
// 编译模块；GoCall/GoFree 是 syscall/js 在运行时注册到 JS 全局的名字，不是
// WASM 导出，因此按数据段里的 ABI 字符串检查。行为（错误映射、GoFree 调用）
// 仍由 Node 探针验收，见 wasmCheck 和 verifyWasmABI。
func VerifyWasmABI(path string) (WasmABI, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return WasmABI{}, err
	}
	return VerifyWasmABIBytes(b)
}

// VerifyWasmABIBytes 是 VerifyWasmABI 的字节版本，供测试和调用方复用。
func VerifyWasmABIBytes(b []byte) (WasmABI, error) {
	var abi WasmABI
	abi.Size = len(b)
	ctx := context.Background()
	r := wazero.NewRuntime(ctx)
	defer r.Close(ctx)
	module, err := r.CompileModule(ctx, b)
	if err != nil {
		return abi, fmt.Errorf("WASM 模块无法加载：%w", err)
	}
	defer module.Close(ctx)

	for _, f := range module.ImportedFunctions() {
		mod, name, ok := f.Import()
		if !ok {
			continue
		}
		full := mod + "." + name
		abi.Imports = append(abi.Imports, full)
		if mod != "gojs" {
			continue
		}
		if name == "runtime.wasmExit" || name == "runtime.wasmWrite" || name == "runtime.nanotime1" {
			abi.GoJS = true
		}
		if strings.HasPrefix(name, "syscall/js.") {
			abi.SyscallJS = true
		}
	}
	for name := range module.ExportedFunctions() {
		abi.Exports = append(abi.Exports, name)
		if name == "run" {
			abi.Entry = true
		}
	}
	if len(module.ExportedMemories()) > 0 {
		abi.Memory = true
	}
	sort.Strings(abi.Imports)
	sort.Strings(abi.Exports)
	// Go 字符串字面量以原始字节保存在数据段；回桥用它们注册全局名。
	abi.GoCall = bytes.Contains(b, []byte("GoCall"))
	abi.GoFree = bytes.Contains(b, []byte("GoFree"))

	var missing []string
	if !abi.GoJS {
		missing = append(missing, "gojs runtime 导入")
	}
	if !abi.SyscallJS {
		missing = append(missing, "syscall/js 导入")
	}
	if !abi.Entry {
		missing = append(missing, "run 导出")
	}
	if !abi.Memory {
		missing = append(missing, "内存导出")
	}
	if !abi.GoCall {
		missing = append(missing, "GoCall ABI 符号")
	}
	if !abi.GoFree {
		missing = append(missing, "GoFree ABI 符号")
	}
	if len(missing) > 0 {
		return abi, fmt.Errorf("不是 Go WASM 回桥：缺少 %s", strings.Join(missing, "、"))
	}
	return abi, nil
}

// WASMABIDetail 是 gate/package 共用的一行结构摘要。
func WASMABIDetail(abi WasmABI) string {
	return fmt.Sprintf("%d 字节，%d 个导入，导出 %s",
		abi.Size, len(abi.Imports), strings.Join(abi.Exports, "/"))
}
