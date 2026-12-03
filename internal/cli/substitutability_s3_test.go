package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/audit"
	"golang-anything/internal/gotarget"
	"golang-anything/internal/proc"
	"golang-anything/internal/switchunit"
)

// s3Port 构建一个可用的 c-shared 端口：bridge、实现 port.go、record、build。
func s3Port(t *testing.T) (repo, port string) {
	t.Helper()
	if _, ok := proc.FindPython(); !ok {
		t.Skip("no python3 or python")
	}
	requireCShared(t)
	repo = filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/sub1", repo)
	port = filepath.Join(t.TempDir(), "port")
	if code := run(t, "bridge", repo, "textkit/slug.py", "--kind", "c-shared", "--out", port); code != 0 {
		t.Fatalf("bridge --kind c-shared 退出码 = %d", code)
	}
	addXText(t, port)
	copyFile(t, filepath.Join(repo, "port.go"), filepath.Join(port, "port.go"))
	if code := run(t, "record", port); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "build", port, "--kind", "c-shared"); code != 0 {
		t.Fatalf("build --kind c-shared 退出码 = %d", code)
	}
	return repo, port
}

// cleanPythonEnv 去掉父进程里可能影响开关的变量，再设置 PYTHONPATH。
func cleanPythonEnv(pythonPath string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PYTHONPATH=") || strings.HasPrefix(kv, "GOLANG_ANYTHING_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PYTHONPATH="+pythonPath)
}

func runPythonWith(t *testing.T, script, pythonPath string, extra map[string]string) (string, int) {
	t.Helper()
	return runPythonArgs(t, script, nil, pythonPath, extra)
}

func runPythonArgs(t *testing.T, script string, args []string, pythonPath string, extra map[string]string) (string, int) {
	t.Helper()
	python, ok := proc.FindPython()
	if !ok {
		t.Fatalf("no python3 or python for %s", script)
	}
	cmd := exec.Command(python, append([]string{script}, args...)...)
	env := cleanPythonEnv(pythonPath)
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("python %s: %v\n%s", script, err, out)
		}
		code = exit.ExitCode()
	}
	return string(out), code
}

func sha256File(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256HexForTest(b)
}

func sha256HexForTest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// sameJSON 比较两份 JSON 的值，忽略空白差异。
func sameJSON(t *testing.T, want string, got any) bool {
	t.Helper()
	var decoded any
	if err := json.Unmarshal([]byte(want), &decoded); err != nil {
		t.Fatalf("解析基线 JSON：%v\n%s", err, want)
	}
	left, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	right, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(left, right)
}

