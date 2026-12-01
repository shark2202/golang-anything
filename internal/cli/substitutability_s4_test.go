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

// s4PythonPort 复用 S3 的 Python c-shared 端口；失败时跳过缺少的运行时。
func s4PythonPort(t *testing.T) (repo, port string) {
	t.Helper()
	return s3Port(t)
}

// TestSubstitutabilityS4PackagePython 覆盖 SUB7 的 Python 宿主：package 把
// 库和 wrapper 装进显式项目，安装后调用点 app.py 不改且输出一致；缺库和
// 坏 ABI 必须非零。
func TestSubstitutabilityS4PackagePython(t *testing.T) {
	repo, port := s4PythonPort(t)
	target := filepath.Join(t.TempDir(), "target")
	copyTree(t, repo, target)
	before, err := os.ReadFile(filepath.Join(target, "app.py"))
	if err != nil {
		t.Fatal(err)
	}
	baseline, code := runPythonWith(t, filepath.Join(repo, "app.py"), repo, nil)
	if code != 0 {
		t.Fatalf("原实现退出码 = %d：\n%s", code, baseline)
	}

	res, err := gotarget.Package(port, target, gotarget.PackageOptions{})
	if err != nil {
		t.Fatalf("package：%v", err)
	}
	if !res.Verified || res.ABI == "" || res.Replay == "" {
		t.Fatalf("package 没有验证 ABI/回放：%+v", res)
	}
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{gotarget.SharedLibName(m), filepath.FromSlash(m.Unit)} {
		if _, err := os.Stat(filepath.Join(target, rel)); err != nil {
			t.Errorf("安装后缺少 %s：%v", rel, err)
		}
	}
	after, err := os.ReadFile(filepath.Join(target, "app.py"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("package 修改了调用点 app.py")
	}
	bridged, code := runPythonWith(t, filepath.Join(target, "app.py"), target, nil)
	if code != 0 || bridged != baseline {
		t.Fatalf("安装后调用点输出不同（code=%d）：\n原实现：\n%s\n安装后：\n%s", code, baseline, bridged)
	}

	// 缺少共享库：在改动任何文件之前非零退出。
	missingPort := filepath.Join(t.TempDir(), "missing-port")
	copyTree(t, port, missingPort)
	if err := os.Remove(filepath.Join(missingPort, gotarget.SharedLibName(m))); err != nil {
		t.Fatal(err)
	}
	if _, err := gotarget.Package(missingPort, target, gotarget.PackageOptions{}); err == nil ||
		!strings.Contains(err.Error(), "缺少共享库") {
		t.Fatalf("缺少共享库仍成功或错误不明确：%v", err)
	}

	// 坏 ABI：探针加载失败必须非零，且不能报告 verified。
	badPort := filepath.Join(t.TempDir(), "bad-port")
	copyTree(t, port, badPort)
	if err := os.WriteFile(filepath.Join(badPort, gotarget.SharedLibName(m)), []byte("not a shared library"), 0o644); err != nil {
		t.Fatal(err)
	}
	badTarget := filepath.Join(t.TempDir(), "bad-target")
	copyTree(t, repo, badTarget)
	if _, err := gotarget.Package(badPort, badTarget, gotarget.PackageOptions{}); err == nil ||
		!strings.Contains(err.Error(), "ABI") {
		t.Fatalf("坏 ABI 仍成功或错误不明确：%v", err)
	}
}

// TestSubstitutabilityS4PurePortGate 覆盖 SUB8：c-shared 端口的 cabi/ 允许
// cgo，但 port.go 仍必须没有 cgo/unsafe；一旦污染 port.go，gate 的 pure
// 检查必须失败。
func TestSubstitutabilityS4PurePortGate(t *testing.T) {
	_, port := s4PythonPort(t)
	checks, err := gotarget.Gate(port)
	if err != nil {
		t.Fatal(err)
	}
	var pure, unsafe *gotarget.Check
	for i := range checks {
		switch checks[i].Name {
		case "pure":
			pure = &checks[i]
		case "unsafe":
			unsafe = &checks[i]
		}
	}
	if pure == nil || !pure.Passed {
		t.Fatalf("c-shared gate 没有通过的 pure 检查：%+v", checks)
	}
	if unsafe == nil || !unsafe.Passed {
		t.Fatalf("c-shared gate 的 unsafe 检查失败：%+v", checks)
	}
	portSrc, err := os.ReadFile(filepath.Join(port, "port.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`import "C"`, `"unsafe"`, "//go:linkname"} {
		if bytes.Contains(portSrc, []byte(forbidden)) {
			t.Fatalf("port.go 含 %s：\n%s", forbidden, portSrc)
		}
	}
	bridge, err := os.ReadFile(filepath.Join(port, gotarget.BridgeDir, "cabi.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(bridge, []byte(`import "C"`)) {
		t.Fatal("cabi/cabi.go 不是 c-shared 回桥")
	}

	// 把 cgo 写进 port.go 后，pure 检查必须失败。
	badPort := filepath.Join(t.TempDir(), "bad-port")
	copyTree(t, port, badPort)
	if err := os.WriteFile(filepath.Join(badPort, "port.go"),
		append(portSrc, []byte("\nimport \"C\"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	badChecks, err := gotarget.Gate(badPort)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range badChecks {
		if check.Name == "pure" {
			if check.Passed {
				t.Fatalf("port.go 污染后 pure 仍通过：%+v", check)
			}
			return
		}
	}
	t.Fatalf("gate 没有 pure 检查：%+v", badChecks)
}

// TestSubstitutabilityS4PackageJava 覆盖 SUB7 的 Java JNA 宿主。
func TestSubstitutabilityS4PackageJava(t *testing.T) {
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

	compileRun := func(root, classes string) string {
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
		cmd := exec.Command(javac, append([]string{"-encoding", "UTF-8", "-cp", jna, "-d", classes}, sources...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("javac：%v\n%s", err, out)
		}
		cmd = exec.Command(java, "-Dfile.encoding=UTF-8", "-XX:-UsePerfData",
			"-cp", classes+string(os.PathListSeparator)+jna, "com.example.App")
		cmd.Env = append(hostEnv("GOLANG_ANYTHING_LIB="+filepath.Join(root, gotarget.SharedLibName(m))), "CI=1")
		out, err := cmd.Output()
		if err != nil {
			ee, _ := err.(*exec.ExitError)
			msg := ""
			if ee != nil {
				msg = string(ee.Stderr)
			}
			t.Fatalf("java App：%v\n%s", err, msg)
		}
		return string(out)
	}
	baseline := compileRun(repo, filepath.Join(t.TempDir(), "classes-orig"))
	target := filepath.Join(t.TempDir(), "target")
	copyTree(t, repo, target)
	res, err := gotarget.Package(port, target, gotarget.PackageOptions{Java: java, Javac: javac, JNA: jna})
	if err != nil {
		t.Fatalf("package：%v", err)
	}
	if !res.Verified {
		t.Fatalf("package 没有验证：%+v", res)
	}
	bridged := compileRun(target, filepath.Join(t.TempDir(), "classes-target"))
	if bridged != baseline {
		t.Fatalf("安装后 Java 调用点输出不同：\n原实现：\n%s\n安装后：\n%s", baseline, bridged)
	}
}

// TestSubstitutabilityS4PackageNode 覆盖 SUB7 的 Node ffi-napi 宿主。
func TestSubstitutabilityS4PackageNode(t *testing.T) {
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
	nodeArgs := []string{"--experimental-strip-types", "--no-warnings"}
	runApp := func(root string) string {
		t.Helper()
		cmd := exec.Command(node, append(nodeArgs, "app.mjs")...)
		cmd.Dir = root
		cmd.Env = append(hostEnv("NODE_PATH="+modules, "NODE_NO_WARNINGS=1",
			"GOLANG_ANYTHING_LIB="+filepath.Join(root, gotarget.SharedLibName(m))), "CI=1")
		out, err := cmd.Output()
		if err != nil {
			ee, _ := err.(*exec.ExitError)
			msg := ""
			if ee != nil {
				msg = string(ee.Stderr)
			}
			t.Fatalf("node app：%v\n%s", err, msg)
		}
		return string(out)
	}
	baseline := runApp(repo)
	target := filepath.Join(t.TempDir(), "target")
	copyTree(t, repo, target)
	res, err := gotarget.Package(port, target, gotarget.PackageOptions{Node: node, NodeModules: modules})
	if err != nil {
		t.Fatalf("package：%v", err)
	}
	if !res.Verified {
		t.Fatalf("package 没有验证：%+v", res)
	}
	bridged := runApp(target)
	if bridged != baseline {
		t.Fatalf("安装后 Node 调用点输出不同：\n原实现：\n%s\n安装后：\n%s", baseline, bridged)
	}
}
