package app

import (
	"path/filepath"
	"regexp"
	"strings"

	"golang-anything/internal/pin"
)

var pythonProgramRe = regexp.MustCompile(`^python(?:\d+(?:\.\d+)?)?$`)

// programName 是命令第一个词的 basename（小写，去掉 .exe）。
func programName(program string) string {
	base := strings.ToLower(filepath.Base(program))
	return strings.TrimSuffix(base, ".exe")
}

// programStem 去掉命令名的扩展名；用于把 cli.py 和 cli 视为同一个例子。
func programStem(program string) string {
	name := programName(program)
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// isPythonProgram 判断一个程序名是 CPython 解释器（python、python3、python3.12）。
func isPythonProgram(program string) bool {
	return pythonProgramRe.MatchString(programName(program))
}

var otherInterpreters = map[string]bool{
	"node": true, "nodejs": true, "bun": true, "deno": true,
	"ruby": true, "php": true, "java": true, "dotnet": true,
	"pwsh": true, "go": true,
}

// isInterpreterProgram 判断第一个词是否是常见的解释器/运行时。
func isInterpreterProgram(program string) bool {
	if isPythonProgram(program) {
		return true
	}
	return otherInterpreters[programName(program)]
}

// isPythonRun 判断录制命令是否启动 Python：解释器在前两位，或第二个词是 .py 脚本。
func isPythonRun(run []string) bool {
	return pin.IsPythonRun(run)
}

// isNodeRun 判断录制命令是否启动 Node/JS/TS。
func isNodeRun(run []string) bool {
	return pin.IsNodeRun(run)
}
