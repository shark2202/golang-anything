package app

// 最小 RFC 5322 / MIME 解析：把 SMTP DATA 变成与 mailer 无关的稳定视图
// （解码后的 From/To/Cc/Subject，加上每个叶子 MIME part）。这是 Rust
// mime.rs 的逐函数移植，保证怪异编码（RFC 2047/2231、重复参数、非法
// UTF-8、Latin-1）在两种实现下得到同一串 effects。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxMIMEDepth = 16

// FormatEmail 解析原始 DATA，返回规范文本。
func FormatEmail(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	headers, body := splitHeadersBody(normalized)
	var out strings.Builder
	for _, item := range []struct{ key, label string }{
		{"from", "From"}, {"to", "To"}, {"cc", "Cc"}, {"subject", "Subject"},
	} {
		var values []string
		for _, header := range headers {
			if header.name != item.key {
				continue
			}
			if value := decodeHeaderValue(header.value); value != "" {
				values = append(values, value)
			}
		}
		if len(values) > 0 {
			out.WriteString(item.label)
			out.WriteString(": ")
			out.WriteString(strings.Join(values, ", "))
			out.WriteByte('\n')
		}
	}
	var parts []mimePart
	collectMIMEParts(headers, body, 0, &parts)
	for _, part := range parts {
		if part.attachment {
			fmt.Fprintf(&out, "attachment %s (%s, %d bytes, sha256:%s)\n", part.filename, part.mediaType, len(part.bytes), sha256Hex(part.bytes))
			continue
		}
		out.WriteString("part ")
		out.WriteString(part.mediaType)
		out.WriteByte('\n')
		text := strings.TrimRight(part.text, "\n")
		if text != "" {
			out.WriteString(text)
			out.WriteByte('\n')
		}
	}
	return out.String()
}

type mimeHeader struct {
	name  string
	value string
}

type mimePart struct {
	mediaType  string
	text       string
	attachment bool
	filename   string
	bytes      []byte
}

// splitHeadersBody 把（已统一为 LF 的）邮件/part 拆成展开后的
// (小写名字, 值) 头和正文。
func splitHeadersBody(input string) ([]mimeHeader, string) {
	var headerBlock, body string
	switch {
	case strings.HasPrefix(input, "\n"):
		headerBlock, body = "", input[1:]
	case strings.Contains(input, "\n\n"):
		index := strings.Index(input, "\n\n")
		headerBlock, body = input[:index], input[index+2:]
	default:
		firstLine := input
		if index := strings.IndexByte(input, '\n'); index >= 0 {
			firstLine = input[:index]
		}
		firstLine = strings.TrimSuffix(firstLine, "\r")
		if strings.Contains(firstLine, ":") {
			headerBlock, body = input, ""
		} else {
			headerBlock, body = "", input
		}
	}
	var headers []mimeHeader
	for _, line := range strings.Split(headerBlock, "\n") {
		if line == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if len(headers) > 0 {
				last := &headers[len(headers)-1]
				if last.value != "" {
					last.value += " "
				}
				last.value += strings.TrimSpace(line)
			}
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		headers = append(headers, mimeHeader{asciiLower(strings.TrimSpace(name)), strings.TrimSpace(value)})
	}
	return headers, body
}

func findMIMEHeader(headers []mimeHeader, name string) (string, bool) {
	for _, header := range headers {
		if header.name == name {
			return header.value, true
		}
	}
	return "", false
}

func collectMIMEParts(headers []mimeHeader, body string, depth int, out *[]mimePart) {
	rawType, ok := findMIMEHeader(headers, "content-type")
	if !ok {
		rawType = "text/plain"
	}
	mediaType, params := parseHeaderParams(rawType)
	if mediaType == "" {
		mediaType = "text/plain"
	}

	if depth < maxMIMEDepth && strings.HasPrefix(mediaType, "multipart/") {
		if boundary := params["boundary"]; boundary != "" {
			for _, child := range splitMultipart(body, boundary) {
				childHeaders, childBody := splitHeadersBody(child)
				collectMIMEParts(childHeaders, childBody, depth+1, out)
			}
			return
		}
	}

	cte, _ := findMIMEHeader(headers, "content-transfer-encoding")
	var decoded []byte
	switch asciiLower(strings.TrimSpace(cte)) {
	case "base64":
		decoded = decodeBase64Lenient([]byte(body))
	case "quoted-printable":
		decoded = decodeQuotedPrintable([]byte(body))
	default:
		decoded = []byte(body)
	}

	dispType, dispParams := "", map[string]string{}
	if raw, ok := findMIMEHeader(headers, "content-disposition"); ok {
		dispType, dispParams = parseHeaderParams(raw)
	}
	filename, hasFilename := dispParams["filename"]
	if !hasFilename {
		filename, hasFilename = params["name"]
	}
	isAttachment := dispType == "attachment" || hasFilename || !strings.HasPrefix(mediaType, "text/")

	if isAttachment {
		if filename == "" {
			filename = "unnamed"
		}
		*out = append(*out, mimePart{mediaType: mediaType, attachment: true, filename: filename, bytes: decoded})
		return
	}
	charset := params["charset"]
	if charset == "" {
		charset = "utf-8"
	}
	text := strings.ReplaceAll(decodeCharset(decoded, charset), "\r\n", "\n")
	*out = append(*out, mimePart{mediaType: mediaType, text: text})
}

