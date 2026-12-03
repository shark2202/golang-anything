package obligations

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	apppkg "golang-anything/internal/app"
)

// WaiveEntry 是一个人放弃的单项义务。
type WaiveEntry struct {
	ID     string `toml:"id"`
	Reason string `toml:"reason"`
}

// AttestEntry 是一个人对某个家族的背书；指纹变化时失效。
type AttestEntry struct {
	Family      Family `toml:"family"`
	Reason      string `toml:"reason"`
	Fingerprint string `toml:"fingerprint"`
}

// BindEntry 是把一项义务绑到已存在实现上（没有 ADR）。
type BindEntry struct {
	ID     string `toml:"id"`
	Reason string `toml:"reason"`
}

// Decisions 是两个 TOML 文件的合并视图。
type Decisions struct {
	Waive  []WaiveEntry  `toml:"waive"`
	Attest []AttestEntry `toml:"attest"`
	Bind   []BindEntry   `toml:"bind"`
}

// Waived 报告 id 是否被放弃。
func (d Decisions) Waived(id string) bool {
	for _, w := range d.Waive {
		if w.ID == id {
			return true
		}
	}
	return false
}

// Bound 报告 id 是否被绑定。
func (d Decisions) Bound(id string) bool {
	for _, b := range d.Bind {
		if b.ID == id {
			return true
		}
	}
	return false
}

// Attested 报告 family 是否有与当前指纹一致的背书。
func (d Decisions) Attested(family Family, fingerprint string) bool {
	for _, a := range d.Attest {
		if a.Family == family && a.Fingerprint == fingerprint {
			return true
		}
	}
	return false
}

// LoadDecisions 读取两个文件；不存在视作空。
func LoadDecisions(root string) (Decisions, error) {
	var out Decisions
	if err := decodeTOML(filepath.Join(root, DecisionsFile), &out); err != nil {
		return out, err
	}
	if err := decodeTOML(filepath.Join(root, BindingsFile), &out); err != nil {
		return out, err
	}
	return out, nil
}

func decodeTOML(path string, out *Decisions) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var file Decisions
	md, err := toml.Decode(string(b), &file)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return fmt.Errorf("%s: 未知字段 %s", path, undecoded[0].String())
	}
	out.Waive = append(out.Waive, file.Waive...)
	out.Attest = append(out.Attest, file.Attest...)
	out.Bind = append(out.Bind, file.Bind...)
	return nil
}

// Waive 放弃当前没有证据的义务。items 是精确 id 或带 * 的模式，展开为
// 今天真正阻塞的 id；不是阻塞项、已经放弃或理由为空都拒绝。
func Waive(root string, items []string, reason string) ([]string, error) {
	ledger, err := Build(root, "")
	if err != nil {
		return nil, err
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		return nil, err
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		return nil, err
	}
	if err := validReason(reason); err != nil {
		return nil, err
	}
	var add []string
	for _, item := range items {
		ids, err := expandItems(ledger, ev, dec, item)
		if err != nil {
			fids, ferr := expandFallbackItems(root, ledger, dec, item)
			if ferr != nil {
				return nil, err
			}
			ids = fids
		}
		for _, id := range ids {
			if dec.Waived(id) {
				return nil, fmt.Errorf("%s 已经放弃", id)
			}
			if dec.Bound(id) {
				return nil, fmt.Errorf("%s 已经绑定", id)
			}
			if !contains(add, id) {
				add = append(add, id)
			}
		}
	}
	if len(add) == 0 {
		return nil, fmt.Errorf("没有需要放弃的义务")
	}
	dec.Waive = append(dec.Waive, entriesFor(add, reason)...)
	if err := writeDecisions(root, dec); err != nil {
		return nil, err
	}
	if err := appendADR(root, "Waive", add, reason); err != nil {
		return nil, err
	}
	return add, nil
}

// Bind 把没有证据的义务绑到已存在的实现；按 rust-anything 的规则，绑定
// 不写 ADR，也不写决策条目。
func Bind(root string, items []string, reason string) ([]string, error) {
	ledger, err := Build(root, "")
	if err != nil {
		return nil, err
	}
	ev, err := CollectEvidence(root, ledger)
	if err != nil {
		return nil, err
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		return nil, err
	}
	if err := validReason(reason); err != nil {
		return nil, err
	}
	var add []string
	for _, item := range items {
		ids, err := expandItems(ledger, ev, dec, item)
		if err != nil {
			fids, ferr := expandFallbackItems(root, ledger, dec, item)
			if ferr != nil {
				return nil, err
			}
			ids = fids
		}
		for _, id := range ids {
			if dec.Bound(id) {
				return nil, fmt.Errorf("%s 已经绑定", id)
			}
			if dec.Waived(id) {
				return nil, fmt.Errorf("%s 已经放弃", id)
			}
			if !contains(add, id) {
				add = append(add, id)
			}
		}
	}
	if len(add) == 0 {
		return nil, fmt.Errorf("没有需要绑定的义务")
	}
	for _, id := range add {
		dec.Bind = append(dec.Bind, BindEntry{ID: id, Reason: reason})
	}
	if err := writeBindings(root, dec); err != nil {
		return nil, err
	}
	return add, nil
}

