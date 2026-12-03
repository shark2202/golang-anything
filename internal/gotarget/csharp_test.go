package gotarget

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func TestCsharpProjectText(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "App.csproj")
	text := `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <TargetFramework>net8.0</TargetFramework>
    <LangVersion>12</LangVersion>
    <DefineConstants>TRACE;DEBUG</DefineConstants>
  </PropertyGroup>
  <ItemGroup>
    <PackageReference Include="Newtonsoft.Json" Version="13.0.3" />
    <PackageReference Include="Central.Lib" />
    <!-- <PackageReference Include="Commented.Out" Version="1.0.0" /> -->
    <PackageReference Include="Microsoft.SourceLink.GitHub" Version="8.0.0" />
    <PackageReference Include="Private.Tool" Version="1.0.0" PrivateAssets="all" />
    <PackageReference Include="Body.Tool" Version="1.0.0"><PrivateAssets>all</PrivateAssets></PackageReference>
    <FrameworkReference Include="Microsoft.AspNetCore.App" />
    <ProjectReference Include="../Lib/Lib.csproj" />
  </ItemGroup>
</Project>`
	if err := os.WriteFile(project, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	// 项目没写 Nullable/ImplicitUsings 时，从 Directory.Build.props 继承；
	// 中央包管理提供没有 Version 的 PackageReference 的版本。
	if err := os.WriteFile(filepath.Join(dir, "Directory.Build.props"), []byte(`<Project><PropertyGroup><Nullable>warnings</Nullable><ImplicitUsings>enable</ImplicitUsings></PropertyGroup></Project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Directory.Packages.props"), []byte(`<Project><ItemGroup><PackageVersion Include="Central.Lib" Version="2.1.0" /></ItemGroup></Project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "Slug.cs")
	out, err := csharpProjectText(project, dir, "net8.0", []string{src})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<Compile Include="` + src + `" />`,
		`<Compile Include="Driver.cs" />`,
		`<PackageReference Include="Newtonsoft.Json" Version="13.0.3" />`,
		`<FrameworkReference Include="Microsoft.AspNetCore.App" />`,
		`<ProjectReference Include="` + xmlEscape(filepath.Join(dir, "..", "Lib", "Lib.csproj")) + `" />`,
		`<LangVersion>12</LangVersion>`,
		`<DefineConstants>TRACE;DEBUG</DefineConstants>`,
		`<PackageReference Include="Central.Lib" Version="2.1.0" />`,
		`<Nullable>warnings</Nullable>`,
		`<ImplicitUsings>enable</ImplicitUsings>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("project text missing %q:\n%s", want, out)
		}
	}
	for _, notWant := range []string{"Commented.Out", "Microsoft.SourceLink", "Private.Tool", "Body.Tool"} {
		if strings.Contains(out, notWant) {
			t.Errorf("project text kept %q:\n%s", notWant, out)
		}
	}
}

func TestCsharpUnitProjectAndTargets(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "src", "App")
	if err := os.MkdirAll(filepath.Join(app, "Sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(app, "App.csproj")
	if err := os.WriteFile(project, []byte("<Project />"), 0o644); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(app, "Sub", "Slug.cs")
	if err := os.WriteFile(unit, []byte("public static class Slug {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := model.Manifest{Root: root, Unit: "src/App/Sub/Slug.cs", Functions: []model.Func{
		{Name: "Add", Receiver: "Acme.Textkit.Slug"},
		{Name: "Instance", Receiver: "Acme.Textkit.Widget"},
	}}
	dir, found := csharpUnitProject(m)
	if dir != app || found != project {
		t.Fatalf("unit project = %q, %q", dir, found)
	}
	sources, err := csharpSources(m, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0] != unit {
		t.Fatalf("sources = %v", sources)
	}
	targets := filepath.Join(t.TempDir(), "targets.json")
	if err := writeCsharpTargets(m, targets); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(targets)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Add"`, `"Acme.Textkit.Slug"`, `"Instance"`, `"Acme.Textkit.Widget"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("targets missing %q:\n%s", want, b)
		}
	}
}
