package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/gotarget"
	"golang-anything/internal/proc"
)

// S6：类实例、构造/方法/字段、自定义枚举、复杂容器与句柄生命周期。
// 每个宿主都运行未修改的调用点，并与原实现逐字节比较。

func buildClassPort(t *testing.T, fixture, unit, kind string) (repo, port string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, fixture, repo)
	port = filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, unit, "--kind", kind, "--out", port); code != 0 {
		t.Fatalf("bridge --kind %s 退出码 = %d", kind, code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "build", port, "--kind", kind); code != 0 {
		t.Fatalf("build --kind %s 退出码 = %d", kind, code)
	}
	return repo, port
}

func TestSubstitutabilityS6PythonClasses(t *testing.T) {
	python, ok := proc.FindPython()
	if !ok {
		t.Skip("no python3 or python")
	}
	requireCShared(t)
	repo, port := buildClassPort(t, "../../testdata/sub6/python", "wallet.py", "c-shared")

	app := filepath.Join(repo, "app.py")
	original := runPython(t, python, repo, app)
	bridged := runPython(t, python, filepath.Join(port, gotarget.WrapperDir)+string(os.PathListSeparator)+repo, app)
	if original != bridged {
		t.Fatalf("类调用点输出不同：\n原实现：\n%s\nGo 回桥：\n%s", original, bridged)
	}
	for _, want := range []string{"Currency.EUR True", "['alpha', 'beta']", "ValueError: insufficient funds"} {
		if !strings.Contains(bridged, want) {
			t.Fatalf("输出缺少 %q：\n%s", want, bridged)
		}
	}

	// 句柄生命周期：显式释放、释放后报错、finalizer 回收、同句柄并发串行化。
	script := filepath.Join(t.TempDir(), "lifecycle.py")
	if err := os.WriteFile(script, []byte(pythonClassLifecycle), 0o644); err != nil {
		t.Fatal(err)
	}
	out := strings.ReplaceAll(runPython(t, python, filepath.Join(port, gotarget.WrapperDir), script), "\r\n", "\n")
	if strings.TrimSpace(out) != pythonClassLifecycleWant {
		t.Fatalf("句柄生命周期：\n得到：\n%s\n期望：\n%s", out, pythonClassLifecycleWant)
	}
}

const pythonClassLifecycle = `import gc
import threading
import wallet
from wallet import Wallet


def stats():
    return wallet._ga_stats()["handles"]


base = stats()

w = Wallet("x", 5)
h = w._ga_handle
print("refs", wallet._ga_info(h)["refs"])
w.close()
try:
    w.balance
except ReferenceError:
    print("released True")
else:
    print("released False")
try:
    wallet._ga_info(h)
except ReferenceError:
    print("info_gone True")
else:
    print("info_gone False")
print("stats_back", stats() == base)


def churn():
    for _ in range(40):
        Wallet("t").deposit(1)


churn()
gc.collect()
print("finalized", stats() == base)

w = Wallet("t")
threads = [threading.Thread(target=lambda: [w.deposit(1) for _ in range(100)]) for _ in range(8)]
for thread in threads:
    thread.start()
for thread in threads:
    thread.join()
print("concurrent", w.balance)
w.close()
gc.collect()
print("done", stats() == base)
`

const pythonClassLifecycleWant = `refs 1
released True
info_gone True
stats_back True
finalized True
concurrent 800
done True`

func TestSubstitutabilityS6NodeWasmClasses(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	repo, port := buildClassPort(t, "../../testdata/sub6/ts", "textkit/wallet.ts", "wasm")
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(port, gotarget.WasmName(m))
	execPath := filepath.Join(port, gotarget.WasmExecFile)
	env := hostEnv("GOLANG_ANYTHING_WASM="+wasm, "GOLANG_ANYTHING_WASM_EXEC="+execPath, "NODE_NO_WARNINGS=1")
	nodeArgs := []string{"--experimental-strip-types", "--no-warnings"}
	runNode := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(node, append(nodeArgs, args...)...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("node %v：%v\n%s", args, err, out)
		}
		return string(out)
	}

	original := runNode(repo, "app.mjs")
	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "wasm", "textkit", "wallet.ts"), filepath.Join(wrapRepo, "textkit", "wallet.ts"))
	bridged := runNode(wrapRepo, "app.mjs")
	if original != bridged {
		t.Fatalf("WASM 类调用点输出不同：\n原实现：\n%s\nGo WASM：\n%s", original, bridged)
	}
	for _, want := range []string{"usd true", "eur true", "RangeError: insufficient funds"} {
		if !strings.Contains(bridged, want) {
			t.Fatalf("输出缺少 %q：\n%s", want, bridged)
		}
	}

	script := filepath.Join(wrapRepo, "lifecycle.mjs")
	if err := os.WriteFile(script, []byte(nodeClassLifecycle), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runNode(wrapRepo, "lifecycle.mjs")
	if strings.TrimSpace(out) != nodeClassLifecycleWant {
		t.Fatalf("WASM 句柄生命周期：\n得到：\n%s\n期望：\n%s", out, nodeClassLifecycleWant)
	}
}

