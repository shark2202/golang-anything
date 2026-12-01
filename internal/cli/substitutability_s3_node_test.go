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

// ffiNodeModules 返回带 ffi-napi/ref-napi 的 node_modules；没有就跳过。
func ffiNodeModules(t *testing.T) string {
	t.Helper()
	modules := os.Getenv("GOLANG_ANYTHING_FFI_NODE_MODULES")
	if modules == "" {
		home, _ := os.UserHomeDir()
		modules = filepath.Join(home, ".golang-anything", "ffi", "node_modules")
	}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(modules, name, "package.json"))
		return err == nil
	}
	if !has("ffi-napi") && !has(filepath.Join("@2060.io", "ffi-napi")) {
		t.Skip("no ffi-napi (set GOLANG_ANYTHING_FFI_NODE_MODULES)")
	}
	if !has("ref-napi") && !has(filepath.Join("@2060.io", "ref-napi")) {
		t.Skip("no ref-napi (set GOLANG_ANYTHING_FFI_NODE_MODULES)")
	}
	return modules
}

// nodeS3Port 从 sub2/ts 构建 c-shared 端口，供 S3 的 Node 测试使用。
func nodeS3Port(t *testing.T) (repo, port, modules string) {
	t.Helper()
	requireCShared(t)
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	modules = ffiNodeModules(t)
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub2/ts", repo)
	port = filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "textkit/num.ts", "--kind", "c-shared", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "build", port, "--kind", "c-shared"); code != 0 {
		t.Fatalf("build 退出码 = %d", code)
	}
	return repo, port, modules
}

func nodeRun(t *testing.T, node, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(node, append([]string{"--experimental-strip-types", "--no-warnings"}, args...)...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return string(out), exit.ExitCode()
		}
		t.Fatalf("node %v：%v\n%s", args, err, out)
	}
	return string(out), 0
}

const nodeBaselineClient = `import { add, concat, utf16Length, sumList, divide, failIfNegative } from './textkit/num.ts';
const values = [add(2, 3), concat('héllo, ', '世界😀'), utf16Length('a😀b'), sumList([1, -2, 3]), divide(1, 0), divide(0, 0)];
let error = null;
try { failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error}));
`

const nodeShadowClient = `import { pathToFileURL } from 'node:url';
const mod = await import(pathToFileURL(process.argv[2]).href);
const records = [];
mod.onMismatch((r) => records.push(r));
const values = [mod.add(2, 3), mod.concat('héllo, ', '世界😀'), mod.utf16Length('a😀b'), mod.sumList([1, -2, 3]), mod.divide(1, 0), mod.divide(0, 0)];
let error = null;
try { mod.failIfNegative(-1); } catch (e) { error = e.constructor.name + ': ' + e.message; }
console.log(JSON.stringify({values, error, calls: mod.stats.calls, mismatches: mod.stats.mismatches, records}));
`

