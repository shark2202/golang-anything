package obligations

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	apppkg "golang-anything/internal/app"
)

// StandingSchema 是 --check 的格式。
const StandingSchema = "golang-anything/standing@1"

// Blocker 是 app lift 前必须解决的一件事。
type Blocker struct {
	Kind   string `json:"kind"`
	Family Family `json:"family,omitempty"`
	ID     string `json:"id,omitempty"`
	Reason string `json:"reason"`
}

// Standing 是义务账本的判定。
type Standing struct {
	Schema   string         `json:"schema"`
	Passed   bool           `json:"passed"`
	Shape    string         `json:"shape"`
	Families []FamilyReport `json:"families"`
	Blockers []Blocker      `json:"blockers"`
}

// Check 判定账本是否 standing：每项义务都有证据或被明确放弃/绑定，
// 每个无法证明完整的家族都有与当前指纹一致的 attestation，且没有无法命名的 site。
func Check(ledger Ledger, ev Evidence, dec Decisions) Standing {
	standing := Standing{Schema: StandingSchema, Shape: ledger.Shape, Families: ledger.Families, Blockers: []Blocker{}}
	for _, o := range ledger.Obligations {
		if covered(ev, o.ID) || dec.Waived(o.ID) || dec.Bound(o.ID) {
			continue
		}
		standing.Blockers = append(standing.Blockers, Blocker{
			Kind: "evidence", Family: o.Family, ID: o.ID,
			Reason: "没有录制用例覆盖它；补用例，或由人 waive/bind",
		})
	}
	for _, f := range ledger.Families {
		switch {
		case f.Completeness == Complete:
		case f.Completeness.IsOpen():
			standing.Blockers = append(standing.Blockers, Blocker{
				Kind: "family-open", Family: f.Family,
				Reason: fmt.Sprintf("%s 是 %s：还有已知未列出的项", f.Family, f.Completeness),
			})
		case f.Completeness.NeedsAttestation():
			if !dec.Attested(f.Family, Fingerprint(ledger, f.Family)) {
				standing.Blockers = append(standing.Blockers, Blocker{
					Kind: "attest", Family: f.Family,
					Reason: fmt.Sprintf("%s 是 %s：需要一个人 attest（账本变化后要重新 attest）", f.Family, f.Completeness),
				})
			}
		}
	}
	for _, u := range ledger.Unresolved {
		standing.Blockers = append(standing.Blockers, Blocker{
			Kind: "unresolved", Family: u.Family, Reason: u.Site + "：" + u.Reason,
		})
	}
	standing.Passed = len(standing.Blockers) == 0
	return standing
}

// CheckWithFallbacks 在 Check 之上读取 go/obligations-fallbacks.jsonl：存下来的
// outside/unreadable 条目在补用例、被账本解释或被 waive/bind 之前继续阻塞。
func CheckWithFallbacks(root string, ledger Ledger, ev Evidence, dec Decisions) (Standing, error) {
	standing := Check(ledger, ev, dec)
	entries, err := StoredFallbacks(root)
	if err != nil {
		return standing, err
	}
	if len(entries) == 0 {
		return standing, nil
	}
	cases, _ := apppkg.ReadCases(root)
	httpCases := readHTTPRoutes(root)
	for _, entry := range entries {
		e := classifyFallback(entry, ledger, dec, cases, httpCases)
		if e.Classification == "outside" || e.Classification == "unreadable" {
			standing.Blockers = append(standing.Blockers, Blocker{
				Kind: "fallback", ID: e.ID,
				Reason: e.Reason + "；补一条 app record 用例，或由人 waive",
			})
		}
	}
	standing.Passed = len(standing.Blockers) == 0
	return standing, nil
}

// WriteLedger 把账本写到 go/OBLIGATIONS.json。
func WriteLedger(root string, ledger Ledger) (string, error) {
	path := filepath.Join(root, filepath.FromSlash(LedgerFile))
	if err := checkInside(root, path); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, append(b, '\n'), 0o644)
}

// WriteEvidence 把证据写到 go/OBLIGATIONS.evidence.json。
func WriteEvidence(root string, ev Evidence) (string, error) {
	path := filepath.Join(root, filepath.FromSlash(EvidenceFile))
	if err := checkInside(root, path); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, append(b, '\n'), 0o644)
}
