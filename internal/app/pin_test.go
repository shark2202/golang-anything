package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinClockPythonRecording(t *testing.T) {
	repo := t.TempDir()
	script := `import datetime, random, time
print("time=%.3f" % time.time())
print("date=" + datetime.date.today().isoformat())
print("now=" + datetime.datetime.now().isoformat())
print("utcnow=" + datetime.datetime.utcnow().isoformat())
print("fmt=" + time.strftime("%Y-%m-%d"))
print("rand=%.12f" % random.random())
print("randint=%d" % random.randint(0, 1000))
`
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	recorded, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases != 1 {
		t.Fatalf("cases = %d", recorded.Cases)
	}
	config, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if config.Pin == nil || config.Pin.NowMS != DefaultPin().NowMS || config.Pin.Seed != DefaultPin().Seed {
		t.Fatalf("pin = %#v", config.Pin)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	stdout := cases[0].Expect.Stdout
	for _, want := range []string{
		"time=1700000000.000",
		"date=2023-11-14",
		"now=2023-11-14T22:13:20",
		"utcnow=2023-11-14T22:13:20",
		"fmt=2023-11-14",
		"rand=",
		"randint=",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("固定时钟缺少 %q：\n%s", want, stdout)
		}
	}
	if cases[0].Expect.Unstable {
		t.Fatalf("固定时钟后两次运行仍不一致：\n%s", stdout)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo, Build: []string{python(t), "cli.py"}, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 || replayed.Passed != 1 {
		t.Fatalf("固定时钟回放 = %#v", replayed.Rows)
	}
	// --no-pin-clock 清除保存值。
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true, NoPinClock: true,
	}); err != nil {
		t.Fatal(err)
	}
	cleared, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Pin != nil {
		t.Fatalf("--no-pin-clock 后 pin = %#v", cleared.Pin)
	}
}

