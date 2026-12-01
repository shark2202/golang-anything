package gotarget

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"golang-anything/internal/pin"
	"golang-anything/internal/proc"
)

// buildProbeWasm 构建一个最小的 Go WASM 回桥：syscall/js 注册 GoCall/
// GoFree 后阻塞。它不依赖本仓库的 codegen，专门用来验收结构检查。
func buildProbeWasm(t *testing.T) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module wasmprobe\n\ngo 1.22\n"), 0o644))
	source := `package main

import "syscall/js"

func main() {
	js.Global().Set("GoCall", js.FuncOf(func(this js.Value, args []js.Value) any {
		return "{}"
	}))
	js.Global().Set("GoFree", js.FuncOf(func(this js.Value, args []js.Value) any {
		return nil
	}))
	select {}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0o644))
	wasm := filepath.Join(dir, "probe.wasm")
	cmd := exec.Command(goBin, "build", "-o", wasm, ".")
	cmd.Dir = dir
	cmd.Env = pin.Set(os.Environ(), "GOOS", "js")
	cmd.Env = pin.Set(cmd.Env, "GOARCH", "wasm")
	cmd.Env = pin.Set(cmd.Env, "CGO_ENABLED", "0")
	cmd.Env = pin.Set(cmd.Env, "GOWORK", "off")
	output, err := proc.Run(cmd, 3*time.Minute)
	require.NoErrorf(t, err, "go build GOOS=js GOARCH=wasm: %s", output)
	require.FileExists(t, wasm)
	return wasm
}

// TestVerifyWasmABIRejectsNonBridge 说明结构检查不只确认“是合法 WASM”：
// 空模块和垃圾字节都必须被拒绝。
func TestVerifyWasmABIRejectsNonBridge(t *testing.T) {
	_, err := VerifyWasmABIBytes([]byte("\x00asm\x01\x00\x00\x00"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "不是 Go WASM 回桥")

	_, err = VerifyWasmABIBytes([]byte("not wasm"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "无法加载")
}

// TestVerifyWasmABIGoBridge 用真实的 Go WASM 产物验收 wazero 结构检查，
// 并与 Node 的原生 WebAssembly 加载器做差分：同一份字节两边都接受，截断后
// 两边都拒绝。
func TestVerifyWasmABIGoBridge(t *testing.T) {
	wasm := buildProbeWasm(t)
	abi, err := VerifyWasmABI(wasm)
	require.NoError(t, err)

	// 只比较与机器和 Go 版本无关的 ABI 判定。
	structural := abi
	structural.Size = 0
	structural.Imports = nil
	structural.Exports = nil
	want := WasmABI{
		GoJS: true, SyscallJS: true, Entry: true, Memory: true,
		GoCall: true, GoFree: true,
	}
	if diff := cmp.Diff(want, structural); diff != "" {
		t.Fatalf("WASM 结构摘要不同 (-want +got):\n%s", diff)
	}
	require.Contains(t, abi.Exports, "run")
	require.NotEmpty(t, abi.Imports)

	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("no node; structural check only")
		return
	}
	script := filepath.Join(t.TempDir(), "load.mjs")
	require.NoError(t, os.WriteFile(script, []byte(`import fs from 'node:fs';
const bytes = fs.readFileSync(process.argv[2]);
try {
  new WebAssembly.Module(bytes);
  console.log('ok');
} catch (e) {
  console.log('reject: ' + e.message);
  process.exit(1);
}
`), 0o644))

	runNode := func(path string) (string, error) {
		cmd := exec.Command(node, script, path)
		return proc.Run(cmd, time.Minute)
	}
	output, err := runNode(wasm)
	require.NoErrorf(t, err, "Node 拒绝了 wazero 接受的模块：%s", output)
	require.Contains(t, output, "ok")

	// 截断文件：Node 的 WebAssembly.Module 和 wazero 都必须拒绝。
	raw, err := os.ReadFile(wasm)
	require.NoError(t, err)
	broken := filepath.Join(t.TempDir(), "broken.wasm")
	require.NoError(t, os.WriteFile(broken, raw[:len(raw)/2], 0o644))
	_, wazeroErr := VerifyWasmABI(broken)
	require.Error(t, wazeroErr)
	nodeOutput, nodeErr := runNode(broken)
	require.Error(t, nodeErr)
	require.Contains(t, nodeOutput, "reject")
}
