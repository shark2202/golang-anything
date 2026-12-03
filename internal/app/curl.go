package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	walkpkg "golang-anything/internal/walk"
)

// curl 示例扫描：README.md、docs/**/*.md 和仓库里的 .sh 文件中，指向本机
// http(s) 的 curl 命令会变成 HTTP 用例（rust-anything 的 http::parse_curl）。
// 只读取，不修改文档；外部主机、shell 操作符和不认识的选项会被跳过并报告。

// curlLocalHosts 是可以安全请求的主机；其余主机在录制时不会被访问。
var curlLocalHosts = map[string]bool{
	"localhost": true, "127.0.0.1": true, "0.0.0.0": true, "[::1]": true,
}

const curlMultipartBoundary = "----GolangAnythingFormBoundary7MA4YWxkTrZu0gW"

type curlFormPart struct {
	name        string
	filename    string
	contentType string
	data        []byte
}

// parseCurlLine 把一条 `curl ...` 命令解析成 HTTP 请求。返回 false 表示不是
// 可录制的 curl（含 shell 操作符、指向外部主机、使用了未支持的选项或读不到文件）。
// 文档里的示例按 Unix shell 语法解析，与录制所在的平台无关。
func parseCurlLine(line, repo, docDir string) (HTTPRequest, bool) {
	words := shellWordsAs(line, true)
	for _, w := range words {
		if w.op {
			return HTTPRequest{}, false
		}
	}
	toks := make([]string, 0, len(words))
	for _, w := range words {
		toks = append(toks, w.text)
	}
	if len(toks) == 0 || toks[0] != "curl" {
		return HTTPRequest{}, false
	}
	args := toks[1:]
	readFile := func(name string) ([]byte, bool) {
		return readDocFile(repo, docDir, name)
	}

	method := ""
	headers := map[string]string{}
	var data [][]byte
	var forms []curlFormPart
	url := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, bool) {
			i++
			if i >= len(args) {
				return "", false
			}
			return args[i], true
		}
		switch arg {
		case "-X", "--request":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			method = v
		case "-H", "--header":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			k, val, ok := strings.Cut(v, ":")
			if !ok {
				return HTTPRequest{}, false
			}
			headers[strings.TrimSpace(k)] = strings.TrimSpace(val)
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			bytes := []byte(v)
			if name, isFile := strings.CutPrefix(v, "@"); isFile && arg != "--data-raw" {
				raw, ok := readFile(name)
				if !ok {
					return HTTPRequest{}, false
				}
				if arg != "--data-binary" {
					raw = stripShellInputNoise(raw)
				}
				bytes = raw
			}
			data = append(data, bytes)
		case "--json":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			bytes := []byte(v)
			if name, isFile := strings.CutPrefix(v, "@"); isFile {
				raw, ok := readFile(name)
				if !ok {
					return HTTPRequest{}, false
				}
				bytes = raw
			}
			data = append(data, bytes)
			if !hasHeader(headers, "Content-Type") {
				headers["Content-Type"] = "application/json"
			}
			if !hasHeader(headers, "Accept") {
				headers["Accept"] = "application/json"
			}
		case "-F", "--form", "--form-string":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			part, ok := parseCurlFormPart(v, arg == "--form-string", readFile)
			if !ok {
				return HTTPRequest{}, false
			}
			forms = append(forms, part)
		case "-A", "--user-agent":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			headers["User-Agent"] = v
		case "-b", "--cookie":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			headers["Cookie"] = v
		case "-e", "--referer":
			v, ok := next()
			if !ok {
				return HTTPRequest{}, false
			}
			headers["Referer"] = v
		case "-o", "--output", "-w", "--write-out", "-m", "--max-time", "--connect-timeout":
			if _, ok := next(); !ok {
				return HTTPRequest{}, false
			}
		case "--silent", "--show-error", "--include", "--verbose", "--location", "--fail", "--insecure", "--no-progress-meter":
			// 不影响请求本身。
		default:
			switch {
			case strings.HasPrefix(arg, "-X") && len(arg) > 2:
				method = arg[2:]
			case strings.HasPrefix(arg, "-H") && len(arg) > 2:
				k, val, ok := strings.Cut(arg[2:], ":")
				if !ok {
					return HTTPRequest{}, false
				}
				headers[strings.TrimSpace(k)] = strings.TrimSpace(val)
			case strings.HasPrefix(arg, "-F") && len(arg) > 2:
				part, ok := parseCurlFormPart(arg[2:], false, readFile)
				if !ok {
					return HTTPRequest{}, false
				}
				forms = append(forms, part)
			case strings.HasPrefix(arg, "-") && len(arg) > 1 && !strings.HasPrefix(arg, "--"):
				for _, c := range arg[1:] {
					if !strings.ContainsRune("sSivLfk", c) {
						return HTTPRequest{}, false
					}
				}
			case strings.HasPrefix(arg, "-"):
				return HTTPRequest{}, false
			default:
				url = arg
			}
		}
	}
	if len(data) > 0 && len(forms) > 0 {
		return HTTPRequest{}, false
	}
	if url == "" {
		return HTTPRequest{}, false
	}
	scheme, rest := "http", url
	if i := strings.Index(url, "://"); i >= 0 {
		scheme, rest = url[:i], url[i+3:]
	}
	if scheme != "http" && scheme != "https" {
		return HTTPRequest{}, false
	}
	rest = strings.SplitN(rest, "#", 2)[0]
	hostPart, target := rest, ""
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		hostPart, target = rest[:i], rest[i:]
	}
	host := hostPart
	if strings.HasPrefix(host, "[") {
		if i := strings.Index(host, "]"); i >= 0 {
			host = host[:i+1]
		}
	} else if i := strings.Index(host, ":"); i >= 0 {
		host = host[:i]
	}
	if !curlLocalHosts[host] {
		return HTTPRequest{}, false
	}
	path := target
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	body := ""
	bodyBase64 := ""
	bodyPresent := false
	if len(forms) > 0 {
		boundary, raw := buildCurlMultipart(forms)
		if !hasHeader(headers, "Content-Type") {
			headers["Content-Type"] = "multipart/form-data; boundary=" + boundary
		} else {
			for k, v := range headers {
				if strings.EqualFold(k, "Content-Type") {
					headers[k] = withCurlBoundary(v, boundary)
				}
			}
		}
		body, bodyBase64 = curlBody(raw)
		bodyPresent = true
	} else if len(data) > 0 {
		joined := make([]byte, 0, len(data))
		for i, chunk := range data {
			if i > 0 {
				joined = append(joined, '&')
			}
			joined = append(joined, chunk...)
		}
		if !hasHeader(headers, "Content-Type") {
			headers["Content-Type"] = "application/x-www-form-urlencoded"
		}
		body, bodyBase64 = curlBody(joined)
		bodyPresent = true
	}
	if method == "" {
		if bodyPresent {
			method = "POST"
		} else {
			method = "GET"
		}
	}
	return HTTPRequest{
		Method: method, Path: path, Headers: headers,
		Body: body, BodyBase64: bodyBase64,
	}, true
}