func TestPinClockNodeRecording(t *testing.T) {
	repo := t.TempDir()
	nodeBin := node(t)
	script := `console.log("time=" + Date.now());
console.log("iso=" + new Date().toISOString());
console.log("rand=" + Math.random().toFixed(12));
`
	if err := os.WriteFile(filepath.Join(repo, "cli.mjs"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := RecordOptions{
		Repo: repo, Run: []string{nodeBin, "cli.mjs"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true,
	}
	recorded, err := Record(opts)
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Cases != 1 {
		t.Fatalf("cases = %d", recorded.Cases)
	}
	config, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if config.Pin == nil || config.Pin.NowMS != DefaultPin().NowMS || config.Pin.Seed != DefaultPin().Seed {
		t.Fatalf("pin = %#v", config.Pin)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	stdout := cases[0].Expect.Stdout
	for _, want := range []string{
		"time=1700000000000",
		"iso=2023-11-14T22:13:20.000Z",
		"rand=",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("固定时钟缺少 %q：\n%s", want, stdout)
		}
	}
	if cases[0].Expect.Unstable {
		t.Fatalf("固定时钟后两次运行仍不一致：\n%s", stdout)
	}
	replayed, err := Replay(ReplayOptions{Repo: repo, Build: []string{nodeBin, "cli.mjs"}, Timeout: 10})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Failed != 0 || replayed.Passed != 1 {
		t.Fatalf("固定时钟回放 = %#v", replayed.Rows)
	}
	// 不带标志再录制沿用保存值，--no-pin-clock 清除它。
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{nodeBin, "cli.mjs"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true,
	}); err != nil {
		t.Fatal(err)
	}
	reused, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if reused.Pin == nil {
		t.Fatal("重新录制不应丢掉已保存的 --pin-clock")
	}
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{nodeBin, "cli.mjs"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true, NoPinClock: true,
	}); err != nil {
		t.Fatal(err)
	}
	cleared, err := LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Pin != nil {
		t.Fatalf("--no-pin-clock 后 pin = %#v", cleared.Pin)
	}
	cases, err = ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !cases[0].Expect.Unstable {
		t.Fatalf("没有固定种子时 Math.random() 应两次不同：\n%s", cases[0].Expect.Stdout)
	}
}

func TestPinClockChainsExistingNodeOptions(t *testing.T) {
	repo := t.TempDir()
	nodeBin := node(t)
	if err := os.WriteFile(filepath.Join(repo, "cli.mjs"), []byte(
		"console.log('chained=' + (process.env.GOLANG_ANYTHING_CHAINED || 'no'));\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook := t.TempDir()
	if err := os.WriteFile(filepath.Join(hook, "chain.cjs"), []byte(
		"process.env.GOLANG_ANYTHING_CHAINED = 'yes';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE_OPTIONS", `--require "`+filepath.ToSlash(filepath.Join(hook, "chain.cjs"))+`"`)
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{nodeBin, "cli.mjs"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true,
	}); err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got := cases[0].Expect.Stdout; got != "chained=yes\n" {
		t.Fatalf("固定时钟没有保留已有 NODE_OPTIONS：%q", got)
	}
}

func TestPinClockChainsExistingSitecustomize(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte(
		"import os\nprint('chained=' + os.environ.get('GOLANG_ANYTHING_CHAINED', 'no'))\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook := t.TempDir()
	if err := os.WriteFile(filepath.Join(hook, "sitecustomize.py"), []byte(
		"import os\nos.environ['GOLANG_ANYTHING_CHAINED'] = 'yes'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PYTHONPATH", hook)
	if _, err := Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 10,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true,
	}); err != nil {
		t.Fatal(err)
	}
	cases, err := ReadCases(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got := cases[0].Expect.Stdout; got != "chained=yes\n" {
		t.Fatalf("固定时钟遮住了已有 sitecustomize：%q", got)
	}
}

func TestPinClockRejectsUnsupportedRecording(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "cli.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Record(RecordOptions{
		Repo: repo, Run: []string{"/bin/sh", "-c", "echo hi"}, Timeout: 5,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true,
	})
	if err == nil || !strings.Contains(err.Error(), "只支持 Python 或 Node") {
		t.Fatalf("非 Python/Node --pin-clock 错误 = %v", err)
	}
	_, err = Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 5, HTTP: true,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true,
	})
	if err == nil || !strings.Contains(err.Error(), "--http") {
		t.Fatalf("HTTP --pin-clock 错误 = %v", err)
	}
	_, err = Record(RecordOptions{
		Repo: repo, Run: []string{python(t), "cli.py"}, Timeout: 5,
		NoTraps: true, NoFresh: true, NoDocs: true, PinClock: true, NoPinClock: true,
	})
	if err == nil || !strings.Contains(err.Error(), "不能同时") {
		t.Fatalf("冲突标志错误 = %v", err)
	}
}

func TestPinClockRejectsUnsupportedLanguage(t *testing.T) {
	javaRun := []string{"java", "-jar", "app.jar"}
	_, err := resolvePin(nil, RecordOptions{PinClock: true}, javaRun, false)
	if err == nil || !strings.Contains(err.Error(), "只支持 Python 或 Node") || !strings.Contains(err.Error(), "java") {
		t.Fatalf("Java --pin-clock 错误 = %v", err)
	}
	// 已保存的 pin 遇到不支持的语言必须报错，而不是静默忽略。
	_, err = resolvePin(&Config{Pin: DefaultPin()}, RecordOptions{}, javaRun, false)
	if err == nil || !strings.Contains(err.Error(), "已保存 --pin-clock") {
		t.Fatalf("Java 已保存 pin 错误 = %v", err)
	}
	if _, err := resolvePin(nil, RecordOptions{PinClock: true}, []string{"node", "cli.ts"}, false); err != nil {
		t.Fatalf("node cli.ts 应被接受：%v", err)
	}
	if _, err := resolvePin(nil, RecordOptions{PinClock: true}, []string{"./cli.mjs"}, false); err != nil {
		t.Fatalf("直接执行 .mjs 应被接受：%v", err)
	}
}