const nodeClassLifecycle = `import { Wallet } from './textkit/wallet.ts';

const stats = () => JSON.parse(globalThis.GoCall('__ga_stats', '[]')).ok.handles;
const base = stats();
let released = false;
const w = new Wallet('x', 5);
w.dispose();
try {
  w.balance();
} catch (e) {
  released = e.constructor.name === 'ReferenceError';
}
console.log('released', released);
console.log('stats_back', stats() === base);
const held = Array.from({ length: 20 }, () => new Wallet('h'));
console.log('held', stats() - base === 20);
for (const item of held) item.dispose();
console.log('drained', stats() === base);
`

const nodeClassLifecycleWant = `released true
stats_back true
held true
drained true`

func TestSubstitutabilityS6NodeCSharedClasses(t *testing.T) {
	requireCShared(t)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	modules := os.Getenv("GOLANG_ANYTHING_FFI_NODE_MODULES")
	if modules == "" {
		home, _ := os.UserHomeDir()
		modules = filepath.Join(home, ".golang-anything", "ffi", "node_modules")
	}
	hasFFI := func(name string) bool {
		_, err := os.Stat(filepath.Join(modules, name, "package.json"))
		return err == nil
	}
	if !hasFFI("ffi-napi") && !hasFFI(filepath.Join("@2060.io", "ffi-napi")) {
		t.Skip("no ffi-napi (set GOLANG_ANYTHING_FFI_NODE_MODULES)")
	}

	repo, port := buildClassPort(t, "../../testdata/sub6/ts", "textkit/wallet.ts", "c-shared")
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(m))
	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "node", "textkit", "wallet.ts"), filepath.Join(wrapRepo, "textkit", "wallet.ts"))
	env := hostEnv("NODE_PATH="+modules, "GOLANG_ANYTHING_LIB="+lib, "NODE_NO_WARNINGS=1")
	nodeArgs := []string{"--experimental-strip-types", "--no-warnings"}
	runNode := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(node, append(nodeArgs, args...)...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("node %v：%v\n%s", args, err, out)
		}
		return string(out)
	}
	original := runNode(repo, "app.mjs")
	bridged := runNode(wrapRepo, "app.mjs")
	if original != bridged {
		t.Fatalf("ffi-napi 类调用点输出不同：\n原实现：\n%s\nGo：\n%s", original, bridged)
	}
}

func TestSubstitutabilityS6JavaClasses(t *testing.T) {
	requireCShared(t)
	java, javac, ok := proc.FindJava()
	if !ok {
		t.Skip("no runnable JDK")
	}
	jna := findJNAJar()
	if jna == "" {
		t.Skip("no JNA jar (set GOLANG_ANYTHING_JNA)")
	}
	repo, port := buildClassPort(t, "../../testdata/sub6/java", "demo/src/main/java/com/example/Wallet.java", "c-shared")
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(m))

	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	for _, name := range []string{"Wallet.java", "Currency.java"} {
		copyFile(t, filepath.Join(port, gotarget.WrapperDir, "java", "com", "example", name),
			filepath.Join(wrapRepo, "demo/src/main/java/com/example", name))
	}

	compile := func(root, classes string, withJNA bool) {
		t.Helper()
		if err := os.MkdirAll(classes, 0o755); err != nil {
			t.Fatal(err)
		}
		var sources []string
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if !info.IsDir() && strings.HasSuffix(path, ".java") {
				sources = append(sources, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"-encoding", "UTF-8", "-d", classes}
		if withJNA {
			args = append(args, "-cp", jna)
		}
		args = append(args, sources...)
		cmd := exec.Command(javac, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("javac：%v\n%s", err, out)
		}
	}
	origClasses := filepath.Join(t.TempDir(), "classes-orig")
	wrapClasses := filepath.Join(t.TempDir(), "classes-wrap")
	compile(repo, origClasses, false)
	compile(wrapRepo, wrapClasses, true)
	env := hostEnv("GOLANG_ANYTHING_LIB=" + lib)
	javaArgs := []string{"-Dfile.encoding=UTF-8", "-XX:-UsePerfData"}
	original, _ := runHost(t, env, java, append(javaArgs, "-cp", origClasses, "com.example.App")...)
	bridged, _ := runHost(t, env, java, append(javaArgs, "-cp", wrapClasses+string(os.PathListSeparator)+jna, "com.example.App")...)
	if original != bridged {
		t.Fatalf("Java 类调用点输出不同：\n原实现：\n%s\nJNA 回桥：\n%s", original, bridged)
	}
	if !bytes.Contains([]byte(bridged), []byte("IllegalArgumentException: insufficient funds")) {
		t.Fatalf("Java 错误映射没有到达调用点：\n%s", bridged)
	}
}