// TestSubstitutabilityS3EnableDisable 覆盖 SUB4/SUB5：enable 后原调用点不改、
// 调用走 Go；kill switch 保留原实现；disable 恢复 SHA-256。
func TestSubstitutabilityS3EnableDisable(t *testing.T) {
	repo, port := s3Port(t)
	app := filepath.Join(repo, "app.py")
	slug := filepath.Join(repo, "textkit", "slug.py")
	appBefore, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	slugBefore := sha256File(t, slug)
	baseline, code := runPythonWith(t, app, repo, nil)
	if code != 0 {
		t.Fatalf("原实现退出码 = %d：\n%s", code, baseline)
	}

	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("enable 退出码 = %d", code)
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || !enabled {
		t.Fatalf("IsEnabled = %v, %v", enabled, err)
	}
	appAfter, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(appBefore, appAfter) {
		t.Fatal("调用点 app.py 被修改")
	}
	enabledText, err := os.ReadFile(slug)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(enabledText, []byte(">>> golang-anything: slug is on.")) {
		t.Fatalf("源文件没有 enable 块：\n%s", enabledText)
	}

	// 不把 wrapper 放进 PYTHONPATH：调用点仍只导入原模块，enable 块按相对路径
	// 加载回桥。mode=new + 坏库必须失败，证明调用真的进了 Go 路径而不是悄悄
	// 留在原实现。
	bad, code := runPythonWith(t, app, repo, map[string]string{
		"GOLANG_ANYTHING_MODE": "new",
		"GOLANG_ANYTHING_LIB":  filepath.Join(t.TempDir(), "missing.dylib"),
	})
	if code == 0 {
		t.Fatalf("坏库 + mode=new 仍然成功，说明没有走 Go：\n%s", bad)
	}
	if !strings.Contains(bad, "OSError") && !strings.Contains(bad, "FileNotFoundError") &&
		!strings.Contains(bad, "Could not find module") && !strings.Contains(bad, "找不到") {
		t.Fatalf("失败没有暴露加载错误：\n%s", bad)
	}

	// 好的回桥：输出与原实现一致（Go 实现回答）。
	bridged, code := runPythonWith(t, app, repo, map[string]string{"GOLANG_ANYTHING_MODE": "new"})
	if code != 0 || bridged != baseline {
		t.Fatalf("enable 后输出不同（code=%d）：\n原实现：\n%s\nGo：\n%s", code, baseline, bridged)
	}

	// 单元 kill switch 在坏库下也回到原实现。
	switched, code := runPythonWith(t, app, repo, map[string]string{
		"GOLANG_ANYTHING_UNIT_SLUG": "original",
		"GOLANG_ANYTHING_LIB":       filepath.Join(t.TempDir(), "missing.dylib"),
	})
	if code != 0 || switched != baseline {
		t.Fatalf("kill switch 未回到原实现（code=%d）：\n%s", code, switched)
	}

	// 重复 enable 只替换块。
	first := append([]byte(nil), enabledText...)
	if code := run(t, "enable", port); code != 0 {
		t.Fatalf("第二次 enable 退出码 = %d", code)
	}
	again, err := os.ReadFile(slug)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, again) {
		t.Fatal("重复 enable 叠加了第二个块")
	}

	if code := run(t, "disable", port); code != 0 {
		t.Fatalf("disable 退出码 = %d", code)
	}
	if restored := sha256File(t, slug); restored != slugBefore {
		t.Fatalf("disable 后 SHA-256 = %s，enable 前 = %s", restored, slugBefore)
	}
	appRestored, err := os.ReadFile(app)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(appBefore, appRestored) {
		t.Fatal("disable 修改了调用点")
	}
	if enabled, err := switchunit.IsEnabled(port); err != nil || enabled {
		t.Fatalf("disable 后 IsEnabled = %v, %v", enabled, err)
	}
	off, code := runPythonWith(t, app, repo, nil)
	if code != 0 || off != baseline {
		t.Fatalf("disable 后输出不同（code=%d）：\n%s", code, off)
	}

	// enable/disable 必须逐命令写审计账本：log 是生产里“什么在跑、何时改的”的唯一来源。
	log, err := audit.Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	sawEnable, sawDisable := false, false
	for _, e := range log.Entries {
		switch {
		case e.Command == "enable" && e.Change == "on":
			sawEnable = true
			if len(e.Functions) == 0 || len(e.Files) == 0 {
				t.Fatalf("enable 条目缺少函数/文件：%+v", e)
			}
		case e.Command == "disable" && e.Change == "off":
			sawDisable = true
			if len(e.Files) == 0 {
				t.Fatalf("disable 条目缺少文件：%+v", e)
			}
		}
	}
	if !sawEnable || !sawDisable {
		t.Fatalf("审计账本缺少 enable/disable：%+v", log.Entries)
	}
}

const shadowClient = `import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("ga_shadow", sys.argv[1])
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
records = []
module.on_mismatch(records.append)
values = [module.slugify("Hello, World!"), module.truncate("abcdef", 3), module.word_count("one two   three")]
print(json.dumps({"values": values, "calls": module.stats["calls"],
                  "mismatches": module.stats["mismatches"], "records": records},
                 ensure_ascii=False))
`

const baselineClient = `import json
from textkit import slug
print(json.dumps([slug.slugify("Hello, World!"), slug.truncate("abcdef", 3),
                  slug.word_count("one two   three")], ensure_ascii=False))
`

type shadowRun struct {
	Values     []any            `json:"values"`
	Calls      int              `json:"calls"`
	Mismatches int              `json:"mismatches"`
	Records    []map[string]any `json:"records"`
}

