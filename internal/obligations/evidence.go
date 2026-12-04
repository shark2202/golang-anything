package obligations

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang-anything/internal/analyze"
	apppkg "golang-anything/internal/app"
	"golang-anything/internal/cases"
	"golang-anything/internal/gotarget"
)

// EvidenceSchema 是证据格式。
const EvidenceSchema = "golang-anything/evidence@1"

// EvidenceEntry 是一项义务的证据。
type EvidenceEntry struct {
	ID        string   `json:"id"`
	Family    Family   `json:"family"`
	Covered   []string `json:"covered"`
	Uncovered bool     `json:"uncovered"`
	Candidate string   `json:"candidate,omitempty"`
}

// Evidence 把账本中的义务连到录制用例。
type Evidence struct {
	Schema      string          `json:"schema"`
	Obligations []EvidenceEntry `json:"obligations"`
}

// CollectEvidence 读取仓库下的端口录制与整应用录制，链接到账本义务。
func CollectEvidence(root string, ledger Ledger) (Evidence, error) {
	ev := Evidence{Schema: EvidenceSchema, Obligations: []EvidenceEntry{}}
	byID := map[string]int{}
	for _, o := range ledger.Obligations {
		byID[o.ID] = len(ev.Obligations)
		ev.Obligations = append(ev.Obligations, EvidenceEntry{ID: o.ID, Family: o.Family, Covered: []string{}})
	}
	ports, err := analyze.Ports(root)
	if err != nil {
		return ev, err
	}
	for _, port := range ports {
		dir := port.Dir
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, filepath.FromSlash(dir))
		}
		m, err := gotarget.ReadManifest(dir)
		if err != nil || m.Unit == "" {
			continue
		}
		f, err := os.Open(filepath.Join(dir, "cases.jsonl"))
		if err != nil {
			continue
		}
		recs, err := cases.ReadRecorded(f)
		f.Close()
		if err != nil {
			continue
		}
		for i, rec := range recs {
			ref := fmt.Sprintf("%s/cases.jsonl:%d", filepath.ToSlash(port.Dir), i+1)
			if idx, ok := byID["export:"+m.Unit+"#"+rec.Fn]; ok {
				if !contains(ev.Obligations[idx].Covered, ref) {
					ev.Obligations[idx].Covered = append(ev.Obligations[idx].Covered, ref)
				}
			}
			if rec.Err == nil {
				continue
			}
			for idx, o := range ledger.Obligations {
				if o.Family == FamilyErrorPath && o.Unit == m.Unit && o.Name == rec.Fn {
					if !contains(ev.Obligations[idx].Covered, ref) {
						ev.Obligations[idx].Covered = append(ev.Obligations[idx].Covered, ref)
					}
				}
			}
		}
	}
	// 整应用录制覆盖命令/flag/路由。
	config, err := apppkg.LoadConfig(root)
	if err != nil {
		return ev, err
	}
	if config != nil {
		if casesList, err := apppkg.ReadCases(root); err == nil {
			for _, c := range casesList {
				ids := surfaceIDs(c.Args)
				for _, id := range ids {
					if idx, ok := byID[id]; ok {
						if !contains(ev.Obligations[idx].Covered, "case:"+c.Name) {
							ev.Obligations[idx].Covered = append(ev.Obligations[idx].Covered, "case:"+c.Name)
						}
					}
				}
				for key := range c.Env {
					if idx, ok := byID["env:"+key]; ok {
						if !contains(ev.Obligations[idx].Covered, "case:"+c.Name) {
							ev.Obligations[idx].Covered = append(ev.Obligations[idx].Covered, "case:"+c.Name)
						}
					}
				}
				for _, key := range c.EnvRemove {
					if idx, ok := byID["env:"+key]; ok {
						if !contains(ev.Obligations[idx].Covered, "case:"+c.Name) {
							ev.Obligations[idx].Covered = append(ev.Obligations[idx].Covered, "case:"+c.Name)
						}
					}
				}
			}
		}
		if config.HTTP != nil {
			if b, err := os.ReadFile(filepath.Join(apppkg.CasesPath(root), "http", "cases.jsonl")); err == nil {
				for _, line := range strings.Split(string(b), "\n") {
					line = strings.TrimSpace(line)
					if line == "" {
						continue
					}
					var c httpCase
					if json.Unmarshal([]byte(line), &c) != nil {
						continue
					}
					method := c.Request.Method
					if method == "" {
						method = "GET"
					}
					for idx, o := range ledger.Obligations {
						if o.Family != FamilyRoute {
							continue
						}
						om, op := splitRoute(o.Name)
						if (om == method || om == "ANY" || om == "ALL") && routeMatches(op, c.Request.Path) {
							if !contains(ev.Obligations[idx].Covered, "case:"+c.Name) {
								ev.Obligations[idx].Covered = append(ev.Obligations[idx].Covered, "case:"+c.Name)
							}
						}
					}
				}
			}
		}
	}
	for i := range ev.Obligations {
		entry := &ev.Obligations[i]
		sort.Strings(entry.Covered)
		if len(entry.Covered) == 0 {
			entry.Uncovered = true
			entry.Candidate = candidateFor(entry)
		}
	}
	return ev, nil
}

func candidateFor(entry *EvidenceEntry) string {
	switch entry.Family {
	case FamilyExport:
		return "golang-anything record <port>（或 --inputs 补一条调用这个导出的用例）"
	case FamilyCommand, FamilyFlag:
		return "golang-anything app record <repo> -- <command>"
	case FamilyRoute:
		return "golang-anything app record <repo> --http -- <command>"
	default:
		return "补一条覆盖它的用例"
	}
}

func surfaceIDs(args []string) []string {
	var ids []string
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if i == 0 && isCLIWord(arg) {
			ids = append(ids, "command:"+arg)
		}
		if strings.HasPrefix(arg, "--") {
			name, _, _ := strings.Cut(arg[2:], "=")
			if validCLIName(name) {
				ids = append(ids, "flag:"+name)
			}
		} else if strings.HasPrefix(arg, "-") && len(arg) == 2 && isLetter(rune(arg[1])) {
			ids = append(ids, "flag:"+string(arg[1]))
		}
	}
	return ids
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// EvidenceFor 返回 id 的证据条目。
func (e Evidence) For(id string) *EvidenceEntry {
	for i := range e.Obligations {
		if e.Obligations[i].ID == id {
			return &e.Obligations[i]
		}
	}
	return nil
}
