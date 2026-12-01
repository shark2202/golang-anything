package gotarget

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PortRules 管理仓库的 RULES.md。
type PortRules struct {
	Path  string   `json:"path"`
	Rules []string `json:"rules"`
	Added []string `json:"added,omitempty"`
}

// UpdateRules 读取/创建 RULES.md，追加去重后的规则。
func UpdateRules(root string, add []string) (PortRules, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return PortRules{}, err
	}
	path := filepath.Join(root, "RULES.md")
	var rules []string
	if b, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "- ") {
				rules = append(rules, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return PortRules{}, err
	}
	seen := map[string]bool{}
	for _, r := range rules {
		seen[r] = true
	}
	var added []string
	for _, r := range add {
		r = strings.TrimSpace(r)
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		rules = append(rules, r)
		added = append(added, r)
	}
	var b strings.Builder
	b.WriteString("# Porting rules\n\n")
	b.WriteString("Rules for porting this repository to Go. Keep them short and checkable.\n\n")
	for _, r := range rules {
		b.WriteString("- " + r + "\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return PortRules{}, err
	}
	return PortRules{Path: path, Rules: rules, Added: added}, nil
}
