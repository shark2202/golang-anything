package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang-anything/internal/gotarget"
)

// WireOptions 配置把单元接线进 Go 前门的脚手架。
type WireOptions struct {
	Repo     string
	Unit     string
	Commands []string
	Routes   []string
	SkipGate bool
	NoCheck  bool
}

// WireResult 是接线脚手架的结果。
type WireResult struct {
	Schema   string        `json:"schema"`
	Repo     string        `json:"repo"`
	Unit     string        `json:"unit"`
	Wired    string        `json:"wired"`
	Commands []string      `json:"commands"`
	Routes   []string      `json:"routes"`
	Handlers []Handler     `json:"handlers,omitempty"`
	Scaffold bool          `json:"scaffold"`
	Binary   string        `json:"binary"`
	Replay   *ReplayResult `json:"replay"`

	// rust-anything WireOutcome 的同名字段。
	CrateDir    string  `json:"crate_dir"`
	Switch      string  `json:"switch"`
	Glue        string  `json:"glue"`
	GluePending bool    `json:"glue_pending"`
	Gate        *bool   `json:"gate"`
	Shadow      *string `json:"shadow"`
}

// Wire 生成 go/app/wired.go 的分发。单元通过 //golang-anything:handle /
// //golang-anything:route 暴露适配器时直接调用；没有适配器的入口保留
// wired_impl.go 的脚手架回退。它不解析任意 CLI 参数。
func Wire(opts WireOptions) (WireResult, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return WireResult{}, err
	}
	if opts.Unit == "" {
		return WireResult{}, errors.New("缺少单元目录")
	}
	if IsLifted(repo) {
		return WireResult{}, errors.New("go/app 已 lift 成纯 Go；没有 fallback 可接线")
	}
	if len(opts.Commands) == 0 && len(opts.Routes) == 0 {
		return WireResult{}, errors.New("至少提供 --command 或 --route")
	}
	unit := opts.Unit
	if !filepath.IsAbs(unit) {
		unit = filepath.Join(repo, unit)
	}
	info, err := os.Stat(unit)
	if err != nil || !info.IsDir() {
		return WireResult{}, fmt.Errorf("单元目录不存在：%s", unit)
	}
	adapter, err := DiscoverAdapter(unit)
	if err != nil {
		return WireResult{}, err
	}
	frontDir := filepath.Join(repo, "go", "app")
	if _, err := os.Stat(filepath.Join(frontDir, "main.go")); err != nil {
		if _, err := FrontDoor(FrontDoorOptions{Repo: repo, NoCheck: true}); err != nil {
			return WireResult{}, err
		}
	}
	gateRan := false
	if !opts.SkipGate {
		if _, err := os.Stat(filepath.Join(unit, "golang-anything.json")); err == nil {
			gateRan = true
			checks, err := gotarget.Gate(unit)
			if err != nil {
				return WireResult{}, err
			}
			for _, check := range checks {
				if !check.Passed {
					return WireResult{}, fmt.Errorf("单元 gate 未通过：%s %s", check.Name, check.Detail)
				}
			}
		}
	}
	wired := filepath.Join(frontDir, "wired.go")
	if err := ensureWired(frontDir, opts.Commands, opts.Routes, adapter); err != nil {
		return WireResult{}, err
	}
	binary := filepath.Join(frontDir, "app")
	wiring := loadWiring(frontDir)
	scaffold := wiresNeedFallback(wiring)
	commands := opts.Commands
	if commands == nil {
		commands = []string{}
	}
	routes := opts.Routes
	if routes == nil {
		routes = []string{}
	}
	result := WireResult{
		Schema: "golang-anything/app-wire@1", Repo: repo, Unit: unit, Wired: wired,
		Commands: commands, Routes: routes, Scaffold: scaffold, Binary: binary,
		CrateDir: unit, Switch: unitSwitchName(unit),
		Glue: filepath.Join(frontDir, "wired_impl.go"), GluePending: scaffold,
	}
	if gateRan {
		passed := true
		result.Gate = &passed
	}
	for _, handler := range usedWiringHandlers(wiring) {
		result.Handlers = append(result.Handlers, Handler{
			Kind: handler.Kind, Command: handler.Command, Method: handler.Method, Path: handler.Path, Func: handler.Func,
		})
	}
	if opts.NoCheck {
		return result, nil
	}
	cmd := exec.Command("go", "build", "-o", binary, ".")
	cmd.Dir = frontDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return result, fmt.Errorf("构建 go/app 失败：%v\n%s", err, out)
	}
	replay, err := Replay(ReplayOptions{Repo: repo, Build: []string{binary}})
	if err != nil {
		return result, err
	}
	result.Replay = &replay
	return result, nil
}

// unitSwitchName 返回与 switchunit.SwitchName 相同的 kill switch 名。
func unitSwitchName(unit string) string {
	name := filepath.Base(unit)
	if m, err := gotarget.ReadManifest(unit); err == nil {
		name = m.LibName()
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return "GOLANG_ANYTHING_UNIT_" + b.String()
}
