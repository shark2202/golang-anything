package switchunit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func writeSwitchManifest(t *testing.T, dir string, m model.Manifest) {
	t.Helper()
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "golang-anything.json"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// load 接受 Node/TS 的 WASM 端口，但拒绝 WASM 用于其他语言。
func TestLoadAcceptsWasmOnlyForTypeScript(t *testing.T) {
	dir := t.TempDir()
	writeSwitchManifest(t, dir, model.Manifest{
		Lang: model.Ts, Kind: "wasm", Unit: "textkit/wasm.ts", Package: "wasm",
	})
	m, abs, err := load(dir)
	if err != nil {
		t.Fatalf("load(Ts wasm) = %v", err)
	}
	if abs != dir || m.Kind != "wasm" {
		t.Fatalf("load = %+v, %s", m, abs)
	}

	pyDir := t.TempDir()
	writeSwitchManifest(t, pyDir, model.Manifest{
		Lang: model.Python, Kind: "wasm", Unit: "slug.py", Package: "slug",
	})
	if _, _, err := load(pyDir); err == nil || !strings.Contains(err.Error(), "wasm 只支持") {
		t.Fatalf("load(Python wasm) = %v", err)
	}
}

// Result/ShadowResult 的 JSON 是 `--json` 的稳定契约；WASM 与 c-shared 共用同一形状。
func TestSwitchResultJSONShape(t *testing.T) {
	b, err := json.Marshal(Result{
		Schema: "golang-anything/switch@1", Port: "/p", On: true, Lang: "typescript",
		Package: "wasm", Files: []string{"/p/x.ts"}, Functions: []string{"add"},
		Switch:       "GOLANG_ANYTHING_UNIT_WASM",
		BeforeSHA256: map[string]string{"/p/x.ts": "a"},
		AfterSHA256:  map[string]string{"/p/x.ts": "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema", "port", "on", "lang", "package", "files", "functions", "switch", "beforeSha256", "afterSha256"} {
		if _, ok := obj[key]; !ok {
			t.Errorf("enable/disable JSON 缺少 %q：%s", key, b)
		}
	}
	if obj["schema"] != "golang-anything/switch@1" {
		t.Fatalf("schema = %v", obj["schema"])
	}

	sb, err := json.Marshal(ShadowResult{
		Schema: "golang-anything/unit-shadow@1", Port: "/p", Path: "/p/s.mjs",
		Module: "textkit/wasm.ts", Functions: []string{"add"},
		Switch: "GOLANG_ANYTHING_UNIT_WASM", Mode: "shadow",
	})
	if err != nil {
		t.Fatal(err)
	}
	var sobj map[string]any
	if err := json.Unmarshal(sb, &sobj); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema", "port", "path", "module", "functions", "switch", "mode"} {
		if _, ok := sobj[key]; !ok {
			t.Errorf("shadow JSON 缺少 %q：%s", key, sb)
		}
	}
	if sobj["schema"] != "golang-anything/unit-shadow@1" || sobj["mode"] != "shadow" {
		t.Fatalf("shadow = %v", sobj)
	}
}

// hostWrapperPath 按回桥产物选择 node/ 或 wasm/ 门面，两者都保留原单元路径。
func TestHostWrapperPathByKind(t *testing.T) {
	m := model.Manifest{Lang: model.Ts, Unit: "textkit/wasm.ts"}
	m.Kind = "c-shared"
	if got := hostWrapperPath(m); got != "node/textkit/wasm.ts" {
		t.Fatalf("c-shared wrapper = %q", got)
	}
	m.Kind = "wasm"
	if got := hostWrapperPath(m); got != "wasm/textkit/wasm.ts" {
		t.Fatalf("wasm wrapper = %q", got)
	}
	if bridgeKind(m) != "wasm" {
		t.Fatalf("bridgeKind(wasm) = %q", bridgeKind(m))
	}
	m.Kind = "c-shared"
	if bridgeKind(m) != "c-shared" {
		t.Fatalf("bridgeKind(c-shared) = %q", bridgeKind(m))
	}
}
