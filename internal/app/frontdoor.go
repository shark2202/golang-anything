package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FrontDoorOptions 配置 Go 前门生成。
type FrontDoorOptions struct {
	Repo    string
	NoCheck bool
	Force   bool
	// Library 生成一个可导入的 Go 包而不是可执行文件；用于以库形式使用、
	// 没有 main 入口的仓库。HTTP 录制不支持库模式。
	Library bool
	// Commands 是调用者给定的前门子命令；非空时跳过从录制推断。
	Commands []string
}

// FrontDoorResult 是前门生成和回放的结果。
type FrontDoorResult struct {
	Schema string        `json:"schema"`
	Repo   string        `json:"repo"`
	Main   string        `json:"main"`
	Binary string        `json:"binary"`
	Replay *ReplayResult `json:"replay"`

	// rust-anything FrontDoorOutcome 的同名字段。
	Dir      string         `json:"dir"`
	Commands []string       `json:"commands"`
	Routes   []string       `json:"routes"`
	Api      []any          `json:"api"`
	Flags    map[string]any `json:"flags"`
	Files    []string       `json:"files"`
	// Notes 是生成前门的说明（rust FrontDoorOutcome.notes）。
	Notes []string `json:"notes,omitempty"`
}

// FrontDoor 生成 go/app：CLI 原样转发，HTTP 反向代理到原程序。
// 这是“先有前门、再逐单元接线”的起点；未接线的命令仍然回退到原程序。
func FrontDoor(opts FrontDoorOptions) (FrontDoorResult, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return FrontDoorResult{}, err
	}
	config, err := LoadConfig(repo)
	if err != nil {
		return FrontDoorResult{}, err
	}
	if err := ensureRepo(repo); err != nil {
		return FrontDoorResult{}, err
	}
	if IsLifted(repo) {
		return FrontDoorResult{}, errors.New("go/app 已 lift 成纯 Go；不要重新生成前门")
	}
	if config == nil || len(config.Run) == 0 {
		return FrontDoorResult{}, errors.New("没有录制命令；先运行 app record")
	}
	if opts.Library && config.HTTP != nil {
		return FrontDoorResult{}, errors.New("--library 只支持 CLI 录制；HTTP 应用请使用可执行前门")
	}
	dir := filepath.Join(repo, "go", "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return FrontDoorResult{}, err
	}
	if opts.Library {
		for _, name := range []string{"wired.go", "wired_impl.go"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return FrontDoorResult{}, fmt.Errorf("--library 不能与现有的 %s 共存；先移除 wire 生成的文件", name)
			}
		}
	}
	mainPath := filepath.Join(dir, "main.go")
	libPath := filepath.Join(dir, "frontdoor.go")
	runLiteral := quoteList(config.Run)
	repoLiteral := strconv.Quote(repo)
	var source, targetPath, otherPath string
	if opts.Library {
		source = fmt.Sprintf(libraryFrontDoorSource, runLiteral, repoLiteral)
		targetPath, otherPath = libPath, mainPath
	} else if config.HTTP != nil {
		source = fmt.Sprintf(httpFrontDoorSource, runLiteral, repoLiteral, quoteList(config.HTTP.Args), config.HTTP.Port)
		targetPath, otherPath = mainPath, libPath
	} else {
		source = fmt.Sprintf(cliFrontDoorSource, runLiteral, repoLiteral)
		targetPath, otherPath = mainPath, libPath
	}
	if old, err := os.ReadFile(targetPath); err == nil && string(old) != source && !opts.Force {
		return FrontDoorResult{}, fmt.Errorf("%s 已存在且内容不同；确认后使用 --force", targetPath)
	}
	if err := os.WriteFile(targetPath, []byte(source), 0o644); err != nil {
		return FrontDoorResult{}, err
	}
	if old, err := os.ReadFile(otherPath); err == nil && strings.Contains(string(old), "由 golang-anything app front-door") {
		_ = os.Remove(otherPath)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module golang-anything.local/app\n\ngo 1.22\n"), 0o644); err != nil {
		return FrontDoorResult{}, err
	}
	if !opts.Library {
		if err := os.WriteFile(filepath.Join(dir, "journal.go"), []byte(journalSource), 0o644); err != nil {
			return FrontDoorResult{}, err
		}
	}
	if !opts.Library {
		if err := ensureWired(dir, nil, nil, nil); err != nil {
			return FrontDoorResult{}, err
		}
	}
	binary := filepath.Join(dir, "app")
	// CLI 前门的 commands/flags 从成功录制的用例推断（rust 的 infer_cli）；
	// HTTP 应用没有子命令，只报告 routes。
	commands, flags := []string{}, map[string]map[string]CLIFlag{}
	if config.HTTP == nil {
		if cases, err := ReadCases(repo); err == nil {
			commands, flags = inferCLI(cases)
		}
	}
	if len(opts.Commands) > 0 && config.HTTP == nil {
		seen := map[string]bool{}
		commands = nil
		for _, name := range opts.Commands {
			for _, part := range strings.Split(name, ",") {
				part = strings.TrimSpace(part)
				if part == "" || seen[part] {
					continue
				}
				seen[part] = true
				commands = append(commands, part)
			}
		}
		sort.Strings(commands)
	}
	flagMap := make(map[string]any, len(flags))
	for name, group := range flags {
		flagMap[name] = group
	}
	result := FrontDoorResult{Schema: "golang-anything/app-front-door@1", Repo: repo, Main: targetPath, Binary: binary,
		Dir: dir, Api: []any{}, Flags: flagMap, Files: []string{}, Routes: []string{}, Commands: commands}
	if config.HTTP != nil {
		if cases, err := readHTTPCases(repo); err == nil {
			seen := map[string]bool{}
			for _, c := range cases {
				method := c.Request.Method
				if method == "" {
					method = "GET"
				}
				route := method + " " + c.Request.Path
				if !seen[route] {
					seen[route] = true
					result.Routes = append(result.Routes, route)
				}
			}
		}
	}
	for _, p := range []string{targetPath, filepath.Join(dir, "go.mod"),
		filepath.Join(dir, "wired.go"), filepath.Join(dir, "wired_impl.go"),
		filepath.Join(dir, "journal.go")} {
		if _, err := os.Stat(p); err == nil {
			result.Files = append(result.Files, p)
		}
	}
	if opts.Library {
		result.Binary = ""
	}
	if opts.NoCheck {
		return result, nil
	}
	if opts.Library {
		cmd := exec.Command("go", "build", "./...")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return result, fmt.Errorf("构建 go/app 库失败：%v\n%s", err, out)
		}
		return result, nil
	}
	cmd := exec.Command("go", "build", "-o", binary, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return result, fmt.Errorf("构建 go/app 失败：%v\n%s", err, out)
	}
	replay, err := Replay(ReplayOptions{Repo: repo, Build: []string{binary}})
	if err != nil {
		return result, err
	}
	result.Replay = &replay
	return result, nil
}

