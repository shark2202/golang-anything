package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LiftResult 是前门回退率检查结果。
type LiftResult struct {
	Schema       string `json:"schema"`
	Repo         string `json:"repo"`
	Binary       string `json:"binary"`
	Cases        int    `json:"cases"`
	Passed       int    `json:"passed"`
	Fallback     int    `json:"fallback"`
	Handlers     int    `json:"handlers"`
	Scaffold     bool   `json:"scaffold"`
	StrictPassed bool   `json:"strictPassed"`
	Pure         bool   `json:"pure"`
	Report       string `json:"report"`
}

// Lift 回放前门并统计 GOLANG_ANYTHING_FALLBACK_LOG。handlers 来自 wiring.json：
// 由单元适配器生成的入口；scaffold 表示仍有入口走 wired_impl.go 的 glue。
// 只有 0 回退、严格模式通过且全部用例通过才算纯 Go。
func Lift(repo string) (LiftResult, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return LiftResult{}, err
	}
	if err := ensureRepo(repo); err != nil {
		return LiftResult{}, err
	}
	config, err := LoadConfig(repo)
	if err != nil {
		return LiftResult{}, err
	}
	if config == nil {
		return LiftResult{}, errors.New("没有 go/app-cases/golang-anything.json；先运行 app record")
	}
	binary := filepath.Join(repo, "go", "app", "app")
	if !isFile(binary) {
		return LiftResult{}, errors.New("没有 go/app/app；先运行 app front-door")
	}
	fallbackLog := filepath.Join(CasesPath(repo), "fallback.log")
	_ = os.Remove(fallbackLog)
	replay, err := Replay(ReplayOptions{
		Repo: repo, Build: []string{binary},
		Env: []string{"GOLANG_ANYTHING_FALLBACK_LOG=" + fallbackLog},
	})
	if err != nil {
		return LiftResult{}, err
	}
	strict, err := Replay(ReplayOptions{
		Repo: repo, Build: []string{binary},
		Env: []string{"GOLANG_ANYTHING_NO_FALLBACK=1"},
	})
	if err != nil {
		return LiftResult{}, err
	}
	fallback := 0
	if b, err := os.ReadFile(fallbackLog); err == nil {
		fallback = len(strings.Split(strings.TrimSpace(string(b)), "\n"))
		if strings.TrimSpace(string(b)) == "" {
			fallback = 0
		}
	}
	wiring := loadWiring(filepath.Join(repo, "go", "app"))
	result := LiftResult{
		Schema: "golang-anything/app-lift@1", Repo: repo, Binary: binary,
		Cases: replay.Cases, Passed: replay.Passed, Fallback: fallback,
		Handlers: len(wiring.Handlers), Scaffold: wiresNeedFallback(wiring),
		StrictPassed: strict.Failed == 0,
		Pure:         replay.Failed == 0 && strict.Failed == 0 && fallback == 0,
		Report:       filepath.Join(CasesPath(repo), "lift-report.md"),
	}
	var b strings.Builder
	b.WriteString("# Whole-app lift\n\n")
	fmt.Fprintf(&b, "- Cases: **%d/%d**\n", result.Passed, result.Cases)
	fmt.Fprintf(&b, "- Fallbacks: **%d**\n", result.Fallback)
	fmt.Fprintf(&b, "- Generated handlers: **%d**\n", result.Handlers)
	fmt.Fprintf(&b, "- Scaffold fallback: **%v**\n", result.Scaffold)
	fmt.Fprintf(&b, "- Strict replay: **%v**\n", result.StrictPassed)
	fmt.Fprintf(&b, "- Pure Go: **%v**\n", result.Pure)
	if !result.Pure {
		b.WriteString("\nNot pure yet: wire units into `go/app` and make the fallback count zero.\n")
	}
	if err := os.WriteFile(result.Report, []byte(b.String()), 0o644); err != nil {
		return result, err
	}
	return result, nil
}
