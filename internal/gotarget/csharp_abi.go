package gotarget

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/proc"
)

// csharpABICheck 用 dotnet 加载共享库并检查 GoCall/GoFree、未知函数、
// 非法 JSON、参数不足与重复释放。C# 单元不应要求 Python。
func csharpABICheck(build SharedBuild, fn string, required int, fail func(detail, fix string) Check) Check {
	dotnet, ok := proc.FindDotnet()
	if !ok {
		return fail("没有可运行的 .NET SDK（dotnet）", "安装 .NET SDK，或把 dotnet 放到 PATH")
	}
	dir, err := os.MkdirTemp("", "golang-anything-cs-abi-")
	if err != nil {
		return fail(err.Error(), "")
	}
	defer os.RemoveAll(dir)
	proj := `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>Exe</OutputType>
    <TargetFramework>net8.0</TargetFramework>
    <Nullable>enable</Nullable>
    <LangVersion>latest</LangVersion>
    <RollForward>Major</RollForward>
    <ImplicitUsings>disable</ImplicitUsings>
  </PropertyGroup>
</Project>
`
	if err := os.WriteFile(filepath.Join(dir, "Probe.csproj"), []byte(proj), 0o644); err != nil {
		return fail(err.Error(), "")
	}
	if err := os.WriteFile(filepath.Join(dir, "Program.cs"), []byte(csharpABIProbe), 0o644); err != nil {
		return fail(err.Error(), "")
	}
	cmd := exec.Command(dotnet, "run", "--project", "Probe.csproj", "--", build.Lib, fn, strconv.Itoa(required))
	cmd.Dir = dir
	cmd.Env = csharpEnv()
	output, err := proc.Run(cmd, 10*time.Minute)
	if err != nil {
		return fail(strings.TrimSpace(output), "检查 C ABI、错误映射和 GoFree")
	}
	if !strings.Contains(output, "abi ok") {
		return fail(strings.TrimSpace(output), "检查 C ABI、错误映射和 GoFree")
	}
	return Check{Name: "abi", Passed: true, Detail: "库加载、错误映射和释放通过（" + filepath.Base(build.Lib) + "）"}
}

const csharpABIProbe = `using System;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;

internal static class Program
{
    [UnmanagedFunctionPointer(CallingConvention.Cdecl)]
    private delegate IntPtr GoCallFn(byte[] fn, byte[] args);

    [UnmanagedFunctionPointer(CallingConvention.Cdecl)]
    private delegate void GoFreeFn(IntPtr p);

    private static int Main(string[] args)
    {
        var lib = NativeLibrary.Load(args[0]);
        var fn = args[1];
        var required = int.Parse(args[2]);
        var call = Marshal.GetDelegateForFunctionPointer<GoCallFn>(NativeLibrary.GetExport(lib, "GoCall"));
        var free = Marshal.GetDelegateForFunctionPointer<GoFreeFn>(NativeLibrary.GetExport(lib, "GoFree"));
        string CallRaw(string name, string payload)
        {
            var p = call(Utf8(name), Utf8(payload));
            if (p == IntPtr.Zero) throw new Exception("GoCall 返回 NULL");
            try { return Marshal.PtrToStringUTF8(p) ?? ""; }
            finally { free(p); }
        }
        void ExpectError(string name, string payload, string why)
        {
            using var doc = JsonDocument.Parse(CallRaw(name, payload));
            if (!doc.RootElement.TryGetProperty("err", out _))
            {
                throw new Exception(why + "：期望错误");
            }
        }
        ExpectError("__golang_anything_missing__", "[]", "未知函数");
        ExpectError(fn, "{not json", "非法 JSON");
        if (required > 0) ExpectError(fn, "[]", "参数不足");
        for (var i = 0; i < 200; i++) ExpectError("__golang_anything_missing__", "[]", "未知函数");
        Console.WriteLine("abi ok");
        return 0;
    }

    private static byte[] Utf8(string text)
    {
        var bytes = Encoding.UTF8.GetBytes(text);
        Array.Resize(ref bytes, bytes.Length + 1);
        return bytes;
    }
}
`
