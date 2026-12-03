package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/proc"
)

// csharpPort 是 testdata/csharp 的 Go 端口。参数与错误形状必须和原程序
// 一致：int 映射为 int32，List<int> 映射为 []int32，异常写成
// "异常类型: 消息"。
const csharpPort = `package slug

import "fmt"

func Add(a int32, b int32) (int32, error) {
	return a + b, nil
}

func Greet(name string, ending string) (string, error) {
	return "Hello, " + name + ending, nil
}

func Sum(xs []int32) (int32, error) {
	var total int32
	for _, x := range xs {
		total += x
	}
	return total, nil
}

func Abs(x int32) (int32, error) {
	if x < 0 {
		return 0, fmt.Errorf("System.ArgumentException: x must not be negative")
	}
	return x, nil
}

func Or(value *int32, fallback int32) (int32, error) {
	if value == nil {
		return fallback, nil
	}
	return *value, nil
}

func Get(m map[string]int32, key string) (int32, error) {
	if value, ok := m[key]; ok {
		return value, nil
	}
	return -1, nil
}

func pointNum(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	case int:
		return int64(n)
	}
	return 0
}

func Move(point map[string]any, dx int32, dy int32) (map[string]any, error) {
	return map[string]any{
		"X": pointNum(point["X"]) + int64(dx),
		"Y": pointNum(point["Y"]) + int64(dy),
	}, nil
}

func Make(x int32) (map[string]any, error) {
	return map[string]any{"X": int64(x), "Y": int64(x * 2)}, nil
}

func Nested() (int32, error) {
	return 0, fmt.Errorf("Acme.Textkit.Failures+Boom: nested")
}

func Shout(text string) error {
	fmt.Println(text)
	return nil
}

func BumpCount(m map[string]int32) error {
	m["x"]++
	return nil
}

func SumX(points []map[string]any) (int32, error) {
	var total int32
	for _, point := range points {
		total += int32(pointNum(point["X"]))
	}
	return total, nil
}
`

func TestCSharpLoop(t *testing.T) {
	dotnet, ok := proc.FindDotnet()
	if !ok {
		t.Skip("no .NET SDK (dotnet)")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/csharp", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "Slug.cs", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(csharpPort), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port, "--dotnet", dotnet, "--messages"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code != 0 {
		t.Fatalf("diff 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}

// A port that drops the original's output or leaves an argument unchanged must
// fail diff: C# recordings carry post-call effects.
func TestCSharpEffectsCatchWrongPort(t *testing.T) {
	dotnet, ok := proc.FindDotnet()
	if !ok {
		t.Skip("no .NET SDK (dotnet)")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, "../../testdata/csharp", repo)
	port := filepath.Join(t.TempDir(), "slug")
	if code := run(t, "bridge", repo, "Slug.cs", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	wrong := strings.Replace(csharpPort, "fmt.Println(text)", "_ = text", 1)
	wrong = strings.Replace(wrong, `m["x"]++`, "_ = m", 1)
	if wrong == csharpPort {
		t.Fatal("wrong port did not replace the effects")
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(wrong), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port, "--dotnet", dotnet); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "diff", port); code == 0 {
		t.Fatal("diff accepted a port that dropped stdout and a mutation")
	}
}

// A lone surrogate is recorded as $utf16 and compared, not skipped as opaque:
// a Go string cannot hold it, so diff must report the difference (known-diffs
// is the way to accept it).
func TestCSharpLoneSurrogateIsCompared(t *testing.T) {
	dotnet, ok := proc.FindDotnet()
	if !ok {
		t.Skip("no .NET SDK (dotnet)")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "Lone.csproj"), []byte(`<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net8.0</TargetFramework></PropertyGroup></Project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "Lone.cs"), []byte(`namespace Acme;
public static class Lone { public static string Value() => "\uD800"; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(t.TempDir(), "lone")
	if code := run(t, "bridge", repo, "Lone.cs", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(`package lone

func Value() (string, error) { return "�", nil }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "record", port, "--dotnet", dotnet, "--count", "1"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	cases, err := os.ReadFile(filepath.Join(port, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cases), `"$utf16"`) {
		t.Fatalf("cases.jsonl does not hold $utf16:\n%s", cases)
	}
	if code := run(t, "diff", port); code == 0 {
		t.Fatal("diff skipped a lone-surrogate case instead of comparing it")
	}
}
