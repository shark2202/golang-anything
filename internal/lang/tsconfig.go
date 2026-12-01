package lang

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// PathAlias 是 tsconfig `compilerOptions.paths` 的一项。
type PathAlias struct {
	Pattern string
	Targets []string // 根相对路径，`*` 保留
}

// TSConfig 是最近的 tsconfig.json 里的路径别名。
type TSConfig struct {
	Entries []PathAlias
}

// NearestTSConfig 找 dir（根相对）最近的 tsconfig.json，向上走到根。
func NearestTSConfig(root, dir string) TSConfig {
	current := strings.TrimSuffix(dir, "/")
	for {
		candidate := "tsconfig.json"
		if current != "" {
			candidate = current + "/tsconfig.json"
		}
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(candidate))); err == nil && !info.IsDir() {
			if cfg, ok := loadTSConfig(root, candidate, 0); ok {
				return cfg.intoAliases()
			}
			return TSConfig{}
		}
		if current == "" {
			return TSConfig{}
		}
		if i := strings.LastIndexByte(current, '/'); i >= 0 {
			current = current[:i]
		} else {
			current = ""
		}
	}
}

// Candidates 是说明符可能指向的根相对路径，按 tsconfig 顺序。TS 选择前缀
// 最长的模式。
func (c TSConfig) Candidates(specifier string) []string {
	bestWeight := -1
	var best []string
	star := ""
	for _, e := range c.Entries {
		if prefix, suffix, ok := strings.Cut(e.Pattern, "*"); ok {
			if len(specifier) < len(prefix)+len(suffix) ||
				!strings.HasPrefix(specifier, prefix) || !strings.HasSuffix(specifier, suffix) {
				continue
			}
			if len(prefix) > bestWeight {
				bestWeight = len(prefix)
				best = e.Targets
				star = specifier[len(prefix) : len(specifier)-len(suffix)]
			}
		} else if e.Pattern == specifier {
			if bestWeight < int(^uint(0)>>1) {
				bestWeight = int(^uint(0) >> 1)
				best = e.Targets
				star = ""
			}
		}
	}
	out := make([]string, 0, len(best))
	for _, t := range best {
		out = append(out, strings.Replace(t, "*", star, 1))
	}
	return out
}

type tsConfigFile struct {
	BaseURL string
	Dir     string
	Paths   []PathAlias
}

func (c tsConfigFile) overlay(later tsConfigFile) tsConfigFile {
	if later.BaseURL != "" {
		c.BaseURL = later.BaseURL
	}
	if later.Paths != nil {
		c.Paths = later.Paths
	}
	return c
}

func (c tsConfigFile) intoAliases() TSConfig {
	if c.Paths == nil {
		return TSConfig{}
	}
	base := c.BaseURL
	if base == "" {
		base = c.Dir
	}
	entries := make([]PathAlias, 0, len(c.Paths))
	for _, e := range c.Paths {
		targets := make([]string, 0, len(e.Targets))
		for _, t := range e.Targets {
			targets = append(targets, joinRel(base, t))
		}
		entries = append(entries, PathAlias{Pattern: e.Pattern, Targets: targets})
	}
	return TSConfig{Entries: entries}
}

func loadTSConfig(root, rel string, depth int) (tsConfigFile, bool) {
	if depth > 8 {
		return tsConfigFile{}, false
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return tsConfigFile{}, false
	}
	text := stripJSONComments(string(raw))
	dir := ""
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		dir = rel[:i]
	}
	var top struct {
		Extends         json.RawMessage `json:"extends"`
		CompilerOptions struct {
			BaseURL string          `json:"baseUrl"`
			Paths   json.RawMessage `json:"paths"`
		} `json:"compilerOptions"`
	}
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		return tsConfigFile{}, false
	}
	var config tsConfigFile
	for _, parent := range extendsList(top.Extends) {
		if !strings.HasPrefix(parent, ".") {
			continue
		}
		target := joinRel(dir, parent)
		if !strings.HasSuffix(target, ".json") {
			target += ".json"
		}
		if parentCfg, ok := loadTSConfig(root, target, depth+1); ok {
			config = config.overlay(parentCfg)
		}
	}
	own := tsConfigFile{Dir: dir}
	if top.CompilerOptions.BaseURL != "" {
		own.BaseURL = joinRel(dir, top.CompilerOptions.BaseURL)
	}
	if len(top.CompilerOptions.Paths) > 0 {
		own.Paths = orderedPaths(top.CompilerOptions.Paths)
	}
	return config.overlay(own), true
}

func extendsList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return many
	}
	return nil
}

// orderedPaths 解析 paths 对象并保留键的顺序。
func orderedPaths(raw json.RawMessage) []PathAlias {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil
	}
	var out []PathAlias
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return out
		}
		key, _ := keyTok.(string)
		var targets []string
		if err := dec.Decode(&targets); err != nil {
			return out
		}
		out = append(out, PathAlias{Pattern: key, Targets: targets})
	}
	return out
}

// joinRel 拼接根相对路径，折叠 `.` 与 `..`。
func joinRel(dir, rel string) string {
	var parts []string
	for _, p := range strings.Split(dir, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	for _, p := range strings.Split(rel, "/") {
		switch p {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/")
}

// stripJSONComments 去掉 // 与 /* */ 注释和对象/数组尾逗号，保留字符串。
func stripJSONComments(text string) string {
	var out strings.Builder
	inString := false
	escaped := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out.WriteByte(c)
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			if i < len(text) {
				out.WriteByte('\n')
			}
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			i += 2
			for i+1 < len(text) && !(text[i] == '*' && text[i+1] == '/') {
				i++
			}
			i++
		default:
			out.WriteByte(c)
		}
	}
	// 去掉 } 或 ] 前的尾逗号。
	return trailingCommas(out.String())
}

func trailingCommas(text string) string {
	var out strings.Builder
	inString := false
	escaped := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\n' || text[j] == '\r') {
				j++
			}
			if j < len(text) && (text[j] == '}' || text[j] == ']') {
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.String()
}
