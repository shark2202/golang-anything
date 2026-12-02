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

// bridgeFeaturesPort 构建一个带 callbacks/async/generator 的端口，并录制
// 回调输入。host 为 "c-shared" 或 "wasm"。
func bridgeFeaturesPort(t *testing.T, fixture, unit, host string) (repo, port string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, fixture, repo)
	port = filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, unit, "--kind", host, "--out", port); code != 0 {
		t.Fatalf("bridge --kind %s 退出码 = %d", host, code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port, "--inputs", filepath.Join(repo, "inputs.jsonl")); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "build", port, "--kind", host); code != 0 {
		t.Fatalf("build --kind %s 退出码 = %d", host, code)
	}
	// 录制里必须有回调轨迹，否则 diff 只是碰巧通过。
	cases, err := os.ReadFile(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(cases, []byte(`"callbacks"`)) {
		t.Fatalf("cases.jsonl 没有回调轨迹：\n%s", cases)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, fn := range m.Functions {
		seen[fn.Name] = true
		if fn.Kept != "" {
			t.Fatalf("%s 被保留：%s", fn.Name, fn.Kept)
		}
	}
	wantFeatures := []string{"later", "count"}
	if strings.Contains(fixture, "python") {
		wantFeatures = append(wantFeatures, "apply_twice", "each")
	} else {
		wantFeatures = append(wantFeatures, "applyTwice", "each")
	}
	for _, name := range wantFeatures {
		if !seen[name] {
			t.Fatalf("manifest 缺少 %s：%+v", name, m.Functions)
		}
	}
	for _, fn := range m.Functions {
		if fn.Name == "later" && !fn.Async {
			t.Fatalf("later 没有标记 async：%+v", fn)
		}
		if fn.Name == "count" && !fn.Generator {
			t.Fatalf("count 没有标记 generator：%+v", fn)
		}
	}
	return repo, port
}

// TestBridgeFeaturesPython 验证 Python 调用点通过 ctypes 回桥使用回调、
// async/await 与生成器，且异常从 Go 回到调用方。
func TestBridgeFeaturesPython(t *testing.T) {
	python, ok := proc.FindPython()
	if !ok {
		t.Skip("no python3 or python")
	}
	requireCShared(t)
	repo, port := bridgeFeaturesPort(t, "../../testdata/bridge/python", "textkit/features.py", "c-shared")

	original := runPython(t, python, repo, filepath.Join(repo, "app.py"))
	bridged := runPython(t, python, filepath.Join(port, gotarget.WrapperDir)+string(os.PathListSeparator)+repo, filepath.Join(repo, "app.py"))
	if original != bridged {
		t.Fatalf("Python 调用点输出不同：\n原实现：\n%s\nGo 回桥：\n%s", original, bridged)
	}
	for _, want := range []string{"16", "42", "[0, 1, 4, 9, 16]", "ValueError: callback failed"} {
		if !strings.Contains(bridged, want) {
			t.Fatalf("输出缺少 %q：\n%s", want, bridged)
		}
	}
}

// TestBridgeFeaturesNode 用 ffi-napi 验证同一组行为。
func TestBridgeFeaturesNode(t *testing.T) {
	requireCShared(t)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	modules := ffiNodeModules(t)
	repo, port := bridgeFeaturesPort(t, "../../testdata/bridge/ts", "textkit/features.ts", "c-shared")
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(m))
	run := func(dir string, env []string) string {
		t.Helper()
		cmd := exec.Command(node, "--experimental-strip-types", "--no-warnings", "app.mjs")
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("node：%v\n%s", err, out)
		}
		return string(out)
	}
	original := run(repo, cleanNodeEnv())
	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "node", "textkit", "features.ts"), filepath.Join(wrapRepo, "textkit", "features.ts"))
	bridged := run(wrapRepo, cleanNodeEnv("NODE_PATH="+modules, "GOLANG_ANYTHING_LIB="+lib, "NODE_NO_WARNINGS=1"))
	if original != bridged {
		t.Fatalf("Node 调用点输出不同：\n原实现：\n%s\nGo 回桥：\n%s", original, bridged)
	}
	for _, want := range []string{"16", "42", "[0,1,4,9,16]", "RangeError: callback failed"} {
		if !strings.Contains(bridged, want) {
			t.Fatalf("输出缺少 %q：\n%s", want, bridged)
		}
	}
}