// Attest 背书一个无法证明完整的家族；同一指纹只接受一次。
func Attest(root string, families []Family, reason string) ([]Family, error) {
	ledger, err := Build(root, "")
	if err != nil {
		return nil, err
	}
	dec, err := LoadDecisions(root)
	if err != nil {
		return nil, err
	}
	if err := validReason(reason); err != nil {
		return nil, err
	}
	var out []Family
	for _, family := range families {
		var found *FamilyReport
		for i := range ledger.Families {
			if ledger.Families[i].Family == family {
				found = &ledger.Families[i]
			}
		}
		if found == nil {
			return nil, fmt.Errorf("未知家族 %s", family)
		}
		if found.Completeness == Complete {
			return nil, fmt.Errorf("%s 已经 complete，不需要 attest", family)
		}
		if found.Completeness.IsOpen() {
			return nil, fmt.Errorf("%s 是 %s：还有已知未列出的项，attest 不能把它关掉", family, found.Completeness)
		}
		fp := Fingerprint(ledger, family)
		if dec.Attested(family, fp) {
			return nil, fmt.Errorf("%s 在当前账本下已经 attest", family)
		}
		dec.Attest = append(dec.Attest, AttestEntry{Family: family, Reason: reason, Fingerprint: fp})
		if !containsFamily(out, family) {
			out = append(out, family)
		}
	}
	if err := writeDecisions(root, dec); err != nil {
		return nil, err
	}
	names := make([]string, len(out))
	for i, f := range out {
		names[i] = string(f)
	}
	if err := appendADR(root, "Attest", names, reason); err != nil {
		return nil, err
	}
	return out, nil
}

// expandFallbackItems 把 fallback:... id 展开成当前阻塞的存储条目；
// 已有用例/账本解释或已经 waive/bind 的不再接受。
func expandFallbackItems(root string, ledger Ledger, dec Decisions, item string) ([]string, error) {
	entries, err := StoredFallbacks(root)
	if err != nil {
		return nil, err
	}
	cases, _ := apppkg.ReadCases(root)
	httpCases := readHTTPRoutes(root)
	var out []string
	for _, entry := range entries {
		e := classifyFallback(entry, ledger, dec, cases, httpCases)
		if e.Classification != "outside" && e.Classification != "unreadable" {
			continue
		}
		if e.ID == item || (strings.Contains(item, "*") && globMatch(item, e.ID)) {
			if !contains(out, e.ID) {
				out = append(out, e.ID)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 不匹配任何当前阻塞的 fallback", item)
	}
	sort.Strings(out)
	return out, nil
}

func expandItems(ledger Ledger, ev Evidence, dec Decisions, item string) ([]string, error) {
	item = strings.TrimSpace(item)
	if item == "" {
		return nil, fmt.Errorf("空的义务 id")
	}
	// 先按精确 id 比较，再把它当模式。
	for _, o := range ledger.Obligations {
		if o.ID == item {
			if covered(ev, o.ID) {
				return nil, fmt.Errorf("%s 已有录制证据，不需要放弃", o.ID)
			}
			return []string{o.ID}, nil
		}
	}
	var out []string
	for _, o := range ledger.Obligations {
		if !strings.Contains(item, "*") {
			continue
		}
		if !globMatch(item, o.ID) || covered(ev, o.ID) {
			continue
		}
		out = append(out, o.ID)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 不匹配任何当前阻塞的义务", item)
	}
	sort.Strings(out)
	return out, nil
}

func covered(ev Evidence, id string) bool {
	entry := ev.For(id)
	return entry != nil && !entry.Uncovered
}

func globMatch(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for i := 1; i < len(parts); i++ {
		if parts[i] == "" {
			continue
		}
		at := strings.Index(s, parts[i])
		if at < 0 {
			return false
		}
		s = s[at+len(parts[i]):]
	}
	return strings.HasSuffix(pattern, "*") || s == ""
}

func validReason(reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("理由不能为空")
	}
	if strings.Contains(reason, "\n") {
		return fmt.Errorf("理由只能是一行")
	}
	return nil
}

func entriesFor(ids []string, reason string) []WaiveEntry {
	out := make([]WaiveEntry, 0, len(ids))
	for _, id := range ids {
		out = append(out, WaiveEntry{ID: id, Reason: reason})
	}
	return out
}

func containsFamily(list []Family, f Family) bool {
	for _, x := range list {
		if x == f {
			return true
		}
	}
	return false
}

func writeDecisions(root string, dec Decisions) error {
	var b strings.Builder
	for _, w := range dec.Waive {
		b.WriteString("\n[[waive]]\n")
		fmt.Fprintf(&b, "id = %s\nreason = %s\n", quote(w.ID), quote(w.Reason))
	}
	for _, a := range dec.Attest {
		b.WriteString("\n[[attest]]\n")
		fmt.Fprintf(&b, "family = %s\nreason = %s\nfingerprint = %s\n", quote(string(a.Family)), quote(a.Reason), quote(a.Fingerprint))
	}
	return writeChecked(root, DecisionsFile, b.String())
}

func writeBindings(root string, dec Decisions) error {
	var b strings.Builder
	for _, entry := range dec.Bind {
		b.WriteString("\n[[bind]]\n")
		fmt.Fprintf(&b, "id = %s\nreason = %s\n", quote(entry.ID), quote(entry.Reason))
	}
	return writeChecked(root, BindingsFile, b.String())
}

func appendADR(root, action string, ids []string, reason string) error {
	path := filepath.Join(root, DecisionsDoc)
	if err := checkInside(root, path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "\n## Obligation %s: %s\n\n%s\n", action, strings.Join(ids, ", "), reason); err != nil {
		return err
	}
	return nil
}

func writeChecked(root, rel, text string) error {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := checkInside(root, path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	// 写出去的文本必须能被自己的读取器读回。
	var check Decisions
	return decodeTOML(path, &check)
}

func checkInside(root, path string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRoot, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s 在仓库外", path)
	}
	return nil
}

func quote(s string) string {
	return strconv.Quote(s)
}