// splitMultipart 按 `--boundary` / `--boundary--` 行（RFC 2046 §5.1.1）拆分。
func splitMultipart(body, boundary string) []string {
	delim := "--" + boundary
	closeDelim := delim + "--"
	var parts []string
	partStart := -1
	pos := 0
	for pos <= len(body) {
		rest := body[pos:]
		line, next := rest, len(body)+1
		if index := strings.IndexByte(rest, '\n'); index >= 0 {
			line, next = rest[:index], pos+index+1
		}
		trimmed := strings.TrimRight(line, " \t")
		if trimmed == delim || trimmed == closeDelim {
			if partStart >= 0 {
				// 分隔行前的 LF 属于分隔行。
				end := pos - 1
				if end < partStart {
					end = partStart
				}
				parts = append(parts, body[partStart:end])
			}
			if trimmed == closeDelim {
				break
			}
			partStart = next
			if partStart > len(body) {
				partStart = len(body)
			}
		}
		if next > len(body) {
			break
		}
		pos = next
	}
	return parts
}

type mimeContinuation struct {
	ext   bool
	piece string
}

// parseHeaderParams 解析 `text/plain; charset="utf-8"; name*=UTF-8”a%20b.txt`
// 这类结构化头，包括 RFC 2231 分段和 RFC 2047 编码字。
func parseHeaderParams(raw string) (string, map[string]string) {
	segments := splitSemicolons(raw)
	main := ""
	if len(segments) > 0 {
		main = asciiLower(strings.TrimSpace(segments[0]))
	}

	plain := map[string]string{}
	extSingle := map[string]string{}
	cont := map[string]map[int]mimeContinuation{}

	for _, segment := range segments[1:] {
		key, value, ok := strings.Cut(segment, "=")
		if !ok {
			continue
		}
		key = asciiLower(strings.TrimSpace(key))
		val := unquoteParam(strings.TrimSpace(value))
		if base, extended := strings.CutSuffix(key, "*"); extended {
			if name, index, ok := splitContinuation(base); ok {
				if cont[name] == nil {
					cont[name] = map[int]mimeContinuation{}
				}
				cont[name][index] = mimeContinuation{ext: true, piece: val}
			} else {
				extSingle[base] = decodeRFC2231(val)
			}
		} else if name, index, ok := splitContinuation(key); ok {
			if cont[name] == nil {
				cont[name] = map[int]mimeContinuation{}
			}
			cont[name][index] = mimeContinuation{piece: val}
		} else {
			plain[key] = decodeHeaderValue(val)
		}
	}

	params := plain
	for _, name := range sortedKeys(cont) {
		pieces := cont[name]
		indexes := make([]int, 0, len(pieces))
		for index := range pieces {
			indexes = append(indexes, index)
		}
		sort.Ints(indexes)
		var combined strings.Builder
		anyExt := false
		for _, index := range indexes {
			piece := pieces[index]
			anyExt = anyExt || piece.ext
			combined.WriteString(piece.piece)
		}
		var decoded string
		if anyExt {
			decoded = decodeRFC2231(combined.String())
		} else {
			decoded = decodeHeaderValue(combined.String())
		}
		params[name] = decoded
	}
	for _, key := range sortedKeys(extSingle) {
		params[key] = extSingle[key]
	}
	return main, params
}

func splitContinuation(key string) (string, int, bool) {
	index := strings.LastIndexByte(key, '*')
	if index < 0 {
		return "", 0, false
	}
	name, number := key[:index], key[index+1:]
	if name == "" || number == "" {
		return "", 0, false
	}
	for i := 0; i < len(number); i++ {
		if number[i] < '0' || number[i] > '9' {
			return "", 0, false
		}
	}
	parsed, err := strconv.ParseUint(number, 10, 64)
	if err != nil {
		return "", 0, false
	}
	return name, int(parsed), true
}

