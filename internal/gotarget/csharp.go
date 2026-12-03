package gotarget

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang-anything/internal/drivers"
	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// csharpDriverName 是生成的驱动程序集名。
const csharpDriverName = "GolangAnythingDriver"

// csharpDotnet 返回可用于 record/bench 的 dotnet。--dotnet 优先，其次是
// PATH 上能回答 `dotnet --version` 的 SDK。
func csharpDotnet(preferred string) (string, error) {
	if preferred != "" {
		if path, err := exec.LookPath(preferred); err == nil {
			return path, nil
		}
		return "", fmt.Errorf("--dotnet %s 不可执行", preferred)
	}
	if path, ok := proc.FindDotnet(); ok {
		return path, nil
	}
	return "", fmt.Errorf("没有可运行的 .NET SDK（dotnet）；C# 单元需要 dotnet 才能 record/bench，安装后把 dotnet 放到 PATH 或传 --dotnet PATH")
}

// csharpFramework 返回已安装 SDK 对应的 net<major>.0 目标框架。
func csharpFramework(dotnet string, timeout time.Duration) (string, error) {
	cmd := exec.Command(dotnet, "--version")
	cmd.Env = csharpEnv()
	out, err := proc.Run(cmd, timeout)
	if err != nil {
		return "", fmt.Errorf("dotnet --version 失败：%w\n%s", err, tail(out, 10))
	}
	major := strings.SplitN(strings.TrimSpace(out), ".", 2)[0]
	n, err := strconv.Atoi(major)
	if err != nil || n < 6 {
		return "", fmt.Errorf("无法从 `dotnet --version`（%q）判断目标框架", strings.TrimSpace(out))
	}
	return fmt.Sprintf("net%d.0", n), nil
}

// csharpEnv 让 dotnet 安静、不收集遥测，且不等待首次运行体验。
func csharpEnv() []string {
	return append(os.Environ(),
		"DOTNET_CLI_TELEMETRY_OPTOUT=1",
		"DOTNET_NOLOGO=1",
		"DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1",
		// 共享编译器和 MSBuild 节点会继承 stdout 管道并在 dotnet 退出后继续
		// 持有它，proc.Run 的 Wait 会一直等到服务器退出（十分钟的用例超时）。
		"DOTNET_CLI_USE_MSBUILD_SERVER=0",
		"MSBUILDDISABLENODEREUSE=1",
		"CI=1",
	)
}

