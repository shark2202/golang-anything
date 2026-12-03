package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// docs 示例扫描：README.md 和 docs/**/*.md 中带 shell 标记的围栏代码块里，
// 调用被录制程序的行会变成额外用例。只读取，不修改文档。
//
// 只接受简单的单条命令：带管道、重定向、命令连接或命令替换的行会跳过，
// 因为录制用例只能重放 argv，不能重放 shell 语义。

var shellInfos = map[string]bool{
	"sh": true, "bash": true, "shell": true, "zsh": true, "fish": true,
	"console": true, "terminal": true, "shell-session": true,
	"sh-session": true, "bash-session": true, "zsh-session": true,
	"command": true, "commands": true,
}

type docCommand struct {
	text string
	line int
}

// harvestDocs 扫描仓库的 Markdown 围栏代码块和 .sh 文件，把调用被录制程序的
// 行变成用例（rust 的 find_examples/scan_examples）。
func harvestDocs(repo string, run []string, name string) ([]Case, error) {
	files, err := exampleFiles(repo)
	if err != nil {
		return nil, err
	}
	target := docTargetFor(run, name)
	var cases []Case
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(repo, path)
		if err != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		ext := strings.ToLower(filepath.Ext(path))
		var commands []docCommand
		if ext == ".md" || ext == ".markdown" {
			commands = fencedShellCommands(string(b))
		} else {
			commands = commandsFromBlock(strings.Split(string(b), "\n"), 1)
		}
		perLine := map[int]int{}
		for _, command := range commands {
			args, ok := target.match(command.text)
			if !ok {
				continue
			}
			perLine[command.line]++
			suffix := ""
			if n := perLine[command.line]; n > 1 {
				suffix = fmt.Sprintf("-%d", n)
			}
			cases = append(cases, Case{
				Name: fmt.Sprintf("docs-%s-%d%s", docName(rel), command.line, suffix),
				Args: args,
			})
		}
	}
	return cases, nil
}

func docName(rel string) string {
	rel = strings.TrimSuffix(rel, filepath.Ext(rel))
	rel = filepath.ToSlash(rel)
	return strings.ReplaceAll(rel, "/", "-")
}

// fencedShellCommands 返回所有 shell 围栏代码块中的单条命令。
func fencedShellCommands(text string) []docCommand {
	lines := strings.Split(text, "\n")
	var out []docCommand
	inFence := false
	shell := false
	var fenceChar byte
	fenceLen := 0
	var block []string
	blockStart := 0
	for i, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if !inFence {
			char, n, info, ok := fenceOpen(trimmed)
			if !ok {
				continue
			}
			inFence, shell, fenceChar, fenceLen = true, isShellInfo(info), char, n
			block = nil
			blockStart = i + 1
			continue
		}
		if fenceClose(trimmed, fenceChar, fenceLen) {
			if shell {
				out = append(out, commandsFromBlock(block, blockStart)...)
			}
			inFence = false
			continue
		}
		block = append(block, line)
	}
	return out
}

func fenceOpen(trimmed string) (byte, int, string, bool) {
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, "", false
	}
	char := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == char {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	return char, n, strings.TrimSpace(trimmed[n:]), true
}

func fenceClose(trimmed string, char byte, n int) bool {
	if len(trimmed) < n {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != char {
			return false
		}
	}
	return len(trimmed) >= n
}

func isShellInfo(info string) bool {
	fields := strings.Fields(info)
	if len(fields) == 0 {
		return false
	}
	tag := strings.ToLower(strings.Trim(fields[0], "{},"))
	tag = strings.TrimPrefix(tag, ".")
	tag = strings.TrimPrefix(tag, "language-")
	return shellInfos[tag]
}

// commandsFromBlock 合并续行、去掉提示符和注释，留下简单的单条命令。
func commandsFromBlock(lines []string, startLine int) []docCommand {
	var out []docCommand
	var pending strings.Builder
	pendingLine := 0
	flush := func() {
		command := strings.TrimSpace(pending.String())
		pending.Reset()
		if command == "" {
			return
		}
		if !simpleShellCommand(command) {
			return
		}
		out = append(out, docCommand{text: command, line: pendingLine})
	}
	for offset, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "$ "):
			flush()
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "$ "))
		case trimmed == "$":
			flush()
			continue
		case strings.HasPrefix(trimmed, "> ") && pending.Len() > 0:
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "> "))
		}
		trimmed = stripShellComment(trimmed)
		if trimmed == "" {
			flush()
			continue
		}
		continued := strings.HasSuffix(trimmed, "\\")
		if continued {
			trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, "\\"))
		}
		if pending.Len() == 0 {
			pendingLine = startLine + offset + 1
		} else {
			pending.WriteByte(' ')
		}
		pending.WriteString(trimmed)
		if !continued {
			flush()
		}
	}
	flush()
	return out
}

