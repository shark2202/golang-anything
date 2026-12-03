package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang-anything/internal/proc"
)

const (
	// LiftedMarker 存在时，go/app 已由 lift 改成纯 Go，不再有 fallback。
	LiftedMarker = "LIFTED"

	pureCLIMain = `// 由 golang-anything app lift 生成；纯 Go 前门，不再回退到原程序。
package main

import (
	"fmt"
	"os"
)

func main() {
	if handled, code := runWired(os.Args[1:]); handled {
		os.Exit(code)
	}
	fmt.Fprintln(os.Stderr, "golang-anything: unhandled command")
	os.Exit(2)
}
`

	pureHTTPMain = `// 由 golang-anything app lift 生成；纯 Go HTTP 前门，不再代理到原程序。
package main

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
)

func main() {
	listen, _ := strconv.Atoi(os.Getenv("PORT"))
	if listen == 0 {
		fmt.Fprintln(os.Stderr, "golang-anything: PORT is required")
		os.Exit(2)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wiredHTTP(w, r) {
			return
		}
		http.NotFound(w, r)
	})
	srv := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", listen), Handler: handler}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`
)

// IsLifted 报告 go/app 是否已被 lift 成纯 Go。
func IsLifted(repo string) bool {
	return isFile(filepath.Join(repo, "go", "app", LiftedMarker))
}

// liftedUnits 是这次 lift 真正接过来的单元（wiring.json 里适配器的模块名）。
// rust 的 LiftOutcome.units 记录这些单元，审计账本据此把“现在跑的是什么”对到端口；
// 没有适配器的入口走 scaffold，lift 也不会报告纯 Go。
func liftedUnits(w wiringConfig) []string {
	units := []string{}
	seen := map[string]bool{}
	for _, h := range w.Handlers {
		name := h.Import
		if name == "" {
			// 旧 wiring.json 可能只有相对目录；取最后一段作为单元名。
			name = h.Replace
		}
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		units = append(units, name)
	}
	return units
}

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

	// rust-anything LiftOutcome 的同名字段。
	Lifted    bool          `json:"lifted"`
	Blockers  []string      `json:"blockers"`
	Checklist []any         `json:"checklist"`
	Units     []string      `json:"units"`
	Removed   []string      `json:"removed"`
	Replay    *ReplayResult `json:"replay"`
	Stage     *string       `json:"stage"`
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
	scaffold := wiresNeedFallback(wiring)
	result := LiftResult{
		Schema: "golang-anything/app-lift@1", Repo: repo, Binary: binary,
		Cases: replay.Cases, Passed: replay.Passed, Fallback: fallback,
		Handlers: len(wiring.Handlers), Scaffold: scaffold,
		StrictPassed: strict.Failed == 0,
		Pure:         replay.Failed == 0 && strict.Failed == 0 && fallback == 0 && !scaffold,
		Report:       filepath.Join(CasesPath(repo), "lift-report.md"),
		Blockers:     []string{}, Checklist: []any{}, Units: liftedUnits(wiring), Removed: []string{},
		Replay: &replay,
	}
	result.Lifted = false
	if !result.Pure {
		if result.Scaffold {
			result.Blockers = append(result.Blockers, "仍有入口走 wired_impl.go 的 glue")
		}
		if fallback > 0 {
			result.Blockers = append(result.Blockers, fmt.Sprintf("%d 个用例回退到原程序", fallback))
		}
		if replay.Failed > 0 {
			result.Blockers = append(result.Blockers, fmt.Sprintf("%d 个用例失败", replay.Failed))
		}
		if strict.Failed > 0 {
			result.Blockers = append(result.Blockers, fmt.Sprintf("严格模式仍有 %d 个用例失败", strict.Failed))
		}
		return result, writeLiftReport(result)
	}

	// 纯 Go 后门前先在副本上做一次真正的 lift：去掉 glue/fallback，
	// 换成纯 Go 的 main，构建并回放；全部通过才写回仓库。
	appDir := filepath.Join(repo, "go", "app")
	stage, err := os.MkdirTemp("", "golang-anything-lift-*")
	if err != nil {
		return result, err
	}
	stageApp := filepath.Join(stage, "app")
	if err := CopyTreeAll(appDir, stageApp); err != nil {
		return result, err
	}
	result.Stage = &stage
	if _, err := os.Stat(filepath.Join(stageApp, "wired_impl.go")); err == nil {
		if err := os.Remove(filepath.Join(stageApp, "wired_impl.go")); err != nil {
			return result, err
		}
		result.Removed = append(result.Removed, filepath.ToSlash(filepath.Join("go", "app", "wired_impl.go")))
	}
	pureMain := pureCLIMain
	if config.HTTP != nil {
		pureMain = pureHTTPMain
	}
	if err := os.WriteFile(filepath.Join(stageApp, "main.go"), []byte(pureMain), 0o644); err != nil {
		return result, err
	}
	// go.mod 的 replace 是相对仓库的；副本挪到临时目录后要换成绝对路径，
	// 构建完再恢复，安装回仓库时仍保持相对路径。
	gomodPath := filepath.Join(stageApp, "go.mod")
	originalMod, err := os.ReadFile(gomodPath)
	if err != nil {
		return result, err
	}
	if err := os.WriteFile(gomodPath, []byte(absolutizeReplacements(string(originalMod), appDir)), 0o644); err != nil {
		return result, err
	}
	cmd := exec.Command("go", "build", "-o", "app", ".")
	cmd.Dir = stageApp
	if out, err := proc.Run(cmd, 10*time.Minute); err != nil {
		result.Blockers = append(result.Blockers, "纯 Go 构建失败："+tailText(out))
		return result, writeLiftReport(result)
	}
	if err := os.WriteFile(gomodPath, originalMod, 0o644); err != nil {
		return result, err
	}
	stageBin := filepath.Join(stageApp, "app")
	pureReplay, err := Replay(ReplayOptions{Repo: repo, Build: []string{stageBin}})
	if err != nil {
		result.Blockers = append(result.Blockers, "纯 Go 回放失败："+err.Error())
		return result, writeLiftReport(result)
	}
	result.Replay = &pureReplay
	if pureReplay.Failed > 0 {
		result.Blockers = append(result.Blockers, fmt.Sprintf(
			"纯 Go 回放仍有 %d 个失败", pureReplay.Failed))
		return result, writeLiftReport(result)
	}

	if err := CopyTreeAll(stageApp, appDir); err != nil {
		return result, err
	}
	_ = os.Remove(filepath.Join(appDir, "wired_impl.go"))
	if err := os.WriteFile(filepath.Join(appDir, LiftedMarker),
		[]byte("lifted by golang-anything; no fallback remains\n"), 0o644); err != nil {
		return result, err
	}
	result.Lifted = true
	result.Stage = nil
	_ = os.RemoveAll(stage)
	return result, writeLiftReport(result)
}