func quoteList(words []string) string {
	out := make([]string, len(words))
	for i, word := range words {
		out[i] = strconv.Quote(word)
	}
	return strings.Join(out, ", ")
}

// CLIFlag 是从录制用例推断出的一个选项（rust 的 front_door::Flag）。
type CLIFlag struct {
	Long       string `json:"long,omitempty"`
	Short      string `json:"short,omitempty"`
	TakesValue bool   `json:"takes_value"`
}

// isCLIWord 报告参数是否像一个子命令：首字母开头，其余是字母/数字/`-`/`_`
// （rust 的 app::is_word）。
func isCLIWord(arg string) bool {
	if arg == "" {
		return false
	}
	for i, r := range arg {
		if i == 0 {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
				return false
			}
			continue
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// inferCLI 从成功录制（exit 0）的用例推断前门的子命令与选项。命令按字母序；
// 没有子命令时选项归在空名字下，与 rust 的 infer_cli 一致。
func inferCLI(cases []Case) ([]string, map[string]map[string]CLIFlag) {
	commandSet := map[string]bool{}
	for _, c := range cases {
		if c.Expect.Exit != 0 || len(c.Args) == 0 {
			continue
		}
		if isCLIWord(c.Args[0]) {
			commandSet[c.Args[0]] = true
		}
	}
	flags := map[string]map[string]CLIFlag{}
	for _, c := range cases {
		if c.Expect.Exit != 0 {
			continue
		}
		key := ""
		rest := c.Args
		if len(c.Args) > 0 && commandSet[c.Args[0]] {
			key, rest = c.Args[0], c.Args[1:]
		} else if len(commandSet) > 0 {
			continue
		}
		entry := flags[key]
		if entry == nil {
			entry = map[string]CLIFlag{}
			flags[key] = entry
		}
		for _, arg := range rest {
			if arg == "--" {
				break
			}
			if strings.HasPrefix(arg, "--") {
				name, takes := arg[2:], false
				if n, _, ok := strings.Cut(name, "="); ok {
					name, takes = n, true
				}
				if !validCLIFlagName(name) {
					continue
				}
				id := name
				if name == "args" {
					id = "flag-args"
				}
				f := entry[id]
				f.Long = name
				f.TakesValue = f.TakesValue || takes
				entry[id] = f
			} else if strings.HasPrefix(arg, "-") && len(arg) == 2 {
				c := rune(arg[1])
				if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
					id := "short-" + string(c)
					f := entry[id]
					f.Short = string(c)
					entry[id] = f
				}
			}
		}
	}
	commands := make([]string, 0, len(commandSet))
	for command := range commandSet {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	return commands, flags
}

func validCLIFlagName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

const libraryFrontDoorSource = `// 由 golang-anything app front-door --library 生成；可导入的 Go 包。
package app

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

var run = []string{%s}
var repo = %s

// Run 以 args 调用原程序，stdin/stdout/stderr 由调用方提供，返回退出码。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(run) == 0 {
		fmt.Fprintln(stderr, "golang-anything: empty run command")
		return 2
	}
	words := make([]string, 0, len(run)-1+len(args))
	for _, word := range run[1:] {
		words = append(words, resolve(word))
	}
	words = append(words, args...)
	cmd := exec.Command(resolve(run[0]), words...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	if logPath := os.Getenv("GOLANG_ANYTHING_FALLBACK_LOG"); logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.WriteString("fallback\n")
			_ = f.Close()
		}
	}
	err := cmd.Run()
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	fmt.Fprintln(stderr, err)
	return 1
}

func resolve(word string) string {
	if len(word) > 0 && word[0] == '-' {
		return word
	}
	path := filepath.Join(repo, word)
	if _, err := os.Stat(path); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	return word
}
`

const cliFrontDoorSource = `// 由 golang-anything app front-door 生成；未接线的命令回退到原程序。
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

var run = []string{%s}
var repo = %s

func resolve(word string) string {
	if len(word) > 0 && word[0] == '-' {
		return word
	}
	path := filepath.Join(repo, word)
	if _, err := os.Stat(path); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	return word
}

func main() {
	if len(run) == 0 {
		fmt.Fprintln(os.Stderr, "golang-anything: empty run command")
		os.Exit(2)
	}
	if handled, code := runWired(os.Args[1:]); handled {
		os.Exit(code)
	}
	if os.Getenv("GOLANG_ANYTHING_NO_FALLBACK") != "" {
		fmt.Fprintln(os.Stderr, "golang-anything: unhandled command; fallback disabled")
		os.Exit(2)
	}
	args := make([]string, 0, len(run)-1+len(os.Args)-1)
	for _, word := range run[1:] {
		args = append(args, resolve(word))
	}
	args = append(args, os.Args[1:]...)
	cmd := exec.Command(resolve(run[0]), args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if logPath := os.Getenv("GOLANG_ANYTHING_FALLBACK_LOG"); logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.WriteString("fallback\n")
			_ = f.Close()
		}
	}
	err := cmd.Run()
	status := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			status = exit.ExitCode()
		} else {
			status = 1
		}
	}
	gaJournalCLI(os.Args[1:], status)
	if err == nil {
		return
	}
	if exit, ok := err.(*exec.ExitError); ok {
		os.Exit(exit.ExitCode())
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
`

const httpFrontDoorSource = `// 由 golang-anything app front-door 生成；HTTP 请求代理到原程序。
package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var run = []string{%s}
var repo = %s
var httpArgs = []string{%s}
var fixedPort = %d

func resolve(word string) string {
	if len(word) > 0 && word[0] == '-' {
		return word
	}
	path := filepath.Join(repo, word)
	if _, err := os.Stat(path); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	return word
}

func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func main() {
	listen, _ := strconv.Atoi(os.Getenv("PORT"))
	if listen == 0 {
		fmt.Fprintln(os.Stderr, "golang-anything: PORT is required")
		os.Exit(2)
	}
	upstream := fixedPort
	if upstream == 0 {
		upstream = freePort()
	}
	words := append(append([]string{}, run...), httpArgs...)
	for i := range words {
		words[i] = strings.ReplaceAll(words[i], "{port}", strconv.Itoa(upstream))
		words[i] = resolve(words[i])
	}
	cmd := exec.Command(words[0], words[1:]...)
	cmd.Env = append(os.Environ(), "PORT="+strconv.Itoa(upstream))
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()
	deadline := time.Now().Add(60 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%%d", upstream), 200*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "golang-anything: original server did not open its port")
			os.Exit(1)
		}
		time.Sleep(100 * time.Millisecond)
	}
	target, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%%d", upstream))
	proxy := httputil.NewSingleHostReverseProxy(target)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wiredHTTP(w, r) {
			return
		}
		if os.Getenv("GOLANG_ANYTHING_NO_FALLBACK") != "" {
			http.Error(w, "golang-anything: unhandled route; fallback disabled", 502)
			return
		}
		if logPath := os.Getenv("GOLANG_ANYTHING_FALLBACK_LOG"); logPath != "" {
			if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
				_, _ = f.WriteString("fallback\n")
				_ = f.Close()
			}
		}
		sw := &gaStatusWriter{ResponseWriter: w}
		proxy.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = 200
		}
		gaJournalHTTP(r.Method, r.URL.RequestURI(), status)
	})
	srv := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%%d", listen), Handler: handler}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`

const journalSource = `// 由 golang-anything app front-door 生成；前门回退时写一条 journal。
// obligations fallbacks 读取这个文件；没有设置环境变量时不写任何东西。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
)

const gaJournalMaxFile = 1 << 20
const gaJournalMaxLine = 64 << 10

func gaJournalPath() string {
	for _, key := range []string{"GOLANG_ANYTHING_FALLBACK_JOURNAL", "RUST_ANYTHING_FALLBACK_JOURNAL"} {
		if path := os.Getenv(key); path != "" {
			return path
		}
	}
	return ""
}

func gaFNV(data []byte) uint64 {
	var h uint64 = 0xcbf29ce484222325
	for _, b := range data {
		h ^= uint64(b)
		h *= 0x100000001b3
	}
	return h
}

func gaJournalWrite(line []byte) {
	path := gaJournalPath()
	if path == "" {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() >= gaJournalMaxFile {
		return
	}
	if len(line) > gaJournalMaxLine {
		digest := gaFNV(line)
		line = []byte(fmt.Sprintf("{\"v\":1,\"kind\":\"skipped\",\"bytes\":%d,\"fnv\":\"%016x\"}", len(line), digest))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

func gaJournalCLI(args []string, status int) {
	entry := struct {
		V      int      ` + "`json:\"v\"`" + `
		Kind   string   ` + "`json:\"kind\"`" + `
		Args   []string ` + "`json:\"args\"`" + `
		Status int      ` + "`json:\"status\"`" + `
	}{1, "cli", args, status}
	line, err := json.Marshal(entry)
	if err == nil {
		gaJournalWrite(line)
	}
}

func gaJournalHTTP(method, path string, status int) {
	entry := struct {
		V      int    ` + "`json:\"v\"`" + `
		Kind   string ` + "`json:\"kind\"`" + `
		Method string ` + "`json:\"method\"`" + `
		Path   string ` + "`json:\"path\"`" + `
		Status int    ` + "`json:\"status\"`" + `
	}{1, "http", method, path, status}
	line, err := json.Marshal(entry)
	if err == nil {
		gaJournalWrite(line)
	}
}

type gaStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *gaStatusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *gaStatusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(body)
}

func (w *gaStatusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *gaStatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
`

type wiringConfig struct {
	Commands []string        `json:"commands,omitempty"`
	Routes   []string        `json:"routes,omitempty"`
	Handlers []wiringHandler `json:"handlers,omitempty"`
}

// wiringHandler 是持久化到 wiring.json 的 handler 绑定，用于重新生成分发。
type wiringHandler struct {
	Kind    string `json:"kind"`
	Command string `json:"command,omitempty"`
	Method  string `json:"method,omitempty"`
	Path    string `json:"path,omitempty"`
	Func    string `json:"func"`
	Import  string `json:"import"`
	Replace string `json:"replace"`
}

func loadWiring(dir string) wiringConfig {
	var w wiringConfig
	if b, err := os.ReadFile(filepath.Join(dir, "wiring.json")); err == nil {
		_ = json.Unmarshal(b, &w)
	}
	return w
}

func ensureWired(dir string, commands, routes []string, adapter *UnitAdapter) error {
	w := loadWiring(dir)
	seen := map[string]bool{}
	for _, x := range w.Commands {
		seen["c\x00"+x] = true
	}
	for _, x := range commands {
		if x != "" && !seen["c\x00"+x] {
			w.Commands = append(w.Commands, x)
			seen["c\x00"+x] = true
		}
	}
	seen = map[string]bool{}
	for _, x := range w.Routes {
		seen["r\x00"+x] = true
	}
	for _, x := range routes {
		if x != "" && !seen["r\x00"+x] {
			w.Routes = append(w.Routes, x)
			seen["r\x00"+x] = true
		}
	}
	if adapter != nil {
		replace := ""
		if rel, err := filepath.Rel(dir, adapter.ModuleRoot); err == nil {
			replace = filepath.ToSlash(rel)
		}
		for _, handler := range adapter.Handlers {
			w.Handlers = upsertWiringHandler(w.Handlers, wiringHandler{
				Kind: handler.Kind, Command: handler.Command, Method: handler.Method,
				Path: handler.Path, Func: handler.Func, Import: adapter.ImportPath, Replace: replace,
			})
		}
	}
	if err := writeWiring(dir, w); err != nil {
		return err
	}
	needFallback := wiresNeedFallback(w)
	if err := writeWiredFile(dir, w, needFallback); err != nil {
		return err
	}
	if needFallback {
		if err := ensureWiredImpl(dir); err != nil {
			return err
		}
	}
	return syncAppGoMod(dir, w)
}

func upsertWiringHandler(handlers []wiringHandler, next wiringHandler) []wiringHandler {
	key := next.Kind + "\x00" + next.Command + "\x00" + next.Method + " " + next.Path
	for i := range handlers {
		current := handlers[i]
		if current.Kind+"\x00"+current.Command+"\x00"+current.Method+" "+current.Path == key {
			handlers[i] = next
			return handlers
		}
	}
	return append(handlers, next)
}

func wiresNeedFallback(w wiringConfig) bool {
	commands := map[string]bool{}
	routes := map[string]bool{}
	for _, handler := range w.Handlers {
		switch handler.Kind {
		case AdapterCLI:
			commands[handler.Command] = true
		case AdapterHTTP:
			routes[handler.Method+" "+handler.Path] = true
		}
	}
	for _, command := range w.Commands {
		if !commands[command] {
			return true
		}
	}
	for _, route := range w.Routes {
		method, path, err := parseRoute(route)
		if err != nil || !routes[method+" "+path] {
			return true
		}
	}
	return false
}

func ensureWiredImpl(dir string) error {
	impl := filepath.Join(dir, "wired_impl.go")
	if _, err := os.Stat(impl); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	stub := `// 由 golang-anything 生成；在这里调用已移植的单元。
package main

import (
	"io"
	"net/http"
)

func handleWired(command string, args []string, stdin io.Reader, stdout, stderr io.Writer) (bool, int) {
	// TODO: 调用单元；处理返回 true 和退出码。
	return false, 0
}

func handleWiredHTTP(w http.ResponseWriter, r *http.Request) bool {
	// TODO: 调用单元；处理返回 true。
	return false
}
`
	return os.WriteFile(impl, []byte(stub), 0o644)
}

func writeWiring(dir string, w wiringConfig) error {
	b, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "wiring.json"), append(b, '\n'), 0o644)
}