// simpleShellCommand 拒绝录制无法重放的 shell 组合：管道/重定向/连接、
// 命令替换、变量与通配符展开、词首 ~。
func simpleShellCommand(line string) bool {
	var quote rune
	escaped := false
	wordStart := true
	for i, r := range line {
		if escaped {
			escaped = false
			wordStart = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
				continue
			}
			if quote == '"' {
				// 双引号里 shell 仍会展开命令替换和变量。
				switch r {
				case '`':
					return false
				case '$':
					if i+1 < len(line) {
						next := rune(line[i+1])
						if next == '(' || next == '{' || next == '_' || isLetterOrDigit(next) {
							return false
						}
					}
				}
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			wordStart = false
			continue
		case ' ', '\t':
			wordStart = true
			continue
		case '|', '&', ';', '<', '>', '`':
			return false
		case '$':
			// $VAR、${VAR}、$(cmd) 和 $1 都依赖 shell；录制只能拿到字面量。
			if i+1 < len(line) {
				next := rune(line[i+1])
				if next == '(' || next == '{' || next == '_' || isLetterOrDigit(next) {
					return false
				}
			}
		case '~':
			if wordStart {
				return false
			}
		case '*', '?', '[':
			return false
		}
		wordStart = false
	}
	return quote == 0
}

func isLetterOrDigit(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// stripShellComment 删除不在引号内、且位于词首的 # 注释。
func stripShellComment(line string) string {
	var quote rune
	escaped := false
	for i, r := range line {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case '#':
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
				return strings.TrimRight(line[:i], " \t")
			}
		}
	}
	return line
}

type docTarget struct {
	interpreter bool
	names       map[string]bool
}

func docTargetFor(run []string, name string) docTarget {
	target := docTarget{interpreter: len(run) > 0 && isInterpreterProgram(run[0]), names: map[string]bool{}}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || strings.HasPrefix(value, "-") {
			return
		}
		target.names[docTokenName(value)] = true
	}
	if len(run) > 0 {
		add(run[0])
		add(programStem(run[0]))
	}
	if target.interpreter && len(run) > 1 {
		// 解释器常见的写法：python3 cli.py、python3 -m pkg、node -u cli.js。
		if run[1] == "-m" && len(run) > 2 {
			add(run[2])
		} else if !strings.HasPrefix(run[1], "-") {
			add(run[1])
			add(filepath.Base(run[1]))
			add(programStem(run[1]))
		}
	}
	add(name)
	delete(target.names, "")
	return target
}

func (t docTarget) match(line string) ([]string, bool) {
	tokens, err := SplitCommand(line)
	if err != nil || len(tokens) == 0 {
		return nil, false
	}
	first := docTokenName(tokens[0])
	if !t.names[first] && !isInterpreterProgram(first) {
		return nil, false
	}
	if isInterpreterProgram(first) {
		if len(tokens) >= 3 && tokens[1] == "-m" && t.names[docTokenName(tokens[2])] {
			return tokens[3:], true
		}
		if len(tokens) < 2 || !t.names[docTokenName(tokens[1])] {
			return nil, false
		}
		return tokens[2:], true
	}
	return tokens[1:], true
}

func docTokenName(token string) string {
	token = strings.TrimSpace(token)
	token = strings.TrimPrefix(token, "./")
	token = filepath.Base(token)
	token = strings.TrimSuffix(strings.ToLower(token), ".exe")
	return token
}

// caseKey 是所有录制字段的稳定指纹，用于去重；相同 argv/env 只录制一次。
func caseKey(c Case) string {
	type key struct {
		Args      []string          `json:"args,omitempty"`
		Stdin     *string           `json:"stdin,omitempty"`
		Env       map[string]string `json:"env,omitempty"`
		EnvRemove []string          `json:"env_remove,omitempty"`
		Files     map[string]string `json:"files,omitempty"`
		Remove    []string          `json:"remove,omitempty"`
	}
	raw, err := json.Marshal(key{c.Args, c.Stdin, c.Env, c.EnvRemove, c.Files, c.Remove})
	if err != nil {
		return fmt.Sprintf("%#v", key{c.Args, c.Stdin, c.Env, c.EnvRemove, c.Files, c.Remove})
	}
	return string(raw)
}

// unrecordedExamples 返回文档里出现、但没有被任何录制用例覆盖的示例
// （rust 的 app::unrecorded_examples）。CLI 给出命令行；HTTP 给出 `METHOD /path`。
func unrecordedExamples(repo string, config Config) ([]string, error) {
	if config.HTTP != nil {
		return unrecordedCurlExamples(repo)
	}
	recorded, err := ReadCases(repo)
	if err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(recorded))
	for _, c := range recorded {
		have[caseKey(c)] = true
	}
	docs, err := harvestDocs(repo, config.Run, config.Name)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, c := range docs {
		key := caseKey(c)
		if have[key] || seen[key] {
			continue
		}
		seen[key] = true
		words := append([]string{config.Name}, c.Args...)
		for i, w := range words {
			words[i] = shellQuote(w)
		}
		out = append(out, strings.Join(words, " "))
	}
	return out, nil
}

// CLIPath 把提示里的路径写成可以直接粘回 shell 的写法（rust 的 app::cli_path）。
func CLIPath(path string) string { return shellQuote(path) }

// shellQuote 把一段参数变成可以直接粘回 shell 的写法：只放行常见的无歧义字符，
// 其余用单引号包住；参数里的单引号按 POSIX 规则拆开并转义。
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			strings.ContainsRune("-._/:=@%+,", r) {
			continue
		}
		safe = false
		break
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
