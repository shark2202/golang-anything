package app

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Traps 是语义陷阱输入；它们让录制不只覆盖 happy path。
func Traps() []Case {
	unicode := "héllo 日本 👍"
	empty := ""
	return []Case{
		{Name: "no-args"},
		{Name: "help", Args: []string{"--help"}},
		{Name: "version", Args: []string{"--version"}},
		{Name: "unknown-flag", Args: []string{"--golang-anything-unknown"}},
		{Name: "unicode-arg", Args: []string{unicode}},
		{Name: "unicode-stdin", Stdin: &unicode},
		{Name: "empty-stdin", Stdin: &empty},
	}
}

// Record 录制整个应用；每条用例跑两遍，不一致的标记为 unstable。
func Record(opts RecordOptions) (RecordResult, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return RecordResult{}, err
	}
	if err := ensureRepo(repo); err != nil {
		return RecordResult{}, err
	}
	existing, err := LoadConfig(repo)
	if err != nil {
		return RecordResult{}, err
	}
	if opts.NoFresh {
		opts.Fresh = nil
	}
	if err := validateFresh(opts.Fresh); err != nil {
		return RecordResult{}, err
	}
	givenEffects := opts.Effects
	if givenEffects == nil && (len(opts.EffectKinds) > 0 || len(opts.EffectEnv) > 0 || len(opts.EffectResponse) > 0 ||
		opts.DBReset != "" || opts.DBDump != "") {
		var parseErr error
		givenEffects, parseErr = ParseEffects(opts.EffectKinds, opts.EffectEnv, opts.EffectResponse, repo, opts.DBReset, opts.DBDump)
		if parseErr != nil {
			return RecordResult{}, parseErr
		}
	}
	var savedEffects *EffectsConfig
	if existing != nil {
		savedEffects = existing.Effects
	}
	effects := MergeEffects(savedEffects, givenEffects)
	floatTolerance, floatFiles, err := mergeFloatSettings(existing, opts, repo)
	if err != nil {
		return RecordResult{}, err
	}
	httpMode := opts.HTTP || (existing != nil && existing.HTTP != nil && !opts.NoHTTP)
	if opts.PinClock && opts.NoPinClock {
		return RecordResult{}, errors.New("--pin-clock 与 --no-pin-clock 不能同时使用")
	}
	if httpMode {
		// pin-clock 目前只接入了 CLI 的逐用例运行路径。
		if opts.PinClock {
			return RecordResult{}, errors.New("--pin-clock 目前只支持 Python 或 Node/JS/TS CLI 录制，不支持 --http")
		}
		if existing != nil && existing.Pin != nil {
			if opts.NoPinClock {
				existing.Pin = nil
			} else {
				return RecordResult{}, errors.New("已保存 --pin-clock 只支持 Python 或 Node/JS/TS CLI 录制；HTTP 录制请加 --no-pin-clock")
			}
		}
		return recordHTTP(repo, existing, opts, effects, floatTolerance, floatFiles)
	}
	run := opts.Run
	if len(run) == 0 && existing != nil {
		run = existing.Run
	}
	if len(run) == 0 {
		return RecordResult{}, errors.New("缺少原始命令：app record <repo> -- <command>")
	}
	name := opts.Name
	if name == "" && existing != nil {
		name = existing.Name
	}
	if name == "" {
		name = inferName(run)
	}
	pin, err := resolvePin(existing, opts, run, false)
	if err != nil {
		return RecordResult{}, err
	}
	pinDir, pinCleanup, err := preparePin(pin)
	if err != nil {
		return RecordResult{}, err
	}
	defer pinCleanup()
	var normalize []string
	custom := map[string]string{}
	if existing != nil {
		normalize = append(normalize, existing.Normalize...)
		for k, v := range existing.Normalizers {
			custom[k] = v
		}
	}
	normalize = append(normalize, opts.Normalize...)
	seenNorm := map[string]bool{}
	var normalizeNames []string
	for _, item := range normalize {
		if name, pattern, ok := strings.Cut(item, "="); ok {
			name = strings.TrimSpace(name)
			if _, err := regexp.Compile(pattern); err != nil {
				return RecordResult{}, fmt.Errorf("normalizer %s: %w", name, err)
			}
			custom[name] = pattern
			if !seenNorm[name] {
				seenNorm[name] = true
				normalizeNames = append(normalizeNames, name)
			}
			continue
		}
		if item != "timestamps" && item != "uuids" && item != "key-order" {
			if _, ok := custom[item]; !ok {
				return RecordResult{}, fmt.Errorf("未知 normalizer %q", item)
			}
		}
		if !seenNorm[item] {
			seenNorm[item] = true
			normalizeNames = append(normalizeNames, item)
		}
	}
	normalize = normalizeNames
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30
		if existing != nil && existing.TimeoutSecs > 0 {
			timeout = existing.TimeoutSecs
		}
	}
	fresh := opts.Fresh
	if len(fresh) == 0 && existing != nil {
		fresh = existing.Fresh
	}
	if err := validateFresh(fresh); err != nil {
		return RecordResult{}, err
	}

	casesDir := CasesPath(repo)
	if err := os.MkdirAll(casesDir, 0o755); err != nil {
		return RecordResult{}, err
	}
	freshBase := ""
	if len(fresh) > 0 {
		freshBase = filepath.Join(casesDir, "files")
		_ = os.RemoveAll(freshBase)
		if err := os.MkdirAll(freshBase, 0o755); err != nil {
			return RecordResult{}, err
		}
		for _, item := range fresh {
			src := item
			if !filepath.IsAbs(src) {
				src = filepath.Join(repo, item)
			}
			dst := filepath.Join(freshBase, strings.TrimPrefix(filepath.Clean(item), string(filepath.Separator)))
			if err := CopyTree(src, dst); err != nil {
				return RecordResult{}, fmt.Errorf("复制 --fresh %s：%w", item, err)
			}
		}
	}

	examples, inputCount, trapCount := 0, 0, 0
	cases := make([]Case, 0)
	seenCases := map[string]bool{}
	addCase := func(c Case) {
		key := caseKey(c)
		if seenCases[key] {
			return
		}
		seenCases[key] = true
		cases = append(cases, c)
	}
	if opts.Inputs != "" {
		inputs, err := ReadInputs(opts.Inputs)
		if err != nil {
			return RecordResult{}, err
		}
		inputCount = len(inputs)
		for i, input := range inputs {
			name := input.Name
			if name == "" {
				name = fmt.Sprintf("case-%d", i+1)
			}
			addCase(Case{
				Name: name, Args: input.Args, Stdin: input.Stdin, Env: input.Env, EnvRemove: input.EnvRemove,
				Files: input.Files, Remove: input.Remove,
			})
		}
	}
	if !opts.NoDocs {
		docs, err := harvestDocs(repo, run, name)
		if err != nil {
			return RecordResult{}, err
		}
		examples = len(docs)
		for _, c := range docs {
			addCase(c)
		}
	}
	if !opts.NoTraps {
		traps := Traps()
		trapCount = len(traps)
		for _, c := range traps {
			addCase(c)
		}
	}
	noArgs := 0
	if len(cases) == 0 {
		cases = []Case{{Name: "no-args"}}
		noArgs = 1
	}
	seen := map[string]int{}
	for i := range cases {
		base := cases[i].Name
		seen[base]++
		if seen[base] > 1 {
			cases[i].Name = fmt.Sprintf("%s-%d", base, seen[base])
		}
	}

	var unstable = []string{}
	timedOut := []string{}
	var recorded []Case
	for i := range cases {
		first, err := RunOneWith(repo, run, cases[i], RunOptions{
			Timeout: timeout, FreshBase: freshBase, Effects: effects, FloatFiles: floatFiles,
			Pin: pin, PinDir: pinDir, Sandbox: opts.Sandbox,
		})
		if err != nil {
			return RecordResult{}, err
		}
		second, err := RunOneWith(repo, run, cases[i], RunOptions{
			Timeout: timeout, FreshBase: freshBase, Effects: effects, FloatFiles: floatFiles,
			Pin: pin, PinDir: pinDir, Sandbox: opts.Sandbox,
		})
		if err != nil {
			return RecordResult{}, err
		}
		first.Stdout = NormalizeText(first.Stdout, normalize, custom)
		first.Stderr = NormalizeText(first.Stderr, normalize, custom)
		first.Effects = NormalizeText(first.Effects, normalize, custom)
		second.Stdout = NormalizeText(second.Stdout, normalize, custom)
		second.Stderr = NormalizeText(second.Stderr, normalize, custom)
		second.Effects = NormalizeText(second.Effects, normalize, custom)
		unstableCase := !sameRun(first, second)
		if first.TimedOut || second.TimedOut {
			timedOut = append(timedOut, cases[i].Name)
			continue
		}
		if unstableCase {
			unstable = append(unstable, cases[i].Name)
		}
		cases[i].Expect = Expect{
			Exit: first.Exit, Stdout: first.Stdout, Stderr: first.Stderr,
			Files: first.Files, Removed: first.Removed, Effects: first.Effects, Unstable: unstableCase,
		}
		recorded = append(recorded, cases[i])
	}
	if len(recorded) == 0 {
		return RecordResult{}, errors.New("所有用例都超时；没有可录制的行为")
	}
	cases = recorded
	config := &Config{
		Schema: Schema, Name: name, Run: run, Normalize: normalize,
		Normalizers: custom, TimeoutSecs: timeout, Fresh: fresh,
		FloatTolerance: floatTolerance, FloatFiles: floatFiles, Effects: effects, Pin: pin,
	}
	for _, c := range cases {
		config.Recorded = append(config.Recorded, c.Name)
	}
	if err := WriteCases(repo, cases); err != nil {
		return RecordResult{}, err
	}
	if err := SaveConfig(repo, config); err != nil {
		return RecordResult{}, err
	}
	return RecordResult{
		Schema: "golang-anything/app-record@1", Repo: repo, Name: name, Run: run,
		Cases: len(cases), Unstable: unstable, Config: ConfigPath(repo),
		CasesFile: filepath.Join(casesDir, "cases.jsonl"),
		Dir:       repo, Examples: examples, Inputs: inputCount, Traps: trapCount,
		TrapsDropped: 0, Noisy: unstable, Noise: []any{}, TimedOut: timedOut,
		Recorded: config.Recorded, Stale: []string{}, Kept: []string{},
		NoArgs: noArgs, SkippedExamples: []string{},
	}, nil
}