func writeLiftReport(result LiftResult) error {
	var b strings.Builder
	b.WriteString("# Whole-app lift\n\n")
	fmt.Fprintf(&b, "- Cases: **%d/%d**\n", result.Passed, result.Cases)
	fmt.Fprintf(&b, "- Fallbacks: **%d**\n", result.Fallback)
	fmt.Fprintf(&b, "- Generated handlers: **%d**\n", result.Handlers)
	fmt.Fprintf(&b, "- Scaffold fallback: **%v**\n", result.Scaffold)
	fmt.Fprintf(&b, "- Strict replay: **%v**\n", result.StrictPassed)
	fmt.Fprintf(&b, "- Pure Go: **%v**\n", result.Pure)
	fmt.Fprintf(&b, "- Lifted: **%v**\n", result.Lifted)
	if len(result.Blockers) > 0 {
		b.WriteString("\nBlockers:\n")
		for _, blocker := range result.Blockers {
			b.WriteString("- " + blocker + "\n")
		}
	}
	if !result.Lifted {
		b.WriteString("\nNot lifted: wire units into `go/app` and make the fallback count zero.\n")
	}
	return os.WriteFile(result.Report, []byte(b.String()), 0o644)
}

func tailText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 500 {
		s = s[len(s)-500:]
	}
	return s
}

// absolutizeReplacements 把 go.mod 中相对的 replace 目标改成以 base 为根的绝对路径。
func absolutizeReplacements(gomod, base string) string {
	lines := strings.Split(gomod, "\n")
	for i, line := range lines {
		left, right, ok := strings.Cut(line, "=>")
		if !ok {
			continue
		}
		fields := strings.Fields(right)
		if len(fields) != 1 || !strings.HasPrefix(fields[0], ".") {
			continue
		}
		abs := filepath.Join(base, fields[0])
		if a, err := filepath.Abs(abs); err == nil {
			abs = a
		}
		lines[i] = strings.TrimRight(left, " \t") + " => " + abs
	}
	return strings.Join(lines, "\n")
}
