package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/switchunit"
)

// requireWasm 跳过没有 node 或没有 WASM 支持的机器；其余环境错误由测试本身
// 报告，不静默降级。
func requireWasm(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node; wasm bridge needs it")
	}
	// The fixture and record driver are TypeScript. Node strips types only
	// from 22.6 with --experimental-strip-types; skip an older runtime rather
	// than fail on the flag.
	probe := filepath.Join(t.TempDir(), "probe.ts")
	if err := os.WriteFile(probe, []byte("const x: number = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--experimental-strip-types", "--no-warnings", probe)
	if err := cmd.Run(); err != nil {
		t.Skip("node without --experimental-strip-types (needs Node 22.6+); wasm bridge needs it")
	}
	return node
}

// cleanNodeEnv 去掉继承的 GOLANG_ANYTHING_* 开关，避免宿主进程影响回放。
func cleanNodeEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOLANG_ANYTHING_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, extra...)
}

func runNodeAt(t *testing.T, node, dir string, env []string, args ...string) string {
	t.Helper()
	nodeArgs := []string{"--no-warnings"}
	for _, arg := range args {
		if strings.HasSuffix(arg, ".ts") || strings.HasSuffix(arg, ".mts") {
			nodeArgs = append([]string{"--experimental-strip-types"}, nodeArgs...)
			break
		}
	}
	cmd := exec.Command(node, append(nodeArgs, args...)...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node %s：%v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

// s5WasmPort 构建一个可用的 WASM 端口：bridge --kind wasm、实现 port.go、
// record、build --kind wasm。
func s5WasmPort(t *testing.T) (repo, port string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub5/ts", repo)
	port = filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "textkit/wasm.ts", "--kind", "wasm", "--out", port); code != 0 {
		t.Fatalf("bridge --kind wasm 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "build", port, "--kind", "wasm"); code != 0 {
		t.Fatalf("build --kind wasm 退出码 = %d", code)
	}
	return repo, port
}

// TestSubstitutabilityS5WasmHost 覆盖 WASM 的 SUB1/2/3：原调用点 app.mjs
// 不改，HTML 之外没有 FFI；original 与 wasm wrapper 的 stdout 和录制回放
// 逐字节一致。
func TestSubstitutabilityS5WasmHost(t *testing.T) {
	node := requireWasm(t)
	repo, port := s5WasmPort(t)
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(port, gotarget.WasmName(m))
	if _, err := os.Stat(wasm); err != nil {
		t.Fatalf("缺少 WASM 模块：%v", err)
	}
	if _, err := os.Stat(filepath.Join(port, gotarget.WasmExecFile)); err != nil {
		t.Fatalf("缺少 wasm_exec.cjs：%v", err)
	}

	wrap := filepath.Join(t.TempDir(), "wrap")
	copyTree(t, repo, wrap)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "wasm", "textkit", "wasm.ts"),
		filepath.Join(wrap, "textkit", "wasm.ts"))

	original := runNodeAt(t, node, repo, cleanNodeEnv(), "app.mjs")
	bridged := runNodeAt(t, node, wrap, cleanNodeEnv("GOLANG_ANYTHING_WASM="+wasm, "NODE_NO_WARNINGS=1"), "app.mjs")
	if original != bridged {
		t.Fatalf("调用点输出不同：\n原实现：\n%s\nWASM 回桥：\n%s", original, bridged)
	}
	if !strings.Contains(bridged, "RangeError: must not be negative") {
		t.Fatalf("错误映射没有到达调用点：\n%s", bridged)
	}

	driver := filepath.Join(port, ".golang-anything", "record_driver.mjs")
	cases := filepath.Join(port, "cases.jsonl")
	replay := func(root, out string, env []string) []byte {
		t.Helper()
		runNodeAt(t, node, root, env, driver, root, "textkit/wasm.ts", cases, out)
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	origBytes := replay(repo, filepath.Join(t.TempDir(), "orig.jsonl"), cleanNodeEnv())
	goBytes := replay(wrap, filepath.Join(t.TempDir(), "wasm.jsonl"),
		cleanNodeEnv("GOLANG_ANYTHING_WASM="+wasm, "NODE_NO_WARNINGS=1"))
	if !bytes.Equal(origBytes, goBytes) {
		t.Fatalf("WASM 回放不一致：\n原实现：\n%s\nWASM：\n%s", origBytes, goBytes)
	}
}

// TestSubstitutabilityS5WasmEnableDisable 覆盖 WASM 的 S3 等价路径：enable
// 在原单元写开关块并重绑顶层函数到 WASM 门面，调用点 app.mjs 不改；
// kill switch 和加载失败回退到原实现，GOLANG_ANYTHING_MODE=new 把加载
// 错误抛给调用方；disable 字节级恢复。
func TestSubstitutabilityS5WasmEnableDisable(t *testing.T) {
	node := requireWasm(t)
	repo, port := s5WasmPort(t)
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(port, gotarget.WasmName(m))
	app := filepath.Join(repo, "app.mjs")
	unit := filepath.Join(repo, "textkit", "wasm.ts")
	appBefore, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	unitBefore := sha256File(t, unit)
	baselineEnv := cleanNodeEnv("NODE_NO_WARNINGS=1")
	baseline := runNodeAt(t, node, repo, baselineEnv, "app.mjs")

	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("enable 退出码 = %d", code)
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || !enabled {
		t.Fatalf("IsEnabled = %v, %v", enabled, err)
	}
	if appAfter, err := os.ReadFile(app); err != nil || !bytes.Equal(appBefore, appAfter) {
		t.Fatalf("调用点 app.mjs 被修改：%v", err)
	}
	enabledText, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(enabledText, []byte(">>> golang-anything: wasm is on.")) {
		t.Fatalf("wasm.ts 没有 enable 块：\n%s", enabledText)
	}

	goEnv := cleanNodeEnv("NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_WASM="+wasm)
	bridged := runNodeAt(t, node, repo, goEnv, "app.mjs")
	if bridged != baseline {
		t.Fatalf("enable 后输出不同：\n原实现：\n%s\nWASM：\n%s", baseline, bridged)
	}

	missing := filepath.Join(t.TempDir(), "missing.wasm")
	badEnv := cleanNodeEnv("NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_MODE=new", "GOLANG_ANYTHING_WASM="+missing)
	if bad, code := nodeRun(t, node, repo, badEnv, "app.mjs"); code == 0 {
		t.Fatalf("坏 WASM + mode=new 仍然成功，说明没有走 Go：\n%s", bad)
	}

	killed := runNodeAt(t, node, repo, cleanNodeEnv("NODE_NO_WARNINGS=1",
		switchunit.SwitchName(m)+"=original", "GOLANG_ANYTHING_WASM="+missing), "app.mjs")
	if killed != baseline {
		t.Fatalf("kill switch 未回到原实现：\n%s", killed)
	}

	first := append([]byte(nil), enabledText...)
	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("第二次 enable 退出码 = %d", code)
	}
	if again, err := os.ReadFile(unit); err != nil || !bytes.Equal(first, again) {
		t.Fatalf("重复 enable 叠加了第二个块：%v", err)
	}

	if code := run(t, "disable", port); code != 0 {
		t.Fatalf("disable 退出码 = %d", code)
	}
	if restored := sha256File(t, unit); restored != unitBefore {
		t.Fatalf("disable 后 wasm.ts SHA-256 = %s，enable 前 = %s", restored, unitBefore)
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || enabled {
		t.Fatalf("disable 后 IsEnabled = %v, %v", enabled, err)
	}
	off := runNodeAt(t, node, repo, baselineEnv, "app.mjs")
	if off != baseline {
		t.Fatalf("disable 后输出不同：\n%s", off)
	}
}

// TestSubstitutabilityS5WasmUnitShadow 覆盖 WASM 的单元级 shadow：原实现
// 回答，WASM 只比较；真实 Go 无差异，分歧 native 记录形状而不泄漏值，
// kill switch 和 mode=new 与 c-shared 单元一致。
func TestSubstitutabilityS5WasmUnitShadow(t *testing.T) {
	node := requireWasm(t)
	repo, port := s5WasmPort(t)
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(port, gotarget.WasmName(m))
	work := t.TempDir()
	shadow := filepath.Join(work, "wasm_shadow.mjs")
	if code := run(t, "shadow", port, "--out", shadow); code != 0 {
		t.Fatalf("shadow 退出码 = %d", code)
	}

	baselineScript := filepath.Join(repo, "baseline_client.mjs")
	if err := os.WriteFile(baselineScript, []byte(wasmBaselineClient), 0o644); err != nil {
		t.Fatal(err)
	}
	baselineOut := runNodeAt(t, node, repo, cleanNodeEnv("NODE_NO_WARNINGS=1"), baselineScript)
	var baseline struct {
		Values []any  `json:"values"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(baselineOut)), &baseline); err != nil {
		t.Fatalf("解析 baseline：%v\n%s", err, baselineOut)
	}

	client := filepath.Join(work, "client.mjs")
	if err := os.WriteFile(client, []byte(wasmShadowClient), 0o644); err != nil {
		t.Fatal(err)
	}
	runShadow := func(extra ...string) (map[string]any, string) {
		t.Helper()
		out := runNodeAt(t, node, work, cleanNodeEnv(extra...), client, shadow)
		var res map[string]any
		line := strings.TrimSpace(out)
		if i := strings.LastIndexByte(line, '\n'); i >= 0 {
			line = line[i+1:]
		}
		if err := json.Unmarshal([]byte(line), &res); err != nil {
			t.Fatalf("解析 shadow 输出：%v\n%s", err, out)
		}
		return res, out
	}

	real, _ := runShadow("NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_WASM="+wasm)
	if !sameJSON(t, mustJSON(t, baseline.Values), real["values"]) {
		t.Fatalf("shadow 客户端没有收到原实现响应：%+v", real["values"])
	}
	if real["error"] != baseline.Error {
		t.Fatalf("shadow 错误映射不同：%v vs %s", real["error"], baseline.Error)
	}
	if real["calls"].(float64) == 0 {
		t.Fatal("shadow 没有比较 Go 实现（calls=0）")
	}
	if real["mismatches"].(float64) != 0 {
		t.Fatalf("正确的 WASM 端口出现差异：%+v", real["records"])
	}

	fake := filepath.Join(work, "fake_native.mjs")
	if err := os.WriteFile(fake, []byte(`export function add() { return "GO-DIVERGED-ADD"; }
export function concat() { return "GO-DIVERGED-CONCAT"; }
export function utf16Length() { return 999; }
export function sumList() { return 999; }
export function divide() { return -999; }
export function failIfNegative() { return "GO-DIVERGED-NEG"; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	diverged, out := runShadow("NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_SHADOW_NATIVE="+fake)
	if !sameJSON(t, mustJSON(t, baseline.Values), diverged["values"]) {
		t.Fatalf("分歧时客户端没有收到原实现响应：%+v", diverged["values"])
	}
	if diverged["mismatches"].(float64) == 0 {
		t.Fatal("分歧没有记录")
	}
	records, _ := json.Marshal(diverged["records"])
	for _, forbidden := range []string{"GO-DIVERGED", "héllo, 世界😀", "a😀b"} {
		if bytes.Contains(records, []byte(forbidden)) || strings.Contains(out, "GO-DIVERGED") {
			t.Fatalf("差异记录泄漏了值 %q：\n%s", forbidden, records)
		}
	}

	killed, _ := runShadow("NODE_NO_WARNINGS=1", switchunit.SwitchName(m)+"=original",
		"GOLANG_ANYTHING_SHADOW_NATIVE="+filepath.Join(work, "missing.mjs"))
	if killed["calls"].(float64) != 0 || killed["mismatches"].(float64) != 0 {
		t.Fatalf("kill switch 仍比较了 Go：%+v", killed)
	}
	if !sameJSON(t, mustJSON(t, baseline.Values), killed["values"]) {
		t.Fatalf("kill switch 输出不同：%+v", killed["values"])
	}

	newMode, _ := runShadow("NODE_NO_WARNINGS=1", "GOLANG_ANYTHING_MODE=new",
		"GOLANG_ANYTHING_SHADOW_NATIVE="+fake)
	if newMode["values"].([]any)[0] != "GO-DIVERGED-ADD" {
		t.Fatalf("mode=new 没有走 Go：%+v", newMode["values"])
	}
}

const wasmBaselineClient = `import { add, concat, utf16Length, sumList, divide, failIfNegative } from './textkit/wasm.ts';
const values = [add(2, 3), concat('héllo, ', '世界😀'), utf16Length('a😀b'), sumList([1, -2, 3]), divide(1, 0), divide(0, 0)];
let error = null;
try { failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error}));
`

const wasmShadowClient = `import { pathToFileURL } from 'node:url';
const mod = await import(pathToFileURL(process.argv[2]).href);
const records = [];
mod.onMismatch((r) => records.push(r));
const values = [mod.add(2, 3), mod.concat('héllo, ', '世界😀'), mod.utf16Length('a😀b'), mod.sumList([1, -2, 3]), mod.divide(1, 0), mod.divide(0, 0)];
let error = null;
try { mod.failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error, calls: mod.stats.calls, mismatches: mod.stats.mismatches, records}));
`

// TestSubstitutabilityS5WasmGate 覆盖 WASM 的 gate ABI/纯端口检查：wasm 检查
// 与 pure 通过；污染 port.go 后 pure 必须失败，而 wasm/ 的 syscall/js 仍被
// 允许。
func TestSubstitutabilityS5WasmGate(t *testing.T) {
	_, port := s5WasmPort(t)
	checks, err := gotarget.Gate(port)
	if err != nil {
		t.Fatal(err)
	}
	var wasmCheck, pure, unsafe *gotarget.Check
	for i := range checks {
		switch checks[i].Name {
		case "wasm":
			wasmCheck = &checks[i]
		case "pure":
			pure = &checks[i]
		case "unsafe":
			unsafe = &checks[i]
		}
	}
	if wasmCheck == nil || !wasmCheck.Passed {
		t.Fatalf("WASM gate 没有通过的 wasm 检查：%+v", checks)
	}
	if pure == nil || !pure.Passed {
		t.Fatalf("WASM gate 没有通过的 pure 检查：%+v", checks)
	}
	if unsafe == nil || !unsafe.Passed {
		t.Fatalf("WASM gate 的 unsafe 检查失败：%+v", checks)
	}
	portSrc, err := os.ReadFile(filepath.Join(port, "port.go"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(portSrc, []byte(`import "C"`)) || bytes.Contains(portSrc, []byte(`"unsafe"`)) {
		t.Fatalf("port.go 被回桥污染：\n%s", portSrc)
	}

	bad := filepath.Join(t.TempDir(), "bad-port")
	copyTree(t, port, bad)
	if err := os.WriteFile(filepath.Join(bad, "port.go"), append(portSrc, []byte("\nimport \"C\"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	checks, err = gotarget.Gate(bad)
	if err != nil {
		t.Fatal(err)
	}
	pure = nil
	for i := range checks {
		if checks[i].Name == "pure" {
			pure = &checks[i]
		}
	}
	if pure == nil || pure.Passed {
		t.Fatalf("污染 port.go 后 pure 仍通过：%+v", pure)
	}
}

// TestSubstitutabilityS5Package 覆盖 WASM 的安装回放：package 把 .wasm、
// wasm_exec.cjs 和 JS wrapper 装进显式项目，调用点不改；缺 WASM 和坏 WASM
// 都非零。
func TestSubstitutabilityS5Package(t *testing.T) {
	node := requireWasm(t)
	repo, port := s5WasmPort(t)
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	baseline := runNodeAt(t, node, repo, cleanNodeEnv(), "app.mjs")

	target := filepath.Join(t.TempDir(), "target")
	copyTree(t, repo, target)
	res, err := gotarget.Package(port, target, gotarget.PackageOptions{})
	if err != nil {
		t.Fatalf("package：%v", err)
	}
	if !res.Verified || res.ABI == "" || res.Replay == "" {
		t.Fatalf("package 没有验证 WASM ABI/回放：%+v", res)
	}
	for _, rel := range []string{gotarget.WasmName(m), gotarget.WasmExecFile, filepath.FromSlash(m.Unit)} {
		if _, err := os.Stat(filepath.Join(target, rel)); err != nil {
			t.Errorf("安装后缺少 %s：%v", rel, err)
		}
	}
	installed := runNodeAt(t, node, target, cleanNodeEnv(), "app.mjs")
	if installed != baseline {
		t.Fatalf("安装后调用点输出不同：\n原实现：\n%s\n安装后：\n%s", baseline, installed)
	}

	missing := filepath.Join(t.TempDir(), "missing-port")
	copyTree(t, port, missing)
	if err := os.Remove(filepath.Join(missing, gotarget.WasmName(m))); err != nil {
		t.Fatal(err)
	}
	if _, err := gotarget.Package(missing, target, gotarget.PackageOptions{}); err == nil ||
		!strings.Contains(err.Error(), "缺少") {
		t.Fatalf("缺少 WASM 仍成功或错误不明确：%v", err)
	}

	bad := filepath.Join(t.TempDir(), "bad-port")
	copyTree(t, port, bad)
	if err := os.WriteFile(filepath.Join(bad, gotarget.WasmName(m)), []byte("not wasm"), 0o644); err != nil {
		t.Fatal(err)
	}
	badTarget := filepath.Join(t.TempDir(), "bad-target")
	copyTree(t, repo, badTarget)
	if _, err := gotarget.Package(bad, badTarget, gotarget.PackageOptions{}); err == nil ||
		!strings.Contains(err.Error(), "ABI") {
		t.Fatalf("坏 WASM 仍成功或错误不明确：%v", err)
	}
}
