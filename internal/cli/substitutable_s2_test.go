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

func requireCShared(t *testing.T) {
	t.Helper()
	cgo, err := exec.Command("go", "env", "CGO_ENABLED").Output()
	if err != nil || strings.TrimSpace(string(cgo)) != "1" {
		t.Skip("cgo not enabled; c-shared bridge needs it")
	}
	// CGO_ENABLED=1 does not prove a C compiler exists: on Windows Go defaults
	// to 1 but the build fails without gcc. Check the configured compiler too,
	// so a host without one skips instead of failing.
	cc, err := exec.Command("go", "env", "CC").Output()
	if err != nil {
		t.Skip("go env CC failed; c-shared bridge needs a C compiler")
	}
	compiler := strings.TrimSpace(string(cc))
	if compiler == "" {
		t.Skip("no C compiler configured; c-shared bridge needs one")
	}
	if _, err := exec.LookPath(compiler); err != nil {
		t.Skipf("C compiler %q not found; c-shared bridge needs one", compiler)
	}
}

func findJNAJar() string {
	if path := os.Getenv("GOLANG_ANYTHING_JNA"); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".m2", "repository", "net", "java", "dev", "jna", "jna", "*", "jna-*.jar"))
	best := ""
	for _, match := range matches {
		if strings.HasSuffix(match, "-sources.jar") {
			continue
		}
		if best == "" || filepath.Base(match) > filepath.Base(best) {
			best = match
		}
	}
	return best
}

func hostEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PYTHONPATH=") || strings.HasPrefix(kv, "GOLANG_ANYTHING_LIB=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, extra...)
}

func runHost(t *testing.T, env []string, name string, args ...string) (string, string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s：%v\n%s", name, strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String(), stderr.String()
}

// TestSubstitutabilityS2JavaHost builds the c-shared port, swaps the generated
// JNA wrapper in at the original class path, and requires the unchanged
// call-site app plus the recorded cases to match the original byte for byte.
func TestSubstitutabilityS2JavaHost(t *testing.T) {
	requireCShared(t)
	java, javac, ok := proc.FindJava()
	if !ok {
		t.Skip("no runnable JDK")
	}
	jna := findJNAJar()
	if jna == "" {
		t.Skip("no JNA jar (set GOLANG_ANYTHING_JNA)")
	}

	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub2/java", repo)
	port := filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "demo/src/main/java/com/example/Numbers.java", "--kind", "c-shared", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "build", port, "--kind", "c-shared"); code != 0 {
		t.Fatalf("build 退出码 = %d", code)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(m))

	wrapper := filepath.Join(port, gotarget.WrapperDir, "java", "com", "example", "Numbers.java")
	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, wrapper, filepath.Join(wrapRepo, "demo/src/main/java/com/example/Numbers.java"))
	driver := filepath.Join(port, ".golang-anything", "java", "RecordDriver.java")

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
		sources = append(sources, driver)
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
		t.Fatalf("调用点输出不同：\n原实现：\n%s\nJNA 回桥：\n%s", original, bridged)
	}
	if !strings.Contains(bridged, "ArithmeticException: / by zero") {
		t.Fatalf("错误映射没有到达调用点：\n%s", bridged)
	}

	cases := filepath.Join(port, "cases.jsonl")
	origReplay := filepath.Join(t.TempDir(), "orig.jsonl")
	goReplay := filepath.Join(t.TempDir(), "jna.jsonl")
	replay := func(classes, classpath, out string) {
		t.Helper()
		runHost(t, env, java, append(javaArgs, "-cp", classpath, "RecordDriver", m.Module, cases, out)...)
	}
	replay(origClasses, origClasses, origReplay)
	replay(wrapClasses, wrapClasses+string(os.PathListSeparator)+jna, goReplay)
	origBytes, _ := os.ReadFile(origReplay)
	goBytes, _ := os.ReadFile(goReplay)
	if !bytes.Equal(origBytes, goBytes) {
		t.Fatalf("JNA 回放不一致：\n原实现：\n%s\nGo：\n%s", origBytes, goBytes)
	}
}

// TestSubstitutabilityS2NodeHost does the same through ffi-napi. The ffi
// module tree comes from GOLANG_ANYTHING_FFI_NODE_MODULES because ffi-napi is
// a native addon that the test must not install behind the user's back.
func TestSubstitutabilityS2NodeHost(t *testing.T) {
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

	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub2/ts", repo)
	port := filepath.Join(t.TempDir(), "port")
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
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, gotarget.SharedLibName(m))

	wrapRepo := filepath.Join(t.TempDir(), "wrap-repo")
	copyTree(t, repo, wrapRepo)
	copyFile(t, filepath.Join(port, gotarget.WrapperDir, "node", "textkit", "num.ts"),
		filepath.Join(wrapRepo, "textkit/num.ts"))
	env := hostEnv("NODE_PATH="+modules, "GOLANG_ANYTHING_LIB="+lib, "NODE_NO_WARNINGS=1")
	nodeArgs := []string{"--experimental-strip-types", "--no-warnings"}
	runNode := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(node, append(nodeArgs, args...)...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			var stderr string
			if ee, ok := err.(*exec.ExitError); ok {
				stderr = string(ee.Stderr)
			}
			t.Fatalf("node %v：%v\n%s", args, err, stderr)
		}
		return string(out)
	}

	original := runNode(repo, "app.mjs")
	bridged := runNode(wrapRepo, "app.mjs")
	if original != bridged {
		t.Fatalf("调用点输出不同：\n原实现：\n%s\nffi-napi 回桥：\n%s", original, bridged)
	}
	if !strings.Contains(bridged, "RangeError: must not be negative") {
		t.Fatalf("错误映射没有到达调用点：\n%s", bridged)
	}

	driver := filepath.Join(port, ".golang-anything", "record_driver.mjs")
	cases := filepath.Join(port, "cases.jsonl")
	replay := func(root, out string) []byte {
		t.Helper()
		runNode(root, driver, root, "textkit/num.ts", cases, out)
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	origBytes := replay(repo, filepath.Join(t.TempDir(), "orig.jsonl"))
	goBytes := replay(wrapRepo, filepath.Join(t.TempDir(), "go.jsonl"))
	if !bytes.Equal(origBytes, goBytes) {
		t.Fatalf("ffi-napi 回放不一致：\n原实现：\n%s\nGo：\n%s", origBytes, goBytes)
	}
}