// splitSemicolons 按分号拆分，引号内的分号不是分隔符，反斜杠在引号内转义。
func splitSemicolons(s string) []string {
	var out []string
	start := 0
	inQuotes := false
	escape := false
	for index, ch := range s {
		if escape {
			escape = false
			continue
		}
		switch {
		case ch == '\\' && inQuotes:
			escape = true
		case ch == '"':
			inQuotes = !inQuotes
		case ch == ';' && !inQuotes:
			out = append(out, s[start:index])
			start = index + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func unquoteParam(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	var out strings.Builder
	escaped := false
	for _, ch := range s[1 : len(s)-1] {
		if escaped {
			out.WriteRune(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		out.WriteRune(ch)
	}
	return out.String()
}

// decodeRFC2231 解码 `charset'lang'percent-encoded`。
func decodeRFC2231(s string) string {
	if charset, rest, ok := strings.Cut(s, "'"); ok {
		if _, encoded, ok := strings.Cut(rest, "'"); ok {
			return decodeCharset(percentDecode(encoded), charset)
		}
	}
	return decodeCharset(percentDecode(s), "utf-8")
}

// decodeHeaderValue 解码头值里的 RFC 2047 编码字，相邻编码字之间的
// 线性空白按 RFC 2047 §6.2 忽略。
func decodeHeaderValue(input string) string {
	trimmed := strings.TrimSpace(input)
	var out strings.Builder
	rest := trimmed
	pendingCharset := ""
	var pendingBytes []byte

	flush := func() {
		if len(pendingBytes) > 0 {
			charset := pendingCharset
			if charset == "" {
				charset = "utf-8"
			}
			out.WriteString(decodeCharset(pendingBytes, charset))
			pendingBytes = nil
		}
		pendingCharset = ""
	}

	for rest != "" {
		if charset, decoded, after, ok := parseEncodedWord(rest); ok {
			sameCharset := pendingCharset != "" && strings.EqualFold(pendingCharset, charset)
			if !sameCharset {
				flush()
				pendingCharset = charset
			}
			pendingBytes = append(pendingBytes, decoded...)
			rest = after
			whitespace := 0
			for whitespace < len(rest) && (rest[whitespace] == ' ' || rest[whitespace] == '\t') {
				whitespace++
			}
			if whitespace > 0 {
				if _, _, _, ok := parseEncodedWord(rest[whitespace:]); ok {
					rest = rest[whitespace:]
				}
			}
			continue
		}

		flush()
		if position := strings.Index(rest[1:], "=?"); position >= 0 {
			out.WriteString(rest[:position+1])
			rest = rest[position+1:]
		} else {
			out.WriteString(rest)
			break
		}
	}
	flush()
	return out.String()
}

func parseEncodedWord(s string) (string, []byte, string, bool) {
	const prefix = "=?"
	if !strings.HasPrefix(s, prefix) {
		return "", nil, "", false
	}
	afterPrefix := s[len(prefix):]
	q1 := strings.IndexByte(afterPrefix, '?')
	if q1 < 0 {
		return "", nil, "", false
	}
	charset := afterPrefix[:q1]
	if charset == "" || containsASCIIWhitespace(charset) {
		return "", nil, "", false
	}
	afterCharset := afterPrefix[q1+1:]
	q2 := strings.IndexByte(afterCharset, '?')
	if q2 < 0 {
		return "", nil, "", false
	}
	encoding := afterCharset[:q2]
	afterEncoding := afterCharset[q2+1:]
	end := strings.Index(afterEncoding, "?=")
	if end < 0 {
		return "", nil, "", false
	}
	payload := afterEncoding[:end]
	if containsASCIIWhitespace(payload) {
		return "", nil, "", false
	}
	var decoded []byte
	switch {
	case strings.EqualFold(encoding, "B"):
		decoded = decodeBase64Lenient([]byte(payload))
	case strings.EqualFold(encoding, "Q"):
		decoded = decodeQWord([]byte(payload))
	default:
		return "", nil, "", false
	}
	return charset, decoded, afterEncoding[end+2:], true
}

func containsASCIIWhitespace(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n', '\f':
			return true
		}
	}
	return false
}

func decodeQWord(input []byte) []byte {
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); {
		switch {
		case input[i] == '_':
			out = append(out, ' ')
			i++
		case input[i] == '=' && i+2 < len(input):
			hi, hiOK := hexValue(input[i+1])
			lo, loOK := hexValue(input[i+2])
			if hiOK && loOK {
				out = append(out, hi<<4|lo)
				i += 3
			} else {
				out = append(out, '=')
				i++
			}
		default:
			out = append(out, input[i])
			i++
		}
	}
	return out
}

func decodeQuotedPrintable(input []byte) []byte {
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); {
		if input[i] == '=' {
			// 软换行：`=` 后跟可选空格/制表符和 LF/CRLF。
			j := i + 1
			for j < len(input) && (input[j] == ' ' || input[j] == '\t') {
				j++
			}
			if j < len(input) && input[j] == '\r' && j+1 < len(input) && input[j+1] == '\n' {
				i = j + 2
				continue
			}
			if j < len(input) && input[j] == '\n' {
				i = j + 1
				continue
			}
			if i+2 < len(input) {
				hi, hiOK := hexValue(input[i+1])
				lo, loOK := hexValue(input[i+2])
				if hiOK && loOK {
					out = append(out, hi<<4|lo)
					i += 3
					continue
				}
			}
		}
		out = append(out, input[i])
		i++
	}
	return out
}

func hexValue(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	}
	return 0, false
}

