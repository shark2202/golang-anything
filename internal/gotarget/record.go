package gotarget

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang-anything/internal/cases"
	"golang-anything/internal/drivers"
	langpkg "golang-anything/internal/lang"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// RecordOptions 调整 record 运行原始程序的方式。
type RecordOptions struct {
	Runs           int
	Count          int
	Inputs         string
	FloatTolerance float64
	Timeout        time.Duration
	Python         string
	Java           string
	Javac          string
	Node           string
	Ruby           string
	Clang          string
	Php            string
	Pwsh           string
	Kotlin         string
	Dotnet         string
}

// RecordResult 汇总一次录制。
type RecordResult struct {
	Cases     int
	Wildcards int
	Unstable  []string
}

// Record 生成用例，把原始程序跑两遍，保存一致的结果。两次
// 运行结果不一致的值会变成通配符并列出，让哈希顺序或时钟差异
// 可见，而不是被静默固定。
func Record(portDir string, opts RecordOptions) (RecordResult, error) {
	var res RecordResult
	// 驱动以 work 为工作目录运行，拼进 work 的路径会再相对 work 解析一次，
	// 所以这里先把端口目录变成绝对路径。
	portDir, err := filepath.Abs(portDir)
	if err != nil {
		return res, err
	}
	m, err := ReadManifest(portDir)
	if err != nil {
		return res, err
	}
	work := filepath.Join(portDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	calls := cases.Generate(m.Functions, opts.Count)
	if opts.Inputs != "" {
		extra, err := cases.ReadCalls(opts.Inputs)
		if err != nil {
			return res, fmt.Errorf("--inputs：%w", err)
		}
		calls = append(calls, extra...)
	}
	if len(calls) == 0 {
		return res, fmt.Errorf("%s 中没有可桥接的函数", m.Unit)
	}
	casesIn := filepath.Join(work, "cases-in.jsonl")
	var in bytes.Buffer
	if err := cases.WriteCalls(&in, calls); err != nil {
		return res, err
	}
	if err := os.WriteFile(casesIn, in.Bytes(), 0o644); err != nil {
		return res, err
	}

	runs := opts.Runs
	if runs < 1 {
		runs = 2
	}
	recorded := make([][]cases.Recorded, 0, runs)
	for i := 0; i < runs; i++ {
		out := filepath.Join(work, fmt.Sprintf("run%d.jsonl", i+1))
		if err := runDriver(m, work, casesIn, out, opts); err != nil {
			return res, err
		}
		f, err := os.Open(out)
		if err != nil {
			return res, err
		}
		recs, err := cases.ReadRecorded(f)
		f.Close()
		if err != nil {
			return res, err
		}
		if len(recs) != len(calls) {
			return res, fmt.Errorf("驱动写了 %d 条用例，期望 %d 条", len(recs), len(calls))
		}
		recorded = append(recorded, recs)
	}

	lines := make([][]byte, 0, len(calls))
	for i, call := range calls {
		base := recorded[0][i]
		args := make([]any, len(base.Args))
		for j, a := range base.Args {
			args[j] = cases.Normalize(a)
		}
		unstable := false
		for _, run := range recorded[1:] {
			if !sameRun(base, run[i]) {
				unstable = true
				break
			}
		}
		var line []byte
		if unstable {
			res.Wildcards++
			res.Unstable = append(res.Unstable, call.Fn)
			line, _ = json.Marshal(map[string]any{
				"fn":   call.Fn,
				"args": cases.Encode(args),
				"ok":   map[string]any{"$any": true},
			})
		} else {
			entry := map[string]any{"fn": call.Fn, "args": cases.Encode(args)}
			if base.Err != nil {
				entry["err"] = *base.Err
			} else {
				entry["ok"] = json.RawMessage(base.OK)
			}
			line, _ = json.Marshal(entry)
		}
		lines = append(lines, line)
	}
	var out bytes.Buffer
	for _, line := range lines {
		out.Write(line)
		out.WriteByte('\n')
	}
	casesPath := filepath.Join(portDir, "cases.jsonl")
	if err := os.WriteFile(casesPath, out.Bytes(), 0o644); err != nil {
		return res, err
	}
	res.Cases = len(calls)

	srcHash, err := SourceHash(m)
	if err != nil {
		return res, err
	}
	casesHashValue, count, err := CasesHash(casesPath, 0)
	if err != nil {
		return res, err
	}
	rf := model.RecordedFrom{
		Schema:         "golang-anything/recorded-from@1",
		Lang:           m.Lang,
		Unit:           m.Unit,
		SourceHash:     srcHash,
		CasesHash:      casesHashValue,
		Cases:          count,
		FloatTolerance: opts.FloatTolerance,
		RecordedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	b, err := json.MarshalIndent(rf, "", "  ")
	if err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(portDir, "recorded-from.json"), append(b, '\n'), 0o644); err != nil {
		return res, err
	}
	return res, nil
}

func sameRun(a, b cases.Recorded) bool {
	if (a.Err == nil) != (b.Err == nil) {
		return false
	}
	if a.Err != nil {
		return *a.Err == *b.Err
	}
	if !a.HasOK() || !b.HasOK() {
		return false
	}
	ok, _ := cases.Equal(a.Result(), b.Result(), 0)
	return ok
}

func runDriver(m model.Manifest, work, casesIn, out string, opts RecordOptions) error {
	switch m.Lang {
	case model.Python:
		driver := filepath.Join(work, "record_driver.py")
		if err := os.WriteFile(driver, []byte(drivers.PythonRecord), 0o644); err != nil {
			return err
		}
		cmd := exec.Command(pythonBin(opts.Python), driver, m.SourceRoot, m.Module, casesIn, out)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1", "CI=1")
		output, err := proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("Python 驱动失败：%w\n%s", err, tail(output, 30))
		}
		return nil
	case model.Java:
		driverDir := filepath.Join(work, "java")
		classes := filepath.Join(driverDir, "classes")
		if err := os.MkdirAll(classes, 0o755); err != nil {
			return err
		}
		driver := filepath.Join(driverDir, "RecordDriver.java")
		if err := os.WriteFile(driver, []byte(drivers.JavaRecord), 0o644); err != nil {
			return err
		}
		sources, err := javaSources(m.SourceRoot)
		if err != nil {
			return err
		}
		sources = append(sources, driver)
		javaBinPath, javacBin := opts.Java, opts.Javac
		if javaBinPath == "" || javacBin == "" {
			if j, c, ok := proc.FindJava(); ok {
				if javaBinPath == "" {
					javaBinPath = j
				}
				if javacBin == "" {
					javacBin = c
				}
			}
		}
		javac := javacBin
		if javac == "" {
			javac = "javac"
		}
		cmd := exec.Command(javac, append([]string{"-d", classes, "-encoding", "UTF-8"}, sources...)...)
		cmd.Dir = work
		output, err := proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("javac 失败：%w\n%s", err, tail(output, 30))
		}
		java := javaBinPath
		if java == "" {
			java = "java"
		}
		cmd = exec.Command(java, "-Dfile.encoding=UTF-8", "-cp", classes, "RecordDriver", m.Module, casesIn, out)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "CI=1")
		output, err = proc.Run(cmd, opts.Timeout)
		if err != nil {
			return fmt.Errorf("Java 驱动失败：%w\n%s", err, tail(output, 30))
		}
		return nil
	}
	return langpkg.Record(m.Lang, work, m, casesIn, out, langpkg.Options{
		Timeout: opts.Timeout,
		Node:    opts.Node,
		Ruby:    opts.Ruby,
		Clang:   opts.Clang,
		Php:     opts.Php,
		Pwsh:    opts.Pwsh,
		Kotlin:  opts.Kotlin,
		Dotnet:  opts.Dotnet,
	})
}

