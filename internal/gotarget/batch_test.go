package gotarget

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// --batch function:param 生成的类必须在端口包里编译，并且 Run/Rank 的结果与
// 逐次调用一致（顺序保持，Rank 按结果好坏排序）。
func TestBatchSourceRunsAndRanks(t *testing.T) {
	dir := t.TempDir()
	m := model.Manifest{
		Lang: model.Python, Package: "slug", GoModule: "golang-anything.local/slug",
		Unit: "slug.py", SourceRoot: dir, Root: dir,
		Functions: []model.Func{
			{
				Name: "slugify", GoName: "Slugify",
				Params: []model.Param{{Name: "text", Type: model.Type{Kind: model.String}},
					{Name: "max", Type: model.Type{Kind: model.Int32}}},
				Results: []model.Type{{Kind: model.String}}, Fallible: true,
			},
			{
				Name: "score", GoName: "Score",
				Params:  []model.Param{{Name: "text", Type: model.Type{Kind: model.String}}},
				Results: []model.Type{{Kind: model.Float64}}, Fallible: false,
			},
		},
		Batches: []model.Batch{
			{Function: "slugify", Param: "text"},
			{Function: "score", Param: "text"},
		},
	}
	if err := WritePort(m, dir, true); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "batch.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"type SlugifyBatch struct",
		"func (b *SlugifyBatch) Run(max int32) ([]string, error)",
		"type ScoreBatch struct",
		"func (b *ScoreBatch) Rank(min float64) []int",
	} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("batch.go 缺少 %q：\n%s", want, body)
		}
	}
	impl := `package slug

import (
	"fmt"
	"strings"
)

func Slugify(text string, maxLength int32) (string, error) {
	if maxLength < 0 {
		return "", fmt.Errorf("negative")
	}
	out := strings.ToLower(text)
	if int32(len(out)) > maxLength {
		out = out[:maxLength]
	}
	return out, nil
}

func Score(text string) float64 { return float64(len(text)) }
`
	if err := os.WriteFile(filepath.Join(dir, "port.go"), []byte(impl), 0o644); err != nil {
		t.Fatal(err)
	}
	test := `package slug

import "testing"

func TestBatch(t *testing.T) {
	slug, err := NewSlugifyBatch([]string{"ABC", "DE"}).Run(10)
	if err != nil || len(slug) != 2 || slug[0] != "abc" || slug[1] != "de" {
		t.Fatalf("run = %v, %v", slug, err)
	}
	rank := NewScoreBatch([]string{"a", "bbb", "cc"}).Rank(2)
	if len(rank) != 2 || rank[0] != 1 || rank[1] != 2 {
		t.Fatalf("rank = %v", rank)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "batch_test.go"), []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	out, err := proc.Run(cmd, 2*time.Minute)
	if err != nil {
		t.Fatalf("go test: %v\n%s", err, out)
	}
}