func TestSubstitutabilityS3UnitShadow(t *testing.T) {
	repo, port := s3Port(t)
	work := t.TempDir()
	shadow := filepath.Join(work, "slug_shadow.py")
	if code := run(t, "shadow", port, "--out", shadow); code != 0 {
		t.Fatalf("shadow 退出码 = %d", code)
	}

	baselineScript := filepath.Join(work, "baseline.py")
	if err := os.WriteFile(baselineScript, []byte(baselineClient), 0o644); err != nil {
		t.Fatal(err)
	}
	baseline, code := runPythonWith(t, baselineScript, repo, nil)
	if code != 0 {
		t.Fatalf("baseline 退出码 = %d：\n%s", code, baseline)
	}
	baseline = strings.TrimSpace(baseline)

	client := filepath.Join(work, "client.py")
	if err := os.WriteFile(client, []byte(shadowClient), 0o644); err != nil {
		t.Fatal(err)
	}
	runShadow := func(extra map[string]string) shadowRun {
		t.Helper()
		out, code := runPythonArgs(t, client, []string{shadow}, "", extra)
		if code != 0 {
			t.Fatalf("shadow 客户端退出码 = %d：\n%s", code, out)
		}
		var res shadowRun
		line := strings.TrimSpace(out)
		if i := strings.LastIndexByte(line, '\n'); i >= 0 {
			line = line[i+1:]
		}
		if err := json.Unmarshal([]byte(line), &res); err != nil {
			t.Fatalf("解析 shadow 输出：%v\n%s", err, out)
		}
		return res
	}

	// 默认 shadow：原实现回答，Go 比较；输出与直接调原实现一致。
	got := runShadow(nil)
	if !sameJSON(t, baseline, got.Values) {
		values, _ := json.Marshal(got.Values)
		t.Fatalf("shadow 客户端没有收到原实现响应：\nshadow：%s\n原实现：%s", values, baseline)
	}
	if got.Calls == 0 {
		t.Fatal("shadow 没有比较 Go 实现（calls=0）")
	}
	if got.Mismatches != 0 || len(got.Records) != 0 {
		t.Fatalf("正确的 Go 端口出现差异：%+v", got.Records)
	}

	// 故意分歧的 native：客户端仍收原实现；差异只记录形状，不记录值。
	fake := filepath.Join(work, "fake_native.py")
	if err := os.WriteFile(fake, []byte(`def slugify(*args, **kwargs):
    return "GO-DIVERGED-SLUG"
def truncate(*args, **kwargs):
    return "GO-DIVERGED-TRUNC"
def word_count(*args, **kwargs):
    return 999
`), 0o644); err != nil {
		t.Fatal(err)
	}
	diverged := runShadow(map[string]string{"GOLANG_ANYTHING_SHADOW_NATIVE": fake})
	if !sameJSON(t, baseline, diverged.Values) {
		values, _ := json.Marshal(diverged.Values)
		t.Fatalf("分歧时客户端没有收到原实现响应：\n%s\n%s", values, baseline)
	}
	if diverged.Calls != 3 || diverged.Mismatches != 3 || len(diverged.Records) != 3 {
		t.Fatalf("分歧没有全部记录：calls=%d mismatches=%d records=%d",
			diverged.Calls, diverged.Mismatches, len(diverged.Records))
	}
	records, _ := json.Marshal(diverged.Records)
	for _, forbidden := range []string{"GO-DIVERGED", "Hello, World!", "hello-world", "abc..."} {
		if bytes.Contains(records, []byte(forbidden)) {
			t.Fatalf("差异记录泄漏了值 %q：\n%s", forbidden, records)
		}
	}
	for _, record := range diverged.Records {
		for _, key := range []string{"fn", "args", "expected", "actual", "diff"} {
			if _, ok := record[key]; !ok {
				t.Fatalf("差异记录缺少 %s：%+v", key, record)
			}
		}
	}

	// 单元 kill switch：不加载 Go，客户端仍收原实现。
	killed := runShadow(map[string]string{
		"GOLANG_ANYTHING_UNIT_SLUG":     "original",
		"GOLANG_ANYTHING_SHADOW_NATIVE": filepath.Join(work, "missing.py"),
	})
	if killed.Calls != 0 || killed.Mismatches != 0 {
		t.Fatalf("kill switch 仍比较了 Go：%+v", killed)
	}
	if !sameJSON(t, baseline, killed.Values) {
		values, _ := json.Marshal(killed.Values)
		t.Fatalf("kill switch 输出不同：%s", values)
	}

	// mode=new：只运行 Go（这里用分歧 native 证明路径确实切换）。
	newMode := runShadow(map[string]string{
		"GOLANG_ANYTHING_MODE":          "new",
		"GOLANG_ANYTHING_SHADOW_NATIVE": fake,
	})
	if newMode.Values[0] != "GO-DIVERGED-SLUG" {
		t.Fatalf("mode=new 没有走 Go：%+v", newMode.Values)
	}
	// 生成物路径已写入 manifest 使用的库名，避免 shadow 模块混到端口 go build。
	if _, err := os.Stat(filepath.Join(port, gotarget.WrapperDir)); err != nil {
		t.Fatalf("端口 wrapper 消失：%v", err)
	}
}
