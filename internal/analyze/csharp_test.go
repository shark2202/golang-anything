package analyze

import (
	"os"
	"path/filepath"
	"testing"

	"golang-anything/internal/model"
)

func TestAnalyzeCsharp(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("App/App.csproj", `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <TargetFramework>net8.0</TargetFramework>
    <AssemblyName>Acme.App</AssemblyName>
  </PropertyGroup>
  <ItemGroup>
    <PackageReference Include="Newtonsoft.Json" Version="13.0.3" />
    <PackageReference Include="Microsoft.SourceLink.GitHub" Version="8.0.0" />
  </ItemGroup>
</Project>`)
	write("App/Slug.cs", `using System;
using System.Collections.Generic;
using Newtonsoft.Json;

namespace Acme.Text
{
    public static class Slug
    {
        public static string Slugify(string text, int maxLength) { return text; }
        public static List<int> Nums(int? n) { return new List<int>(); }
        public static int Clock() { return DateTime.Now.Year; }
    }
}
`)
	write("App/obj/Generated.cs", `public static class Generated { public static int Hidden() { return 1; } }`)
	write("App/bin/Debug/Generated.cs", `public static class DebugGenerated { public static int Hidden() { return 1; } }`)
	write("App/SlugTests.cs", `using Acme.Text;
public class SlugTests { public void Runs() { Slug.Slugify("x", 1); } }
`)

	report, err := Analyze(root, model.Csharp)
	if err != nil {
		t.Fatal(err)
	}
	if report.Language != "csharp" {
		t.Fatalf("language = %q", report.Language)
	}
	if report.Summary.SourceFiles != 1 || report.Summary.TestFiles != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if len(report.Packages) != 1 || report.Packages[0].Name != "Acme.App" || report.Packages[0].Dir != "App" {
		t.Fatalf("packages = %+v", report.Packages)
	}
	var unit *UnitReport
	for i := range report.FileUnits {
		if report.FileUnits[i].Path == "App/Slug.cs" {
			unit = &report.FileUnits[i]
		}
	}
	if unit == nil {
		t.Fatalf("Slug.cs not in %+v", report.FileUnits)
	}
	if unit.Lang != model.Csharp || unit.Exports != 3 {
		t.Fatalf("unit = %+v", unit)
	}
	var deps []string
	for _, dep := range report.Dependencies {
		deps = append(deps, dep.Name)
	}
	found := false
	for _, dep := range report.Dependencies {
		if dep.Name == "Newtonsoft.Json" {
			found = true
			if dep.Crates == nil || *dep.Crates != "encoding/json" {
				t.Fatalf("Newtonsoft.Json mapping = %+v", dep)
			}
		}
	}
	if !found {
		t.Fatalf("Newtonsoft.Json missing from %v", deps)
	}
}
