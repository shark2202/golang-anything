// Package walk walks a source tree the way git does: `.gitignore` and `.ignore`
// files apply, a folder that is ignored is not entered, and ignore files above
// the repository root are never read. Git's global exclude file is read too,
// only when the walk starts inside a repository, and its patterns are anchored
// at the process working directory. It mirrors rust-anything's `walk` module
// (the `ignore` crate with `parents(false)` plus the repository-root check).
package walk

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// Func is the callback shape of filepath.WalkDir.
type Func = fs.WalkDirFunc

// Walk calls fn for root and every entry below it that git would not ignore.
// Hidden files and folders are skipped, matching `ignore::WalkBuilder.hidden(true)`.
// skipDir, when non-nil, prunes a directory by name before ignore rules run.
func Walk(root string, skipDir func(name string) bool, fn Func) error {
	return walk(root, skipDir, true, false, fn)
}

// WalkNoIgnore is Walk without `.gitignore`/`.ignore` handling. Hidden files and
// skipDir still apply; it exists so callers can count what ignore rules hide.
func WalkNoIgnore(root string, skipDir func(name string) bool, fn Func) error {
	return walk(root, skipDir, false, false, fn)
}

// WalkHidden is Walk without skipping hidden entries. `map` uses it so ports in
// hidden folders stay visible, matching rust-anything's hidden(false) walk.
func WalkHidden(root string, skipDir func(name string) bool, fn Func) error {
	return walk(root, skipDir, true, true, fn)
}

// WalkAll reads every entry: no ignore rules and no hidden skip. Copying a
// snapshot directory needs this: the snapshot was already filtered when it was
// recorded, and the repository's rules often hide the snapshot folder itself.
func WalkAll(root string, skipDir func(name string) bool, fn Func) error {
	return walk(root, skipDir, false, true, fn)
}

func walk(root string, skipDir func(name string) bool, useIgnore, includeHidden bool, fn Func) error {
	info, err := os.Stat(root)
	if err != nil {
		return fn(root, nil, err)
	}
	if !info.IsDir() {
		return fn(root, fs.FileInfoToDirEntry(info), nil)
	}
	if err := fn(root, fs.FileInfoToDirEntry(info), nil); err != nil {
		if errors.Is(err, filepath.SkipDir) {
			return nil
		}
		return err
	}
	var outer []*Matcher
	if useIgnore {
		outer = outerMatchers(root)
	}
	cwd := ""
	if useIgnore {
		for _, m := range outer {
			if m.global {
				cwd = workingDir()
				break
			}
		}
	}
	return walkDir(root, "", outer, cwd, skipDir, useIgnore, includeHidden, fn)
}

// workingDir is the process working directory the way the `ignore` crate uses
// it for git's global exclude file: symlinks resolved so it compares with the
// absolute paths a walk produces.
func workingDir() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return dir
}

// globalTarget is an entry's path as the `ignore` crate matches a global
// exclude file: relative to the process working directory. A walk root outside
// the working directory keeps its absolute path, which only basename patterns
// can match (the same outcome as the crate's prefix stripping).
func globalTarget(child, cwd string) string {
	if cwd == "" {
		return filepath.ToSlash(filepath.Clean(child))
	}
	if filepath.IsAbs(child) {
		target := filepath.Clean(child)
		if real, err := filepath.EvalSymlinks(target); err == nil {
			target = real
		}
		if rel, err := filepath.Rel(cwd, target); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
		return filepath.ToSlash(target)
	}
	return filepath.ToSlash(filepath.Clean(child))
}