func percentDecode(s string) []byte {
	input := []byte(s)
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); i++ {
		if input[i] == '%' && i+2 < len(input) {
			if hi, hiOK := hexValue(input[i+1]); hiOK {
				if lo, loOK := hexValue(input[i+2]); loOK {
					out = append(out, hi<<4|lo)
					i += 2
					continue
				}
			}
		}
		out = append(out, input[i])
	}
	return out
}

func decodeCharset(bytes []byte, charset string) string {
	switch asciiLower(strings.TrimSpace(charset)) {
	case "iso-8859-1", "iso8859-1", "latin1", "latin-1", "windows-1252", "cp1252":
		var out strings.Builder
		for _, b := range bytes {
			out.WriteRune(rune(b))
		}
		return out.String()
	default:
		return utf8Lossy(bytes)
	}
}

// utf8Lossy 复刻 Rust String::from_utf8_lossy 的替换规则：每个非法
// 子序列（或末尾不完整序列）替换为一个 U+FFFD，而不是把连续非法字节
// 合成一个替换符。
func utf8Lossy(bytes []byte) string {
	var out strings.Builder
	for len(bytes) > 0 {
		r, size := utf8.DecodeRune(bytes)
		if r != utf8.RuneError || size > 1 {
			out.Write(bytes[:size])
			bytes = bytes[size:]
			continue
		}
		invalid, incomplete := utf8InvalidLen(bytes)
		if incomplete {
			out.WriteRune(utf8.RuneError)
			break
		}
		if invalid < 1 {
			invalid = 1
		}
		out.WriteRune(utf8.RuneError)
		bytes = bytes[invalid:]
	}
	return out.String()
}

// utf8InvalidLen 返回 Rust Utf8Error::error_len 对应的非法前缀长度；
// incomplete 表示输入在合法前缀处结束（Rust 的 error_len() == None）。
func utf8InvalidLen(bytes []byte) (int, bool) {
	lead := bytes[0]
	isContinuation := func(b byte) bool { return b >= 0x80 && b <= 0xBF }
	switch {
	case lead < 0x80:
		return 1, false
	case lead < 0xC2:
		return 1, false
	case lead < 0xE0:
		if len(bytes) < 2 {
			return 0, true
		}
		if !isContinuation(bytes[1]) {
			return 1, false
		}
		return 0, false
	case lead < 0xF0:
		if len(bytes) < 2 {
			return 0, true
		}
		second := bytes[1]
		if (lead == 0xE0 && second < 0xA0) || (lead == 0xED && second >= 0xA0) {
			return 1, false
		}
		if !isContinuation(second) {
			return 1, false
		}
		if len(bytes) < 3 {
			return 0, true
		}
		if !isContinuation(bytes[2]) {
			return 2, false
		}
		return 0, false
	case lead < 0xF5:
		if len(bytes) < 2 {
			return 0, true
		}
		second := bytes[1]
		if (lead == 0xF0 && second < 0x90) || (lead == 0xF4 && second > 0x8F) {
			return 1, false
		}
		if !isContinuation(second) {
			return 1, false
		}
		if len(bytes) < 3 {
			return 0, true
		}
		if !isContinuation(bytes[2]) {
			return 2, false
		}
		if len(bytes) < 4 {
			return 0, true
		}
		if !isContinuation(bytes[3]) {
			return 3, false
		}
		return 0, false
	default:
		return 1, false
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func asciiLower(s string) string {
	bytes := []byte(s)
	for i, b := range bytes {
		if b >= 'A' && b <= 'Z' {
			bytes[i] = b + ('a' - 'A')
		}
	}
	return string(bytes)
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