func sameRun(a, b RunResult) bool {
	if a.Exit != b.Exit || a.TimedOut != b.TimedOut || a.Stdout != b.Stdout || a.Stderr != b.Stderr || a.Effects != b.Effects {
		return false
	}
	if len(a.Files) != len(b.Files) || len(a.Removed) != len(b.Removed) {
		return false
	}
	for k, v := range a.Files {
		if b.Files[k] != v {
			return false
		}
	}
	ar := append([]string(nil), a.Removed...)
	br := append([]string(nil), b.Removed...)
	sort.Strings(ar)
	sort.Strings(br)
	return strings.Join(ar, "\x00") == strings.Join(br, "\x00")
}

func mergeFloatSettings(existing *Config, opts RecordOptions, repo string) (*float64, map[string]string, error) {
	var tolerance *float64
	if opts.FloatTolerance != nil {
		value := *opts.FloatTolerance
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value >= 1 {
			return nil, nil, fmt.Errorf("--float-tolerance 必须至少为 0 且小于 1（例如 1e-9），不是 %v", value)
		}
		if value > 0 {
			tolerance = &value
		}
	} else if existing != nil {
		tolerance = existing.FloatTolerance
	}
	files := map[string]string{}
	if existing != nil {
		for path, format := range existing.FloatFiles {
			files[path] = format
		}
	}
	if len(opts.FloatFiles) > 0 {
		files = map[string]string{}
		for _, spec := range opts.FloatFiles {
			path, format, ok := strings.Cut(spec, "=")
			if !ok {
				// 允许路径本身带 =，从右侧找格式。
				idx := strings.LastIndex(spec, "=")
				if idx <= 0 {
					return nil, nil, fmt.Errorf("--float-file %q：请使用 PATH=f32le 或 PATH=f64le", spec)
				}
				path, format = spec[:idx], spec[idx+1:]
			}
			format = strings.ToLower(strings.TrimSpace(format))
			if format != "f32le" && format != "f64le" {
				return nil, nil, fmt.Errorf("--float-file %q：格式必须是 f32le 或 f64le", spec)
			}
			files[filepath.ToSlash(strings.TrimSpace(path))] = format
		}
	}
	if len(files) == 0 {
		files = nil
	}
	return tolerance, files, nil
}

func inferName(run []string) string {
	interpreters := map[string]bool{
		"python": true, "python3": true, "python3.12": true, "node": true, "nodejs": true,
		"java": true, "ruby": true, "php": true, "dotnet": true, "pwsh": true, "go": true,
	}
	if len(run) == 0 {
		return "app"
	}
	base := filepath.Base(run[0])
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if !interpreters[strings.ToLower(stem)] {
		return stem
	}
	for _, word := range run[1:] {
		if strings.HasPrefix(word, "-") {
			continue
		}
		return strings.TrimSuffix(filepath.Base(word), filepath.Ext(word))
	}
	return "app"
}