func hasHeader(headers map[string]string, name string) bool {
	for k := range headers {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// withCurlBoundary 把调用方给的 Content-Type 换成这次 multipart 的 boundary：
// 已有 boundary 就替换，没有就追加，避免两个 boundary 参数。
func withCurlBoundary(value, boundary string) string {
	parts := strings.Split(value, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.HasPrefix(strings.TrimSpace(strings.ToLower(p)), "boundary=") {
			continue
		}
		out = append(out, p)
	}
	joined := strings.TrimRight(strings.Join(out, ";"), "; ")
	if joined == "" {
		joined = "multipart/form-data"
	}
	return joined + "; boundary=" + boundary
}

// curlBody 把字节放进 Body（UTF-8）或 BodyBase64（二进制）。
func curlBody(raw []byte) (string, string) {
	if utf8.Valid(raw) {
		return string(raw), ""
	}
	return "", base64.StdEncoding.EncodeToString(raw)
}

// stripShellInputNoise 去掉 curl -d 从文件读入时 shell 会去掉的字节。
func stripShellInputNoise(raw []byte) []byte {
	out := raw[:0]
	for _, b := range raw {
		if b == '\r' || b == '\n' || b == 0 {
			continue
		}
		out = append(out, b)
	}
	return out
}

// readDocFile 只读取仓库内的文件：绝对路径、含 .. 或解析到仓库外的路径都拒绝。
func readDocFile(repo, docDir, name string) ([]byte, bool) {
	// 文档示例按 Unix 语法写：`/x` 即使所在平台的 filepath.IsAbs 不认，也当作绝对路径拒绝。
	if name == "" || filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return nil, false
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, false
	}
	repoAbs, err := filepath.Abs(repo)
	if err != nil {
		return nil, false
	}
	repoCanon, err := filepath.EvalSymlinks(repoAbs)
	if err != nil {
		repoCanon = repoAbs
	}
	for _, base := range []string{repoAbs, docDir} {
		cand := filepath.Join(base, clean)
		canon, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(repoCanon, canon)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if info, err := os.Stat(canon); err == nil && info.Mode().IsRegular() {
			if b, err := os.ReadFile(canon); err == nil {
				return b, true
			}
		}
	}
	return nil, false
}

// parseCurlFormPart 解析 `name=value`、`name=@file`、`name=<file` 以及
// `;type=...`/`;filename=...` 参数。
func parseCurlFormPart(spec string, literal bool, readFile func(string) ([]byte, bool)) (curlFormPart, bool) {
	name, rest, ok := strings.Cut(spec, "=")
	if !ok || name == "" {
		return curlFormPart{}, false
	}
	if literal {
		return curlFormPart{name: name, data: []byte(rest)}, true
	}
	segments := splitCurlFormSegments(rest)
	first := segments[0]
	part := curlFormPart{name: name}
	for _, seg := range segments[1:] {
		trimmed := strings.TrimSpace(seg)
		switch {
		case strings.HasPrefix(trimmed, "type="):
			part.contentType = unquoteCurlFormValue(strings.TrimSpace(strings.TrimPrefix(trimmed, "type=")))
		case strings.HasPrefix(trimmed, "filename="):
			part.filename = unquoteCurlFormValue(strings.TrimSpace(strings.TrimPrefix(trimmed, "filename=")))
		case strings.HasPrefix(trimmed, "headers="), strings.HasPrefix(trimmed, "encoder="):
			return curlFormPart{}, false
		}
	}
	switch {
	case strings.HasPrefix(first, "@"):
		name := first[1:]
		raw, ok := readFile(name)
		if !ok {
			return curlFormPart{}, false
		}
		part.data = raw
		if part.filename == "" {
			part.filename = filepath.Base(name)
		}
	case strings.HasPrefix(first, "<"):
		raw, ok := readFile(first[1:])
		if !ok {
			return curlFormPart{}, false
		}
		part.data = raw
	default:
		part.data = []byte(first)
	}
	return part, true
}

func splitCurlFormSegments(s string) []string {
	var out []string
	start := 0
	quoted := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && quoted && i+1 < len(s):
			i++
		case s[i] == '"':
			quoted = !quoted
		case s[i] == ';' && !quoted:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func unquoteCurlFormValue(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func escapeCurlParam(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}

func buildCurlMultipart(parts []curlFormPart) (string, []byte) {
	boundary := curlMultipartBoundary
	for suffix := 1; ; suffix++ {
		hit := false
		for _, p := range parts {
			if strings.Contains(string(p.data), boundary) {
				hit = true
				break
			}
		}
		if !hit {
			break
		}
		boundary = fmt.Sprintf("----GolangAnythingFormBoundary%d", suffix)
	}
	var out []byte
	for _, p := range parts {
		out = append(out, "--"+boundary+"\r\nContent-Disposition: form-data; name=\""+escapeCurlParam(p.name)+"\""...)
		if p.filename != "" {
			out = append(out, "; filename=\""+escapeCurlParam(p.filename)+"\""...)
		}
		out = append(out, "\r\n"...)
		if p.contentType != "" {
			out = append(out, ("Content-Type: " + strings.NewReplacer("\r", "", "\n", "").Replace(p.contentType) + "\r\n")...)
		}
		out = append(out, "\r\n"...)
		out = append(out, p.data...)
		out = append(out, "\r\n"...)
	}
	out = append(out, "--"+boundary+"--\r\n"...)
	return boundary, out
}

// exampleFiles 是扫描文档示例的文件：仓库里四层以内的 Markdown 与 .sh，跳过
// 依赖/构建目录和生成的 go/、rust/（rust 的 app::scan_examples 同义）。
func exampleFiles(repo string) ([]string, error) {
	skip := map[string]bool{
		"node_modules": true, "target": true, "vendor": true, ".git": true,
		"go": true, "rust": true, ".golang-anything": true,
	}
	var files []string
	err := walkpkg.Walk(repo, func(name string) bool { return skip[name] },
		func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(repo, path)
			if err != nil {
				return nil
			}
			depth := strings.Count(filepath.ToSlash(rel), "/")
			if depth > 3 {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext == ".md" || ext == ".markdown" || ext == ".sh" {
				files = append(files, path)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// harvestCurlExamples 返回文档里的 curl 请求，以及读不懂而跳过的 curl 行。
func harvestCurlExamples(repo string) ([]HTTPInput, []string, error) {
	files, err := exampleFiles(repo)
	if err != nil {
		return nil, nil, err
	}
	var out []HTTPInput
	var skipped []string
	seen := map[string]bool{}
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cmds []docCommand
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".md" || ext == ".markdown" {
			cmds = fencedShellCommands(string(b))
		} else {
			cmds = commandsFromBlock(strings.Split(string(b), "\n"), 1)
		}
		for _, cmd := range cmds {
			if !strings.HasPrefix(strings.TrimSpace(cmd.text), "curl ") {
				continue
			}
			req, ok := parseCurlLine(cmd.text, repo, filepath.Dir(path))
			if !ok {
				skipped = append(skipped, cmd.text)
				continue
			}
			key := httpRequestKey(req)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, HTTPInput{HTTPRequest: req})
		}
	}
	return out, skipped, nil
}

// httpRequestKey 是请求的稳定指纹，用于文档示例与录制用例去重（rust 的 req_key）。
func httpRequestKey(req HTTPRequest) string {
	if req.Method == "" {
		req.Method = "GET"
	}
	// map 的序列化顺序由 encoding/json 排序键保证稳定。
	raw, err := json.Marshal(req)
	if err != nil {
		return fmt.Sprintf("%#v", req)
	}
	return string(raw)
}

// unrecordedCurlExamples 返回文档里出现、但没有 HTTP 用例发送的请求，
// 形式与 rust 相同：`METHOD /path`。
func unrecordedCurlExamples(repo string) ([]string, error) {
	recorded, err := readHTTPCases(repo)
	if err != nil {
		return nil, err
	}
	sent := make(map[string]bool, len(recorded))
	for _, c := range recorded {
		sent[httpRequestKey(c.Request)] = true
	}
	examples, _, err := harvestCurlExamples(repo)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, e := range examples {
		key := httpRequestKey(e.HTTPRequest)
		if sent[key] || seen[key] {
			continue
		}
		seen[key] = true
		method := e.Method
		if method == "" {
			method = "GET"
		}
		out = append(out, method+" "+e.Path)
	}
	return out, nil
}