func pythonBin(preferred string) string {
	if preferred != "" {
		return preferred
	}
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	return "python"
}

func javaSources(root string) ([]string, error) {
	var out []string
	skip := map[string]bool{
		".git": true, "target": true, "build": true, "out": true, ".gradle": true,
		"node_modules": true, WorkDir: true, "classes": true,
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".java") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

func sourceExt(l model.Lang, ext string) bool {
	switch l {
	case model.Python:
		return ext == ".py"
	case model.Java:
		return ext == ".java"
	case model.Ts:
		switch ext {
		case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
			return true
		}
	case model.Ruby:
		return ext == ".rb"
	}
	return false
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// SourceHash 计算单元所在目录中原始文件的指纹。
func SourceHash(m model.Manifest) (string, error) {
	unit := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	dir := filepath.Dir(unit)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := filepath.Ext(e.Name())
		if sourceExt(m.Lang, ext) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	h := fnv.New64a()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		h.Write(b)
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum64()), nil
}

// CasesHash 对 cases.jsonl 的前 n 行（n 为 0 时全部）取哈希，并返回
// 文件中的行数。
func CasesHash(path string, n int) (string, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := fnv.New64a()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	count := 0
	for sc.Scan() {
		count++
		if n > 0 && count > n {
			continue
		}
		h.Write(sc.Bytes())
		h.Write([]byte{'\n'})
	}
	if err := sc.Err(); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", h.Sum64()), count, nil
}