// TestBridgeFeaturesWasm 验证同一组行为走 Go WASM，不需要原生插件。
func TestBridgeFeaturesWasm(t *testing.T) {
	node := requireWasm(t)
	repo, port := bridgeFeaturesPort(t, "../../testdata/bridge/ts", "textkit/features.ts", "wasm")
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	env := cleanNodeEnv(
		"GOLANG_ANYTHING_WASM="+filepath.Join(port, gotarget.WasmName(m)),
		"GOLANG_ANYTHING_WASM_EXEC="+filepath.Join(port, gotarget.WasmExecFile),
		"NODE_NO_WARNINGS=1",
	)
	run := func(dir string) string {
		t.Helper()
		cmd := exec.Command(node, "--experimental-strip-types", "--no-warnings", "app.mjs")
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("node：%v\n%s", err, out)
		}
		return string(out)
	}
	original := run(repo)
	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "wasm", "textkit", "features.ts"), filepath.Join(wrapRepo, "textkit", "features.ts"))
	bridged := run(wrapRepo)
	if original != bridged {
		t.Fatalf("WASM 调用点输出不同：\n原实现：\n%s\nGo WASM：\n%s", original, bridged)
	}
	for _, want := range []string{"16", "42", "[0,1,4,9,16]", "RangeError: callback failed"} {
		if !strings.Contains(bridged, want) {
			t.Fatalf("输出缺少 %q：\n%s", want, bridged)
		}
	}
}

// TestBridgeFeaturesJava 验证 JNA 宿主：调用点、录制回放、CompletableFuture、
// Iterator 与 Function/Consumer 回调都与原实现一致。
func TestBridgeFeaturesJava(t *testing.T) {
	requireCShared(t)
	java, javac, ok := proc.FindJava()
	if !ok {
		t.Skip("no runnable JDK")
	}
	jna := findJNAJar()
	if jna == "" {
		t.Skip("no JNA jar (set GOLANG_ANYTHING_JNA)")
	}
	repo, port := bridgeFeaturesPort(t, "../../testdata/bridge/java", "demo/src/main/java/com/example/Features.java", "c-shared")
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(m))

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
		sources = append(sources, filepath.Join(port, ".golang-anything", "java", "RecordDriver.java"))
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
	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "java", "com", "example", "Features.java"), filepath.Join(wrapRepo, "demo/src/main/java/com/example/Features.java"))
	compile(wrapRepo, wrapClasses, true)

	env := hostEnv("GOLANG_ANYTHING_LIB=" + lib)
	javaArgs := []string{"-Dfile.encoding=UTF-8", "-XX:-UsePerfData"}
	original, _ := runHost(t, env, java, append(javaArgs, "-cp", origClasses, "com.example.App")...)
	bridged, _ := runHost(t, env, java, append(javaArgs, "-cp", wrapClasses+string(os.PathListSeparator)+jna, "com.example.App")...)
	if original != bridged {
		t.Fatalf("Java 调用点输出不同：\n原实现：\n%s\nJNA 回桥：\n%s", original, bridged)
	}
	for _, want := range []string{"16", "42", "[0, 1, 4, 9, 16]", "IllegalArgumentException: callback failed"} {
		if !strings.Contains(bridged, want) {
			t.Fatalf("输出缺少 %q：\n%s", want, bridged)
		}
	}

	cases := filepath.Join(port, "cases.jsonl")
	origReplay := filepath.Join(t.TempDir(), "orig.jsonl")
	goReplay := filepath.Join(t.TempDir(), "jna.jsonl")
	replay := func(classpath, out string) {
		t.Helper()
		runHost(t, env, java, append(javaArgs, "-cp", classpath, "RecordDriver", m.Module, cases, out)...)
	}
	replay(origClasses, origReplay)
	replay(wrapClasses+string(os.PathListSeparator)+jna, goReplay)
	origBytes, err := os.ReadFile(origReplay)
	if err != nil {
		t.Fatal(err)
	}
	goBytes, err := os.ReadFile(goReplay)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origBytes, goBytes) {
		t.Fatalf("JNA 回放不一致：\n原实现：\n%s\nGo：\n%s", origBytes, goBytes)
	}
}
