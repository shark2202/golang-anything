package gotarget

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

// 与 rust-anything 的 harness::SECRET_NAME_PARTS / MIN_SECRET_CHARS 相同：名字里
// 出现这些片段、值至少 8 个字符的环境变量，被当成秘密。
var secretNameParts = []string{
	"SECRET", "TOKEN", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL", "API_KEY", "PRIVATE_KEY",
}

const minSecretChars = 8

type recordedSecret struct {
	Name      string
	Functions []string
}

// findRecordedSecrets 返回值出现在录制里的秘密环境变量，只带变量名与函数名，
// 永远不带值（错误信息会被贴到 issue/CI 日志里）。
func findRecordedSecrets(cases string, environ []string) []recordedSecret {
	var found []recordedSecret
	for _, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || len(value) == 0 || !utf8.ValidString(name) || !utf8.ValidString(value) {
			continue
		}
		if utf8.RuneCountInString(value) < minSecretChars {
			continue
		}
		upper := strings.ToUpper(name)
		secretName := false
		for _, part := range secretNameParts {
			if strings.Contains(upper, part) {
				secretName = true
				break
			}
		}
		if !secretName {
			continue
		}
		var fns []string
		for _, line := range strings.Split(cases, "\n") {
			if !lineHolds(line, value) {
				continue
			}
			fn := "?"
			var parsed map[string]any
			if json.Unmarshal([]byte(line), &parsed) == nil {
				if s, ok := parsed["fn"].(string); ok {
					fn = s
				} else if s, ok := parsed["class"].(string); ok {
					fn = s
				}
			}
			seen := false
			for _, have := range fns {
				if have == fn {
					seen = true
					break
				}
			}
			if !seen {
				fns = append(fns, fn)
			}
		}
		if len(fns) > 0 {
			found = append(found, recordedSecret{Name: name, Functions: fns})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found
}

// lineHolds 判一行录制是否含有 value：先按 JSON 看所有字符串（驱动可能把 < 转义，
// 不同语言的转义不同），不是 JSON 的行按原文看。
func lineHolds(line, value string) bool {
	var decoded any
	if err := json.Unmarshal([]byte(line), &decoded); err != nil {
		return strings.Contains(line, value)
	}
	return valueInJSON(decoded, value)
}

func valueInJSON(v any, value string) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, value)
	case []any:
		for _, item := range x {
			if valueInJSON(item, value) {
				return true
			}
		}
	case map[string]any:
		for key, item := range x {
			if strings.Contains(key, value) || valueInJSON(item, value) {
				return true
			}
		}
	}
	return false
}

// refuseRecordedSecrets 在 cases.jsonl 含秘密环境变量的值时拒绝这次录制：
// 这个文件是要提交的。能找到不含秘密的旧录制就放回去，否则删除（删不掉就清空）。
func refuseRecordedSecrets(casesPath string, previous []byte, hadPrevious bool, environ []string) error {
	current, err := os.ReadFile(casesPath)
	if err != nil {
		return nil
	}
	found := findRecordedSecrets(string(current), environ)
	if len(found) == 0 {
		return nil
	}
	done := "removed"
	if hadPrevious && len(findRecordedSecrets(string(previous), environ)) == 0 && os.WriteFile(casesPath, previous, 0o644) == nil {
		done = "removed, and the previous recording put back"
	} else if err := os.Remove(casesPath); err != nil {
		if err := os.WriteFile(casesPath, nil, 0o644); err != nil {
			return fmt.Errorf("录制含有环境秘密，且 %s 既不能删除也不能清空：请手工删除", casesPath)
		}
		done = "emptied"
	}
	listed := make([]string, len(found))
	for i, f := range found {
		listed[i] = fmt.Sprintf("%s (in %s)", f.Name, strings.Join(f.Functions, ", "))
	}
	return fmt.Errorf("录制含有环境秘密的值：%s；cases.jsonl 是要提交的，已被%s。用 `env -u NAME golang-anything record ...` 重新录制，或修改返回这些值的函数/输入",
		strings.Join(listed, "; "), done)
}