// csharpUnitProject 找单元最近的 .csproj：从单元目录向上到仓库根，取第一个
// 含项目文件的目录。没有项目文件时返回仓库根。
func csharpUnitProject(m model.Manifest) (dir, project string) {
	root := m.Root
	if root == "" {
		root = m.SourceRoot
	}
	unit := filepath.Join(root, filepath.FromSlash(m.Unit))
	dir = filepath.Dir(unit)
	for {
		if matches, _ := filepath.Glob(filepath.Join(dir, "*.csproj")); len(matches) > 0 {
			sort.Strings(matches)
			return dir, matches[0]
		}
		if filepath.Clean(dir) == filepath.Clean(root) || dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	return root, ""
}

var csharpSkipDirs = map[string]bool{
	"bin": true, "obj": true, ".git": true, ".vs": true, "node_modules": true,
	"TestResults": true, "artifacts": true, "packages": true, WorkDir: true,
}

// csharpSources 返回要编译进驱动的源文件。单元所在的 C# 项目只编译自己的
// 源码；其他项目由 ProjectReference 带入，避免同一个类型被编译两遍。
func csharpSources(m model.Manifest, projectDir string) ([]string, error) {
	var out []string
	err := filepath.Walk(projectDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if path != projectDir && csharpSkipDirs[info.Name()] {
				return filepath.SkipDir
			}
			// 子目录里另有 .csproj 的是独立项目；它的源码由 ProjectReference
			// 带入，直接编译会造成类型重复。
			if path != projectDir {
				if matches, _ := filepath.Glob(filepath.Join(path, "*.csproj")); len(matches) > 0 {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".cs") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	unit := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	found := false
	for _, src := range out {
		if filepath.Clean(src) == filepath.Clean(unit) {
			found = true
			break
		}
	}
	if !found {
		out = append(out, unit)
	}
	sort.Strings(out)
	return out, nil
}

// prepareCsharpDriver 写出 Driver.cs 与 csproj，构建（指纹未变时复用上次
// 构建），返回可运行的 dll。
func prepareCsharpDriver(m model.Manifest, work, dotnet string, timeout time.Duration) (string, error) {
	frame, err := csharpFramework(dotnet, timeout)
	if err != nil {
		return "", err
	}
	projectDir, projectFile := csharpUnitProject(m)
	sources, err := csharpSources(m, projectDir)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(work, "csharp")
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	driverPath := filepath.Join(dir, "Driver.cs")
	if err := os.WriteFile(driverPath, []byte(drivers.CSharpDriver), 0o644); err != nil {
		return "", err
	}
	project, err := csharpProjectText(projectFile, m.Root, frame, sources)
	if err != nil {
		return "", err
	}
	csproj := filepath.Join(dir, "GolangAnythingDriver.csproj")
	if err := os.WriteFile(csproj, []byte(project), 0o644); err != nil {
		return "", err
	}
	dll := filepath.Join(outDir, csharpDriverName+".dll")
	marker := filepath.Join(dir, "built.sha1")
	want := csharpFingerprint(project, sources)
	if have, err := os.ReadFile(marker); err == nil && string(have) == want {
		if _, err := os.Stat(dll); err == nil {
			return dll, nil
		}
	}
	cmd := exec.Command(dotnet, "build", csproj, "-c", "Release", "--nologo", "-v", "q", "-clp:ErrorsOnly",
		"-p:UseSharedCompilation=false", "-nodeReuse:false", "-o", outDir)
	cmd.Dir = dir
	cmd.Env = csharpEnv()
	output, err := proc.Run(cmd, timeout)
	if err != nil {
		return "", fmt.Errorf("dotnet build 失败：%w\n%s", err, tail(output, 30))
	}
	if _, err := os.Stat(dll); err != nil {
		return "", fmt.Errorf("dotnet build 没有生成 %s：%v\n%s", dll, err, tail(output, 10))
	}
	if err := os.WriteFile(marker, []byte(want), 0o644); err != nil {
		return "", err
	}
	return dll, nil
}

// csharpFingerprint 覆盖驱动源码、项目文本和每个源文件的路径、大小与
// 修改时间；源文件一改就重新构建。
func csharpFingerprint(project string, sources []string) string {
	h := sha1.New()
	h.Write([]byte(drivers.CSharpDriver))
	h.Write([]byte{0})
	h.Write([]byte(project))
	for _, src := range sources {
		h.Write([]byte{0})
		h.Write([]byte(src))
		if info, err := os.Stat(src); err == nil {
			fmt.Fprintf(h, "\x00%d\x00%d", info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// csharpProjectText 生成驱动项目。单元项目的设置（Nullable、ImplicitUsings、
// LangVersion、DefineConstants）、PackageReference、FrameworkReference 和
// ProjectReference 都带过来；源文件逐个 Compile Include。
func csharpProjectText(projectFile, root, framework string, sources []string) (string, error) {
	var text string
	if projectFile != "" {
		data, err := os.ReadFile(projectFile)
		if err != nil {
			return "", err
		}
		text = stripXMLComments(string(data))
	}
	props := ""
	if projectFile != "" {
		if path := findUp(filepath.Dir(projectFile), root, "Directory.Build.props"); path != "" {
			if data, err := os.ReadFile(path); err == nil {
				props = stripXMLComments(string(data))
			}
		}
	}
	packages := ""
	if projectFile != "" {
		if path := findUp(filepath.Dir(projectFile), root, "Directory.Packages.props"); path != "" {
			if data, err := os.ReadFile(path); err == nil {
				packages = stripXMLComments(string(data))
			}
		}
	}
	setting := func(tag, fallback string) string {
		if value := xmlElement(text, tag); value != "" {
			return value
		}
		if value := xmlElement(props, tag); value != "" {
			return value
		}
		return fallback
	}
	var b strings.Builder
	b.WriteString("<Project Sdk=\"Microsoft.NET.Sdk\">\n  <PropertyGroup>\n")
	fmt.Fprintf(&b, "    <OutputType>Exe</OutputType>\n    <TargetFramework>%s</TargetFramework>\n", xmlEscape(framework))
	fmt.Fprintf(&b, "    <AssemblyName>%s</AssemblyName>\n", csharpDriverName)
	b.WriteString("    <RootNamespace>GolangAnything.Driver</RootNamespace>\n")
	b.WriteString("    <StartupObject>GolangAnything.Driver.Program</StartupObject>\n")
	b.WriteString("    <EnableDefaultCompileItems>false</EnableDefaultCompileItems>\n")
	b.WriteString("    <GenerateAssemblyInfo>false</GenerateAssemblyInfo>\n")
	b.WriteString("    <AllowUnsafeBlocks>true</AllowUnsafeBlocks>\n")
	b.WriteString("    <WarningLevel>0</WarningLevel>\n")
	b.WriteString("    <TreatWarningsAsErrors>false</TreatWarningsAsErrors>\n")
	b.WriteString("    <RollForward>Major</RollForward>\n")
	fmt.Fprintf(&b, "    <Nullable>%s</Nullable>\n", csharpNullable(setting("Nullable", "disable")))
	fmt.Fprintf(&b, "    <ImplicitUsings>%s</ImplicitUsings>\n", csharpImplicitUsings(setting("ImplicitUsings", "disable")))
	fmt.Fprintf(&b, "    <LangVersion>%s</LangVersion>\n", xmlEscape(setting("LangVersion", "latest")))
	if constants := xmlElement(text, "DefineConstants"); constants != "" {
		fmt.Fprintf(&b, "    <DefineConstants>%s</DefineConstants>\n", xmlEscape(constants))
	}
	b.WriteString("  </PropertyGroup>\n  <ItemGroup>\n")
	for _, src := range sources {
		fmt.Fprintf(&b, "    <Compile Include=\"%s\" />\n", xmlEscape(src))
	}
	b.WriteString("    <Compile Include=\"Driver.cs\" />\n")
	for _, tag := range csharpReferences(text, projectFile, packages) {
		fmt.Fprintf(&b, "    %s\n", tag)
	}
	b.WriteString("  </ItemGroup>\n</Project>\n")
	return b.String(), nil
}

func csharpNullable(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "enable", "warnings", "annotations":
		return strings.ToLower(strings.TrimSpace(v))
	}
	return "disable"
}

func csharpImplicitUsings(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "enable", "true":
		return "enable"
	}
	return "disable"
}

// csharpReferences 复制项目里能带进驱动的引用：运行时 PackageReference、
// FrameworkReference 和转成绝对路径的 ProjectReference。
func csharpReferences(text, projectFile, packages string) []string {
	var out []string
	for _, element := range xmlElements(text, "PackageReference") {
		openEnd := strings.Index(element, ">")
		if openEnd < 0 {
			continue
		}
		open := element[:openEnd+1]
		name := xmlAttr(open, "Include")
		if name == "" || strings.Contains(open, "Condition") || csharpBuildOnlyPackage(name) {
			continue
		}
		if strings.Contains(strings.ToLower(element), "privateassets") {
			// PrivateAssets="all"（属性或子元素）表示构建期依赖。
			low := strings.ToLower(element)
			if strings.Contains(low, "privateassets=\"all\"") || strings.Contains(low, "privateassets>all<") || strings.Contains(low, "privateassets> all<") {
				continue
			}
		}
		out = append(out, withCentralVersion(open, name, packages)+element[openEnd+1:])
	}
	for _, tag := range xmlTags(text, "FrameworkReference") {
		if strings.Contains(tag, "Condition") {
			continue
		}
		out = append(out, tag)
	}
	if projectFile != "" {
		base := filepath.Dir(projectFile)
		for _, tag := range xmlTags(text, "ProjectReference") {
			inc := xmlAttr(tag, "Include")
			if inc == "" || strings.Contains(tag, "Condition") {
				continue
			}
			if !filepath.IsAbs(inc) {
				inc = filepath.Join(base, filepath.FromSlash(inc))
			}
			out = append(out, fmt.Sprintf("<ProjectReference Include=\"%s\" />", xmlEscape(inc)))
		}
	}
	return out
}

// withCentralVersion 给中央包管理（Directory.Packages.props）下没有
// Version 属性的 PackageReference 补上 PackageVersion 的版本。
func withCentralVersion(tag, name, packages string) string {
	if packages == "" || xmlAttr(tag, "Version") != "" {
		return tag
	}
	for _, pv := range xmlTags(packages, "PackageVersion") {
		if xmlAttr(pv, "Include") != name {
			continue
		}
		version := xmlAttr(pv, "Version")
		if version == "" {
			continue
		}
		trimmed := strings.TrimSpace(tag)
		if !strings.HasSuffix(trimmed, "/>") {
			return tag
		}
		trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, "/>"))
		return trimmed + " Version=\"" + version + "\" />"
	}
	return tag
}

// findUp 从 start 向上找 name，直到 root（含）；root 为空时到文件系统根。
func findUp(start, root, name string) string {
	dir := filepath.Clean(start)
	root = filepath.Clean(root)
	for {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
		if root != "" && root != "." && dir == root {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func csharpBuildOnlyPackage(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{
		"microsoft.sourcelink.", "microsoft.netframework.referenceassemblies",
		"microsoft.netcore.app.ref", "microsoft.aspnetcore.app.ref",
		"microsoft.codeanalysis.netanalyzers", "microsoft.codeanalysis.publicapianalyzers",
		"microsoft.codeanalysis.bannedapianalyzers", "stylecop.analyzers",
		"nerdbank.gitversioning", "minver", "coverlet.", "roslynator.",
		"sonaranalyzer.", "microsoft.build.",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

type csharpTarget struct {
	Type   string `json:"type"`
	Method string `json:"method"`
}

// writeCsharpTargets 写出函数名到 (类型, 方法) 的映射。声明类型取 manifest
// 的 Receiver；没有 Receiver 的函数不会被驱动调用。
func writeCsharpTargets(m model.Manifest, path string) error {
	targets := map[string]csharpTarget{}
	for _, fn := range m.Functions {
		if fn.Receiver == "" {
			continue
		}
		targets[fn.Name] = csharpTarget{Type: fn.Receiver, Method: fn.Name}
	}
	data, err := json.MarshalIndent(targets, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// stripXMLComments 去掉 XML 注释，避免注释里的 PackageReference 被读取。
func stripXMLComments(text string) string {
	for {
		start := strings.Index(text, "<!--")
		if start < 0 {
			return text
		}
		end := strings.Index(text[start+4:], "-->")
		if end < 0 {
			return text[:start]
		}
		text = text[:start] + text[start+4+end+3:]
	}
}

// xmlTags 返回每个开标签文本（含属性），不匹配嵌套。
func xmlTags(text, tag string) []string {
	var out []string
	for {
		start := strings.Index(text, "<"+tag)
		if start < 0 {
			return out
		}
		rest := text[start+len(tag)+1:]
		if rest == "" {
			return out
		}
		if c := rest[0]; c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '>' && c != '/' {
			text = rest
			continue
		}
		text = text[start:]
		end := strings.Index(text, ">")
		if end < 0 {
			return out
		}
		out = append(out, text[:end+1])
		text = text[end+1:]
	}
}

func xmlAttr(tag, name string) string {
	for _, marker := range []string{name + `="`, name + `='`} {
		if i := strings.Index(tag, marker); i >= 0 {
			quote := marker[len(marker)-1]
			rest := tag[i+len(marker):]
			if j := strings.IndexByte(rest, quote); j >= 0 {
				return strings.TrimSpace(rest[:j])
			}
		}
	}
	return ""
}

// xmlElements 返回每个完整的 <tag>...</tag> 或 <tag .../> 元素。
func xmlElements(text, tag string) []string {
	var out []string
	for {
		start := strings.Index(text, "<"+tag)
		if start < 0 {
			return out
		}
		rest := text[start+len(tag)+1:]
		if rest == "" {
			return out
		}
		if c := rest[0]; c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '>' && c != '/' {
			text = rest
			continue
		}
		text = text[start:]
		end := strings.Index(text, ">")
		if end < 0 {
			return out
		}
		if strings.HasSuffix(strings.TrimSpace(text[:end+1]), "/>") {
			out = append(out, text[:end+1])
			text = text[end+1:]
			continue
		}
		closeAt := strings.Index(text, "</"+tag+">")
		if closeAt < 0 {
			out = append(out, text)
			return out
		}
		out = append(out, text[:closeAt+len(tag)+3])
		text = text[closeAt+len(tag)+3:]
	}
}

func xmlElement(text, tag string) string {
	open := "<" + tag + ">"
	start := strings.Index(text, open)
	if start < 0 {
		return ""
	}
	rest := text[start+len(open):]
	end := strings.Index(rest, "</"+tag+">")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