func TestSubstitutabilityS3NodeEnableDisable(t *testing.T) {
	repo, port, modules := nodeS3Port(t)
	node := "node"
	app := filepath.Join(repo, "app.mjs")
	num := filepath.Join(repo, "textkit", "num.ts")
	appBefore, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	numBefore := sha256File(t, num)
	baselineEnv := cleanNodeEnv("NODE_NO_WARNINGS=1")
	baseline, code := nodeRun(t, node, repo, baselineEnv, "app.mjs")
	if code != 0 {
		t.Fatalf("原实现退出码 = %d：\n%s", code, baseline)
	}

	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("enable 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || !enabled {
		t.Fatalf("IsEnabled = %v, %v", enabled, err)
	}
	if appAfter, err := os.ReadFile(app); err != nil || !bytes.Equal(appBefore, appAfter) {
		t.Fatalf("调用点 app.mjs 被修改：%v", err)
	}
	enabledText, err := os.ReadFile(num)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(enabledText, []byte(">>> golang-anything: num is on.")) {
		t.Fatalf("num.ts 没有 enable 块：\n%s", enabledText)
	}

	goEnv := cleanNodeEnv("NODE_NO_WARNINGS=1", "NODE_PATH="+modules)
	bridged, code := nodeRun(t, node, repo, goEnv, "app.mjs")
	if code != 0 || bridged != baseline {
		t.Fatalf("enable 后输出不同（code=%d）：\n原实现：\n%s\nGo：\n%s", code, baseline, bridged)
	}

	bad, code := nodeRun(t, node, repo, cleanNodeEnv("NODE_NO_WARNINGS=1", "NODE_PATH="+modules,
		"GOLANG_ANYTHING_MODE=new", "GOLANG_ANYTHING_LIB="+filepath.Join(t.TempDir(), "missing.dylib")), "app.mjs")
	if code == 0 {
		t.Fatalf("坏库 + mode=new 仍然成功，说明没有走 Go：\n%s", bad)
	}

	switched, code := nodeRun(t, node, repo, cleanNodeEnv("NODE_NO_WARNINGS=1",
		switchunit.SwitchName(m)+"=original",
		"GOLANG_ANYTHING_LIB="+filepath.Join(t.TempDir(), "missing.dylib")), "app.mjs")
	if code != 0 || switched != baseline {
		t.Fatalf("kill switch 未回到原实现（code=%d）：\n%s", code, switched)
	}

	first := append([]byte(nil), enabledText...)
	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("第二次 enable 退出码 = %d", code)
	}
	if again, err := os.ReadFile(num); err != nil || !bytes.Equal(first, again) {
		t.Fatalf("重复 enable 叠加了第二个块：%v", err)
	}

	if code := run(t, "disable", port); code != 0 {
		t.Fatalf("disable 退出码 = %d", code)
	}
	if restored := sha256File(t, num); restored != numBefore {
		t.Fatalf("disable 后 num.ts SHA-256 = %s，enable 前 = %s", restored, numBefore)
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || enabled {
		t.Fatalf("disable 后 IsEnabled = %v, %v", enabled, err)
	}
	off, code := nodeRun(t, node, repo, baselineEnv, "app.mjs")
	if code != 0 || off != baseline {
		t.Fatalf("disable 后输出不同（code=%d）：\n%s", code, off)
	}
}

func TestSubstitutabilityS3NodeUnitShadow(t *testing.T) {
	repo, port, modules := nodeS3Port(t)
	node := "node"
	work := t.TempDir()
	shadow := filepath.Join(work, "num_shadow.mjs")
	if code := run(t, "shadow", port, "--out", shadow); code != 0 {
		t.Fatalf("shadow 退出码 = %d", code)
	}

	baselineScript := filepath.Join(repo, "baseline_client.mjs")
	if err := os.WriteFile(baselineScript, []byte(nodeBaselineClient), 0o644); err != nil {
		t.Fatal(err)
	}
	baselineOut, code := nodeRun(t, node, repo, cleanNodeEnv("NODE_NO_WARNINGS=1"), baselineScript)
	if code != 0 {
		t.Fatalf("baseline 退出码 = %d：\n%s", code, baselineOut)
	}
	var baseline struct {
		Values []any  `json:"values"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(baselineOut)), &baseline); err != nil {
		t.Fatalf("解析 baseline：%v\n%s", err, baselineOut)
	}

	client := filepath.Join(work, "client.mjs")
	if err := os.WriteFile(client, []byte(nodeShadowClient), 0o644); err != nil {
		t.Fatal(err)
	}
	runShadow := func(extra ...string) (map[string]any, string) {
		t.Helper()
		out, code := nodeRun(t, node, work, cleanNodeEnv(extra...), client, shadow)
		if code != 0 {
			t.Fatalf("shadow 客户端退出码 = %d：\n%s", code, out)
		}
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

	real, _ := runShadow("NODE_NO_WARNINGS=1", "NODE_PATH="+modules)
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
		t.Fatalf("正确的 Go 端口出现差异：%+v", real["records"])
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
	for _, forbidden := range []string{"GO-DIVERGED", "Hello, World!", "héllo, 世界😀", "a😀b"} {
		if bytes.Contains(records, []byte(forbidden)) || strings.Contains(out, "GO-DIVERGED") {
			t.Fatalf("差异记录泄漏了值 %q：\n%s", forbidden, records)
		}
	}
	for _, record := range diverged["records"].([]any) {
		item := record.(map[string]any)
		for _, key := range []string{"fn", "args", "expected", "actual", "diff"} {
			if _, ok := item[key]; !ok {
				t.Fatalf("差异记录缺少 %s：%+v", key, item)
			}
		}
	}

	killed, _ := runShadow("NODE_NO_WARNINGS=1", switchNameFor(t, port)+"=original",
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

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// switchNameFor 读取端口 manifest 并返回单元的 kill switch 变量名。
func switchNameFor(t *testing.T, port string) string {
	t.Helper()
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	return switchunit.SwitchName(m)
}
