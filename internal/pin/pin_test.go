package pin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyNodeEnvPinsAndChains(t *testing.T) {
	cfg := Default()
	dir := filepath.Join(t.TempDir(), "hook")
	env := ApplyNodeEnv([]string{"NODE_OPTIONS=--max-old-space-size=4096"}, cfg, dir)

	for key, want := range map[string]string{
		"GOLANG_ANYTHING_NOW_MS": "1700000000000",
		"GOLANG_ANYTHING_SEED":   "1",
		"TZ":                     "UTC",
	} {
		if got, ok := Value(env, key); !ok || got != want {
			t.Fatalf("%s = %q, %v；期望 %q", key, got, ok, want)
		}
	}
	options, _ := Value(env, "NODE_OPTIONS")
	if !strings.Contains(options, `--require "`+filepath.ToSlash(filepath.Join(dir, NodeHookFile))+`"`) {
		t.Fatalf("NODE_OPTIONS 缺少预加载：%q", options)
	}
	if !strings.Contains(options, "--max-old-space-size=4096") {
		t.Fatalf("NODE_OPTIONS 丢掉了已有值：%q", options)
	}
	// 再应用一次不应重复预加载。
	again := ApplyNodeEnv(env, cfg, dir)
	if got, _ := Value(again, "NODE_OPTIONS"); got != options {
		t.Fatalf("重复应用后 NODE_OPTIONS = %q，期望 %q", got, options)
	}
}

func TestApplyNodeEnvWithoutConfig(t *testing.T) {
	env := []string{"NODE_OPTIONS=--trace-warnings"}
	if got := ApplyNodeEnv(env, nil, "/hook"); len(got) != 1 || got[0] != env[0] {
		t.Fatalf("cfg 为 nil 时不应改动环境：%v", got)
	}
}

func TestPrepareWritesBothHooks(t *testing.T) {
	dir, cleanup, err := Prepare(Default())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, name := range []string{"sitecustomize.py", NodeHookFile} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s 未写出：%v", name, err)
		}
	}
}

func TestIsNodeRun(t *testing.T) {
	cases := []struct {
		run  []string
		want bool
	}{
		{[]string{"node", "cli.js"}, true},
		{[]string{"/usr/local/bin/node", "cli.ts"}, true},
		{[]string{"nodejs", "-e", "1"}, true},
		{[]string{"./cli.mjs"}, true},
		{[]string{"cli.tsx"}, true},
		{[]string{"python3", "cli.py"}, false},
		{[]string{"bun", "cli.ts"}, false},
		{[]string{"deno", "run", "cli.ts"}, false},
		{nil, false},
	}
	for _, c := range cases {
		if got := IsNodeRun(c.run); got != c.want {
			t.Fatalf("IsNodeRun(%v) = %v，期望 %v", c.run, got, c.want)
		}
	}
}
