package cli

import (
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/proc"
)

const swiftPort = `package slug

import (
	"fmt"
	"math"
)

func Add(a int64, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, fmt.Errorf("trap: overflow")
	}
	return a + b, nil
}

func Greet(name string) (string, error) { return "Hello, " + name, nil }

func Scale(x float64) (float64, error) { return x * 2.5, nil }

func Clamp(x float32) (float32, error) {
	if x < 0 {
		return 0, nil
	}
	if x > 1 {
		return 1, nil
	}
	return x, nil
}

func Sum(xs []int64) (int64, error) {
	var total int64
	for _, x := range xs {
		if (x > 0 && total > math.MaxInt64-x) || (x < 0 && total < math.MinInt64-x) {
			return 0, fmt.Errorf("trap: overflow")
		}
		total += x
	}
	return total, nil
}

func Lookup(m map[string]int64, key string) (int64, error) {
	if v, ok := m[key]; ok {
		return v, nil
	}
	return -1, nil
}

func Pick(flag bool) (string, error) {
	if flag {
		return "yes", nil
	}
	return "no", nil
}

func Maybe(x *int64) (int64, error) {
	if x == nil {
		return 0, nil
	}
	return *x, nil
}

func Fail(x int64) (int64, error) {
	if x < 0 {
		return 0, fmt.Errorf("NSError: negative")
	}
	return x, nil
}
`

func TestSwiftLoop(t *testing.T) {
	swiftc, ok := proc.FindSwift()
	if !ok {
		t.Skip("no swiftc")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/swift", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "Slug.swift", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(swiftPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port, "--swiftc", swiftc); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}
