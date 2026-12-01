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
	"golang-anything/internal/switchunit"
)

// javaS3Port 从 sub2/java 构建 c-shared 端口。
func javaS3Port(t *testing.T) (repo, port, java, javac, jna string) {
	t.Helper()
	requireCShared(t)
	var ok bool
	java, javac, ok = proc.FindJava()
	if !ok {
		t.Skip("no runnable JDK")
	}
	jna = findJNAJar()
	if jna == "" {
		t.Skip("no JNA jar (set GOLANG_ANYTHING_JNA)")
	}
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub2/java", repo)
	port = filepath.Join(t.TempDir(), "port")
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
	return repo, port, java, javac, jna
}

func javaSources(t *testing.T, roots ...string) []string {
	t.Helper()
	var sources []string
	for _, root := range roots {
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
	}
	return sources
}

func javacRun(t *testing.T, javac, jna, classes string, sources []string) {
	t.Helper()
	if err := os.MkdirAll(classes, 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"-encoding", "UTF-8", "-d", classes}
	if jna != "" {
		args = append(args, "-cp", jna)
	}
	cmd := exec.Command(javac, append(args, sources...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("javac：%v\n%s", err, out)
	}
}

func javaRun(t *testing.T, java, jna, classes, main string, env []string) (string, int) {
	t.Helper()
	cp := classes
	if jna != "" {
		cp += string(os.PathListSeparator) + jna
	}
	cmd := exec.Command(java, "-Dfile.encoding=UTF-8", "-XX:-UsePerfData", "-cp", cp, main)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return stdout.String() + stderr.String(), exit.ExitCode()
		}
		t.Fatalf("java %s：%v\n%s", main, err, stderr.String())
	}
	return stdout.String(), 0
}

func TestSubstitutabilityS3JavaEnableDisable(t *testing.T) {
	repo, port, java, javac, jna := javaS3Port(t)
	app := filepath.Join(repo, "demo/src/main/java/com/example/App.java")
	numbers := filepath.Join(repo, "demo/src/main/java/com/example/Numbers.java")
	appBefore, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	numbersBefore := sha256File(t, numbers)
	baselineEnv := hostEnv()
	baselineClasses := filepath.Join(t.TempDir(), "classes-orig")
	javacRun(t, javac, "", baselineClasses, javaSources(t, repo))
	baseline, code := javaRun(t, java, "", baselineClasses, "com.example.App", baselineEnv)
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
		t.Fatalf("调用点 App.java 被修改：%v", err)
	}
	enabledText, err := os.ReadFile(numbers)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(enabledText, []byte(">>> golang-anything: numbers (method add) is on.")) {
		t.Fatalf("Numbers.java 没有方法守卫：\n%s", enabledText)
	}
	helper := filepath.Join(filepath.Dir(numbers), "GolangAnythingNumbers.java")
	if _, err := os.Stat(helper); err != nil {
		t.Fatalf("缺少 JNA helper：%v", err)
	}
	lib := filepath.Join(repo, gotarget.SharedLibName(m))
	if _, err := os.Stat(lib); err != nil {
		t.Fatalf("enable 没有把共享库复制进项目根：%v", err)
	}

	enabledClasses := filepath.Join(repo, ".ga-classes")
	javacRun(t, javac, jna, enabledClasses, javaSources(t, repo))
	bridged, code := javaRun(t, java, jna, enabledClasses, "com.example.App", baselineEnv)
	if code != 0 || bridged != baseline {
		t.Fatalf("enable 后输出不同（code=%d）：\n原实现：\n%s\nGo：\n%s", code, baseline, bridged)
	}

	bad, code := javaRun(t, java, jna, enabledClasses, "com.example.App", hostEnv(
		"GOLANG_ANYTHING_MODE=new",
		"GOLANG_ANYTHING_LIB="+filepath.Join(t.TempDir(), "missing.dylib")))
	if code == 0 {
		t.Fatalf("坏库 + mode=new 仍然成功，说明没有走 Go：\n%s", bad)
	}

	switched, code := javaRun(t, java, jna, enabledClasses, "com.example.App", hostEnv(
		switchunit.SwitchName(m)+"=original",
		"GOLANG_ANYTHING_LIB="+filepath.Join(t.TempDir(), "missing.dylib")))
	if code != 0 || switched != baseline {
		t.Fatalf("kill switch 未回到原实现（code=%d）：\n%s", code, switched)
	}

	first := append([]byte(nil), enabledText...)
	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("第二次 enable 退出码 = %d", code)
	}
	if again, err := os.ReadFile(numbers); err != nil || !bytes.Equal(first, again) {
		t.Fatalf("重复 enable 叠加了第二个守卫：%v", err)
	}

	if code := run(t, "disable", port); code != 0 {
		t.Fatalf("disable 退出码 = %d", code)
	}
	if restored := sha256File(t, numbers); restored != numbersBefore {
		t.Fatalf("disable 后 Numbers.java SHA-256 = %s，enable 前 = %s", restored, numbersBefore)
	}
	if _, err := os.Stat(helper); !os.IsNotExist(err) {
		t.Fatalf("disable 没有删除 helper：%v", err)
	}
	if _, err := os.Stat(lib); !os.IsNotExist(err) {
		t.Fatalf("disable 没有删除复制的共享库：%v", err)
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || enabled {
		t.Fatalf("disable 后 IsEnabled = %v, %v", enabled, err)
	}
	offClasses := filepath.Join(t.TempDir(), "classes-off")
	javacRun(t, javac, "", offClasses, javaSources(t, repo))
	off, code := javaRun(t, java, "", offClasses, "com.example.App", baselineEnv)
	if code != 0 || off != baseline {
		t.Fatalf("disable 后输出不同（code=%d）：\n%s", code, off)
	}
}