func walkDir(dir, rel string, matchers []*Matcher, cwd string, skipDir func(string) bool, useIgnore, includeHidden bool, fn Func) error {
	if useIgnore {
		if m := loadMatcher(dir, rel); m != nil {
			matchers = append(matchers, m)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fn(dir, nil, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !includeHidden && isHidden(name) {
			continue
		}
		if entry.IsDir() && skipDir != nil && skipDir(name) {
			continue
		}
		child := filepath.Join(dir, name)
		childRel := name
		if rel != "" {
			childRel = path.Join(rel, name)
		}
		if useIgnore && ignored(matchers, childRel, globalTarget(child, cwd), entry.IsDir()) {
			continue
		}
		if err := fn(child, entry, nil); err != nil {
			if errors.Is(err, filepath.SkipDir) {
				if entry.IsDir() {
					continue
				}
				return nil
			}
			return err
		}
		if entry.IsDir() {
			if err := walkDir(child, childRel, matchers, cwd, skipDir, useIgnore, includeHidden, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// IgnoredFiles counts files with one of extensions that ignore rules hide under
// root, outside skipDir. extensions are without a leading dot (py, ts, ...).
func IgnoredFiles(root string, skipDir func(string) bool, extensions []string) int {
	want := func(p string) bool {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
		for _, e := range extensions {
			if ext == e {
				return true
			}
		}
		return false
	}
	all := map[string]bool{}
	_ = WalkNoIgnore(root, skipDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d != nil && !d.IsDir() && want(p) {
			all[filepath.Clean(p)] = true
		}
		return nil
	})
	kept := 0
	_ = Walk(root, skipDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d != nil && !d.IsDir() && want(p) && all[filepath.Clean(p)] {
			kept++
		}
		return nil
	})
	return len(all) - kept
}

func isHidden(name string) bool {
	return len(name) > 1 && name[0] == '.'
}

// Matcher is one ignore file's rules.
//
// base is the folder holding the ignore file, relative to the walk root for
// nested files and relative to the repository root for the outer ones. prefix is
// the walk root's path relative to the repository root (empty for a nested file).
//
// rules is the compiled `.gitignore`-style pattern set. anyMatch compiles the
// same lines with negations removed, so a matcher can tell "a rule matched and
// re-included the path" apart from "no rule matched". That distinction is what
// lets a deeper ignore file's `!keep` win over an outer file's `keep`.
type Matcher struct {
	base     string
	prefix   string
	global   bool
	lines    []string
	includes []string
	rules    *gitignore.GitIgnore
	anyMatch *gitignore.GitIgnore
}

func loadMatcher(dir, rel string) *Matcher {
	var m *Matcher
	for _, name := range []string{".gitignore", ".ignore"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if m == nil {
			m = &Matcher{base: rel}
		}
		m.add(data)
	}
	if m == nil {
		return nil
	}
	m.compile()
	if len(m.lines) == 0 {
		return nil
	}
	return m
}

func (m *Matcher) add(data []byte) {
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if compiled, included, ok := prepareIgnoreLine(line); ok {
			m.lines = append(m.lines, compiled)
			m.includes = append(m.includes, included)
		}
	}
}

func (m *Matcher) compile() {
	if len(m.lines) == 0 {
		return
	}
	m.rules = gitignore.CompileIgnoreLines(m.lines...)
	m.anyMatch = gitignore.CompileIgnoreLines(m.includes...)
}

// match reports whether rel (relative to m.base) is ignored by this matcher; the
// last matching rule wins, as in git. The second result says whether any rule
// matched at all, including a negation that left the path included.
func (m *Matcher) match(rel string, isDir bool) (bool, bool) {
	if m.rules == nil {
		return false, false
	}
	rel = filepath.ToSlash(rel)
	if isDir && !strings.HasSuffix(rel, "/") {
		rel += "/"
	}
	if m.rules.MatchesPath(rel) {
		return true, true
	}
	if m.anyMatch.MatchesPath(rel) {
		return false, true
	}
	return false, false
}

// prepareIgnoreLine normalizes one gitignore line for the library matcher and
// returns the positive twin used to detect negated matches.
//
// The library trims leading spaces, treats `?` as a literal, and rewrites `*`
// everywhere. A source tree may rely on any of those, so the line is rewritten
// here first: leading spaces become literal classes, `?` becomes a one-byte
// class, character classes are kept regex-safe, and a pattern containing a
// slash is anchored to its ignore file's directory.
func prepareIgnoreLine(raw string) (string, string, bool) {
	line := strings.TrimSuffix(raw, "\r")
	line = strings.TrimPrefix(line, "\ufeff")
	leading := 0
	for leading < len(line) && line[leading] == ' ' {
		leading++
	}
	if leading > 0 {
		line = strings.Repeat("[ ]", leading) + line[leading:]
	}
	line = trimIgnoreSpaces(line)
	if line == "" {
		return "", "", false
	}
	if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
		// An escaped comment or negation marker is an ordinary pattern.
	} else if strings.HasPrefix(line, "#") {
		return "", "", false
	}
	negated := false
	if strings.HasPrefix(line, "!") {
		negated = true
		line = line[1:]
	}
	dirOnly := strings.HasSuffix(line, "/")
	body := strings.TrimPrefix(line, "/")
	body = strings.TrimSuffix(body, "/")
	if body == "" {
		return "", "", false
	}
	anchored := strings.HasPrefix(line, "/") || strings.Contains(body, "/")
	// `**/foo` is already relative to any depth; prefixing `/` would not change
	// its meaning but keeping it unanchored mirrors git.
	if anchored && !strings.HasPrefix(body, "**/") {
		body = "/" + body
	}
	if dirOnly {
		body += "/"
	}
	body = prepareIgnoreGlob(body)
	if negated {
		return "!" + body, body, true
	}
	return body, body, true
}

// trimIgnoreSpaces removes trailing spaces and tabs, except when escaped. An
// escaped trailing space is later rewritten as a space escape.
func trimIgnoreSpaces(s string) string {
	end := len(s)
	for end > 0 && (s[end-1] == ' ' || s[end-1] == '\t') {
		if end >= 2 && s[end-2] == '\\' {
			break
		}
		end--
	}
	return s[:end]
}

// prepareIgnoreGlob rewrites gitignore glob syntax into the subset the library
// matcher rewrites predictably: `?` (one non-separator), `[!...]`/`[^...]`
// classes, and escaped literals.
func prepareIgnoreGlob(glob string) string {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		if c == '\\' && i+1 < len(glob) {
			next := glob[i+1]
			switch next {
			case ' ':
				b.WriteString(`\x20`)
			case '\t':
				b.WriteString(`\x09`)
			case '?':
				b.WriteString(`[\x3f]`)
			case '.':
				// The library escapes every dot itself; leaving the backslash
				// would make it escape the backslash too.
				b.WriteByte('.')
			case '#', '!':
				b.WriteString("[" + string(next) + "]")
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
			}
			i++
			continue
		}
		switch c {
		case '?':
			b.WriteString("[^/]")
		case '[':
			j := i + 1
			if j < len(glob) && (glob[j] == '!' || glob[j] == '^') {
				j++
			}
			if j < len(glob) && glob[j] == ']' {
				j++
			}
			for j < len(glob) && glob[j] != ']' {
				j++
			}
			if j >= len(glob) {
				b.WriteString(`\[`)
				continue
			}
			class := glob[i+1 : j]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			} else if strings.HasPrefix(class, "^") {
				class = `\^` + class[1:]
			}
			class = strings.NewReplacer(
				`\.`, ".",
				`\*`, `\x2a`,
				`\?`, `\x3f`,
				`\ `, `\x20`,
				`\#`, "#",
				`\!`, "!",
			).Replace(class)
			class = strings.ReplaceAll(class, "*", `\x2a`)
			b.WriteString("[" + class + "]")
			i = j
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ignored applies matchers from the deepest folder outward; the first one with
// a matching rule decides. globalRel is the entry's path relative to the
// process working directory, which is how the `ignore` crate matches git's
// global exclude file.
func ignored(matchers []*Matcher, rel, globalRel string, isDir bool) bool {
	for i := len(matchers) - 1; i >= 0; i-- {
		m := matchers[i]
		if m.global {
			if v, ok := m.match(globalRel, isDir); ok {
				return v
			}
			continue
		}
		target := rel
		if m.prefix != "" {
			target = path.Join(m.prefix, rel)
		}
		sub := target
		if m.base != "" {
			if target == m.base {
				sub = ""
			} else if strings.HasPrefix(target, m.base+"/") {
				sub = target[len(m.base)+1:]
			} else {
				continue
			}
		}
		if v, ok := m.match(sub, isDir); ok {
			return v
		}
	}
	return false
}

// outerMatchers reads `.gitignore` files between the repository root and root's
// parent, plus git's global exclude file (core.excludesFile). A folder outside
// any repository has no outer rules; ignore files above the repository are never
// read (a `*` in a home-folder .gitignore would hide every file). The global
// file is git's explicit "ignore everywhere" setting, so it is safe to read, but
// it only applies inside a repository, as in git.
func outerMatchers(root string) []*Matcher {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	repo := ""
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			repo = dir
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	if repo == "" {
		return nil
	}
	prefix, err := filepath.Rel(repo, abs)
	if err != nil {
		return nil
	}
	prefix = filepath.ToSlash(prefix)
	if prefix == "." {
		prefix = ""
	}
	var out []*Matcher
	// git's global exclude file has the lowest precedence: a `.gitignore` or
	// `.git/info/exclude` rule overrides it. The `ignore` crate anchors these
	// patterns at the process working directory, not the repository root, so
	// match them against the entry's CWD-relative path.
	if data, err := os.ReadFile(globalExcludesPath()); err == nil {
		m := &Matcher{global: true}
		m.add(data)
		m.compile()
		if len(m.lines) > 0 {
			out = append(out, m)
		}
	}
	// `.git/info/exclude` is the repository's own ignore file: lower precedence
	// than every `.gitignore`, which the walker loads as it descends.
	if data, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude")); err == nil {
		m := &Matcher{prefix: prefix}
		m.add(data)
		m.compile()
		if len(m.lines) > 0 {
			out = append(out, m)
		}
	}
	if repo == abs {
		return out
	}
	var dirs []string
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		dirs = append(dirs, dir)
		if dir == repo || filepath.Dir(dir) == dir {
			break
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		data, err := os.ReadFile(filepath.Join(dirs[i], ".gitignore"))
		if err != nil {
			continue
		}
		base, err := filepath.Rel(repo, dirs[i])
		if err != nil {
			continue
		}
		base = filepath.ToSlash(base)
		if base == "." {
			base = ""
		}
		m := &Matcher{base: base, prefix: prefix}
		m.add(data)
		m.compile()
		if len(m.lines) > 0 {
			out = append(out, m)
		}
	}
	return out
}

// globalExcludesPath is git's global ignore file, resolved the way the `ignore`
// crate does: `core.excludesFile` from the first global config that sets it
// (GIT_CONFIG_GLOBAL, then ~/.gitconfig, then XDG git/config, then the system
// config), else `$XDG_CONFIG_HOME/git/ignore`, else `$HOME/.config/git/ignore`.
// It returns "" when no path can be named.
func globalExcludesPath() string {
	if path := configExcludes(os.Getenv("GIT_CONFIG_GLOBAL")); path != "" {
		return path
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		if path := configExcludes(filepath.Join(home, ".gitconfig")); path != "" {
			return path
		}
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" && home != "" {
		xdg = filepath.Join(home, ".config")
	}
	if xdg != "" {
		if path := configExcludes(filepath.Join(xdg, "git", "config")); path != "" {
			return path
		}
	}
	system := os.Getenv("GIT_CONFIG_SYSTEM")
	if system == "" {
		system = "/etc/gitconfig"
	}
	if path := configExcludes(system); path != "" {
		return path
	}
	if xdg != "" {
		return filepath.Join(xdg, "git", "ignore")
	}
	return ""
}

// excludesFileRe matches git's `core.excludesFile` setting. It is the same
// lazy INI read the `ignore` crate uses: a commented line or a value with an
// inner quote does not match.
var excludesFileRe = regexp.MustCompile(`(?im)^\s*excludesfile\s*=\s*"?\s*(\S+?)\s*"?\s*$`)

func configExcludes(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	m := excludesFileRe.FindSubmatch(data)
	if m == nil {
		return ""
	}
	value := string(m[1])
	if strings.HasPrefix(value, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			value = filepath.Join(home, strings.TrimPrefix(value, "~"))
		}
	}
	return value
}
