package cli

import (
	"os"
	"os/exec"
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

// The c-shared host wrapper keeps the original class API under <namespace>.Rust
// and calls the Go library through P/Invoke. Compile and run it for real.
func TestCSharpCSharedWrapper(t *testing.T) {
	dotnet, ok := proc.FindDotnet()
	if !ok {
		t.Skip("no .NET SDK (dotnet)")
	}
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "Math2.csproj"), []byte(`<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net8.0</TargetFramework><Nullable>enable</Nullable></PropertyGroup></Project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "Math2.cs"), []byte(`namespace Acme;
public record Point(int X, int Y);
public static class Math2
{
    public static int Add(int a, int b) => a + b;
    public static Point Move(Point p, int dx, int dy) => p with { X = p.X + dx, Y = p.Y + dy };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(dir, "port")
	if code := run(t, "bridge", repo, "Math2.cs", "--kind", "c-shared", "--out", port); code != 0 {
		t.Fatalf("bridge 退出码 = %d", code)
	}
	if err := os.WriteFile(filepath.Join(port, "port.go"), []byte(`package math2

func Add(a int32, b int32) (int32, error) { return a + b, nil }

func Move(p map[string]any, dx int32, dy int32) (map[string]any, error) {
	return map[string]any{"X": p["X"].(int64) + int64(dx), "Y": p["Y"].(int64) + int64(dy)}, nil
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, "build", port, "--kind", "c-shared"); code != 0 {
		t.Fatalf("build 退出码 = %d", code)
	}
	host := filepath.Join(dir, "host")
	if err := os.MkdirAll(host, 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(port, "wrapper", "csharp", "GolangAnything.cs")
	proj := "<Project Sdk=\"Microsoft.NET.Sdk\">\n  <PropertyGroup><OutputType>Exe</OutputType><TargetFramework>net8.0</TargetFramework><Nullable>enable</Nullable><LangVersion>latest</LangVersion><RollForward>Major</RollForward><EnableDefaultCompileItems>false</EnableDefaultCompileItems></PropertyGroup>\n  <ItemGroup>\n" +
		"    <Compile Include=\"" + wrapper + "\" />\n    <Compile Include=\"" + filepath.Join(repo, "Math2.cs") + "\" />\n    <Compile Include=\"Program.cs\" />\n  </ItemGroup>\n</Project>\n"
	if err := os.WriteFile(filepath.Join(host, "Host.csproj"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "Program.cs"), []byte(`using System;
var sum = Acme.Rust.Math2.Add(2, 3);
var moved = Acme.Rust.Math2.Move(new Acme.Point(1, 2), 3, 4);
Console.WriteLine($"{sum} {moved.X} {moved.Y}");
`), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(port, "libmath2.dylib")
	if _, err := os.Stat(lib); err != nil {
		lib = filepath.Join(port, "libmath2.so")
	}
	cmd := exec.Command(dotnet, "run", "--project", "Host.csproj")
	cmd.Dir = host
	cmd.Env = append(os.Environ(),
		"GOLANG_ANYTHING_LIB="+lib,
		"DOTNET_ROLL_FORWARD=Major",
		"DOTNET_CLI_TELEMETRY_OPTOUT=1",
		"DOTNET_NOLOGO=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("dotnet run: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "5 4 6" {
		t.Fatalf("wrapper output = %q", got)
	}
	if code := run(t, "record", port, "--dotnet", dotnet, "--count", "5"); code != 0 {
		t.Fatalf("record 退出码 = %d", code)
	}
	if code := run(t, "gate", port); code != 0 {
		t.Fatalf("gate 退出码 = %d", code)
	}
}