const javaS3ShadowClient = `package com.example;

import java.util.Arrays;

public final class ShadowClient {
    private ShadowClient() {}

    public static void main(String[] args) {
        System.out.println(NumbersShadow.add(2, 3));
        System.out.println(NumbersShadow.mulLong(10000000000L, 3));
        System.out.println(NumbersShadow.concat("héllo, ", "世界😀"));
        System.out.println(NumbersShadow.utf16Length("a😀b"));
        System.out.println(NumbersShadow.sumList(Arrays.asList(1, -2, 3)));
        System.out.println(NumbersShadow.isEven(-4));
        System.out.println(NumbersShadow.isEven(-3));
        try {
            System.out.println(NumbersShadow.divide(1, 0));
        } catch (ArithmeticException e) {
            System.out.println(e.getClass().getSimpleName() + ": " + e.getMessage());
        }
        System.out.println("CALLS=" + NumbersShadow.calls);
        System.out.println("MISMATCHES=" + NumbersShadow.mismatches);
        System.out.print(NumbersShadow.recordsText());
    }
}
`

const javaS3Fake = `package com.example;

import java.util.List;

public final class NumbersShadowFake {
    private NumbersShadowFake() {}
    public static int add(int a, int b) { return 99991; }
    public static long mulLong(long a, long b) { return 99992L; }
    public static String concat(String a, String b) { return "GO-DIVERGED-CONCAT"; }
    public static int utf16Length(String text) { return 99993; }
    public static int sumList(List<Integer> xs) { return 99994; }
    public static int divide(int a, int b) { return 99995; }
    public static boolean isEven(int x) { return false; }
}
`

func TestSubstitutabilityS3JavaUnitShadow(t *testing.T) {
	repo, port, java, javac, jna := javaS3Port(t)
	m, err := gotarget.ReadManifest(port)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	shadowSrc := filepath.Join(work, "shadow", "NumbersShadow.java")
	if code := run(t, "shadow", port, "--out", shadowSrc); code != 0 {
		t.Fatalf("shadow 退出码 = %d", code)
	}
	nativeSrc := filepath.Join(filepath.Dir(shadowSrc), "NumbersShadowNative.java")
	if _, err := os.Stat(nativeSrc); err != nil {
		t.Fatalf("缺少 shadow native helper：%v", err)
	}
	client := filepath.Join(filepath.Dir(shadowSrc), "ShadowClient.java")
	if err := os.WriteFile(client, []byte(javaS3ShadowClient), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(filepath.Dir(shadowSrc), "NumbersShadowFake.java")
	if err := os.WriteFile(fake, []byte(javaS3Fake), 0o644); err != nil {
		t.Fatal(err)
	}

	baselineClasses := filepath.Join(t.TempDir(), "classes-orig")
	javacRun(t, javac, "", baselineClasses, javaSources(t, repo))
	baseline, code := javaRun(t, java, "", baselineClasses, "com.example.App", hostEnv())
	if code != 0 {
		t.Fatalf("原实现退出码 = %d：\n%s", code, baseline)
	}

	classes := filepath.Join(t.TempDir(), "classes-shadow")
	javacRun(t, javac, jna, classes, javaSources(t, repo, filepath.Join(work, "shadow")))
	lib := filepath.Join(port, gotarget.SharedLibName(m))
	runShadow := func(env []string) (string, int) {
		t.Helper()
		return javaRun(t, java, jna, classes, "com.example.ShadowClient", env)
	}

	real, code := runShadow(hostEnv("GOLANG_ANYTHING_LIB=" + lib))
	if code != 0 {
		t.Fatalf("shadow 退出码 = %d：\n%s", code, real)
	}
	if lines := strings.SplitN(real, "CALLS=", 2); len(lines) != 2 || lines[0] != baseline {
		t.Fatalf("shadow 客户端没有收到原实现响应：\n原实现：\n%s\nshadow：\n%s", baseline, real)
	}
	if !strings.Contains(real, "MISMATCHES=0") || strings.Contains(real, "CALLS=0\n") {
		t.Fatalf("正确的 Go 端口出现差异或没有比较：\n%s", real)
	}

	diverged, code := runShadow(hostEnv("GOLANG_ANYTHING_LIB="+lib,
		"GOLANG_ANYTHING_SHADOW_NATIVE=com.example.NumbersShadowFake"))
	if code != 0 {
		t.Fatalf("分歧 shadow 退出码 = %d：\n%s", code, diverged)
	}
	parts := strings.SplitN(diverged, "CALLS=", 2)
	if len(parts) != 2 || parts[0] != baseline {
		t.Fatalf("分歧时客户端没有收到原实现响应：\n%s", diverged)
	}
	if strings.Contains(diverged, "MISMATCHES=0") {
		t.Fatalf("分歧没有记录：\n%s", diverged)
	}
	records := parts[1]
	for _, forbidden := range []string{"GO-DIVERGED", "héllo", "世界", "a😀b", "9999"} {
		if strings.Contains(records, forbidden) {
			t.Fatalf("差异记录泄漏了值 %q：\n%s", forbidden, records)
		}
	}
	if !strings.Contains(records, `fn:"concat"`) && !strings.Contains(records, "fn:concat") {
		t.Fatalf("差异记录缺少函数名：\n%s", records)
	}

	killed, code := runShadow(hostEnv(switchunit.SwitchName(m)+"=original",
		"GOLANG_ANYTHING_SHADOW_NATIVE=com.example.MissingFake"))
	if code != 0 {
		t.Fatalf("kill switch shadow 退出码 = %d：\n%s", code, killed)
	}
	if !strings.Contains(killed, "CALLS=0") || !strings.Contains(killed, "MISMATCHES=0") {
		t.Fatalf("kill switch 仍比较了 Go：\n%s", killed)
	}
	if parts := strings.SplitN(killed, "CALLS=", 2); len(parts) != 2 || parts[0] != baseline {
		t.Fatalf("kill switch 输出不同：\n%s", killed)
	}

	newMode, code := runShadow(hostEnv("GOLANG_ANYTHING_MODE=new",
		"GOLANG_ANYTHING_SHADOW_NATIVE=com.example.NumbersShadowFake"))
	if code != 0 || !strings.HasPrefix(newMode, "99991\n") {
		t.Fatalf("mode=new 没有走 Go：\n%s", newMode)
	}
}
