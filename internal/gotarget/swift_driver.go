package gotarget

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang-anything/internal/model"
	"golang-anything/internal/proc"
)

// prepareSwiftDriver 生成并编译 Swift 录制驱动。驱动按 manifest 生成每个
// 导出的 case 分支，因此不需要反射。
func prepareSwiftDriver(m model.Manifest, work, swiftc string, timeout time.Duration) (string, error) {
	if swiftc == "" {
		swiftc = "swiftc"
	}
	sources, err := swiftSources(m)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(work, "swift")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	main := filepath.Join(dir, "main.swift")
	driver := swiftDriverSource(m)
	if err := os.WriteFile(main, []byte(driver), 0o644); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "record")
	files := append(append([]string{}, sources...), main)
	want := swiftFingerprint(files, driver)
	marker := filepath.Join(dir, "built.sha1")
	if have, err := os.ReadFile(marker); err == nil && string(have) == want {
		if _, err := os.Stat(bin); err == nil {
			return bin, nil
		}
	}
	args := append(files, "-module-name", swiftModuleName(m), "-o", bin)
	cmd := exec.Command(swiftc, args...)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "CI=1")
	output, err := proc.Run(cmd, timeout)
	if err != nil {
		return "", fmt.Errorf("swiftc 失败：%w\n%s", err, tail(output, 30))
	}
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("swiftc 没有生成 %s：%v", bin, err)
	}
	if err := os.WriteFile(marker, []byte(want), 0o644); err != nil {
		return "", err
	}
	return bin, nil
}

func swiftModuleName(m model.Manifest) string {
	name := strings.ReplaceAll(m.LibName(), "-", "_")
	if name == "" {
		return "Unit"
	}
	out := []rune(name)
	for i, r := range out {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || (i > 0 && r >= '0' && r <= '9')) {
			out[i] = '_'
		}
	}
	return string(out)
}

func swiftSources(m model.Manifest) ([]string, error) {
	unit := filepath.Join(m.Root, filepath.FromSlash(m.Unit))
	dir := filepath.Dir(unit)
	var out []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".build", ".swiftpm", "DerivedData", "Pods", "Carthage", "node_modules", "target", "build":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".swift") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	found := false
	for _, src := range out {
		if filepath.Clean(src) == filepath.Clean(unit) {
			found = true
		}
	}
	if !found {
		out = append(out, unit)
	}
	sort.Strings(out)
	return out, nil
}

func swiftFingerprint(files []string, driver string) string {
	h := sha1.New()
	h.Write([]byte(driver))
	for _, f := range files {
		h.Write([]byte{0})
		h.Write([]byte(f))
		if info, err := os.Stat(f); err == nil {
			fmt.Fprintf(h, "\x00%d\x00%d", info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func swiftDriverSource(m model.Manifest) string {
	var arms strings.Builder
	for _, fn := range m.Functions {
		if ok, _ := fn.Bridgeable(); !ok {
			continue
		}
		fmt.Fprintf(&arms, "        case %q:\n", fn.Name)
		fmt.Fprintf(&arms, "            guard args.count == %d else { out[\"err\"] = \"TypeError: expected %d arguments\"; break }\n", len(fn.Params), len(fn.Params))
		var names []string
		for i, p := range fn.Params {
			name := fmt.Sprintf("p%d", i)
			decl, code, err := swiftInput(p, fmt.Sprintf("raArg(args, %d)", i))
			if err != nil {
				fmt.Fprintf(&arms, "            out[\"err\"] = %q; break\n", "TypeError: "+err.Error())
				names = nil
				break
			}
			fmt.Fprintf(&arms, "            let %s: %s = %s\n", name, decl, code)
			names = append(names, name)
		}
		if names == nil {
			fmt.Fprintf(&arms, "            break\n")
			continue
		}
		var callArgs []string
		for i, name := range names {
			if label := fn.Params[i].Label; label != "" {
				callArgs = append(callArgs, label+": "+name)
			} else {
				callArgs = append(callArgs, name)
			}
		}
		call := fmt.Sprintf("%s(%s)", fn.Name, strings.Join(callArgs, ", "))
		if fn.Fallible {
			call = "try " + call
		}
		switch len(fn.Results) {
		case 0:
			fmt.Fprintf(&arms, "            _ = %s\n            out[\"ok\"] = NSNull()\n", call)
		case 1:
			fmt.Fprintf(&arms, "            let result = %s\n            out[\"ok\"] = %s\n", call, swiftEncode(fn.Results[0], "result"))
		default:
			fmt.Fprintf(&arms, "            out[\"err\"] = %q; break\n", "TypeError: multiple results")
			fmt.Fprintf(&arms, "            break\n")
		}
	}
	codec := strings.NewReplacer("__ARMS__", arms.String()).Replace(swiftDriverCodec)
	return codec
}

// swiftInput 生成参数声明类型和转换表达式。
func swiftInput(p model.Param, expr string) (string, string, error) {
	decl := p.Native
	if decl == "" {
		decl = swiftDialectType(p.Type)
	}
	code, err := swiftConvert(p.Type, p.Native, expr)
	if err != nil {
		return "", "", err
	}
	return decl, code, nil
}

func swiftConvert(t model.Type, native, expr string) (string, error) {
	switch t.Kind {
	case model.String:
		return "try raString(" + expr + ")", nil
	case model.Bool:
		return "try raBool(" + expr + ")", nil
	case model.Int32:
		if strings.Contains(native, "Int16") {
			return "try raInt16(" + expr + ")", nil
		}
		if strings.Contains(native, "Int8") {
			return "try raInt8(" + expr + ")", nil
		}
		return "try raInt32(" + expr + ")", nil
	case model.Int, model.Int64:
		if strings.Contains(native, "Int64") {
			return "try raInt64(" + expr + ")", nil
		}
		return "try raInt(" + expr + ")", nil
	case model.Float64:
		return "try raDouble(" + expr + ")", nil
	case model.Float32:
		return "try raFloat(" + expr + ")", nil
	case model.Optional:
		if t.Elem == nil {
			return "", fmt.Errorf("Optional 缺少元素类型")
		}
		innerNative := strings.TrimSuffix(strings.TrimSuffix(native, "?"), "!")
		inner, err := swiftConvert(*t.Elem, innerNative, "$0")
		if err != nil {
			return "", err
		}
		return "try raOpt(" + expr + ") { " + inner + " }", nil
	case model.List:
		if t.Elem == nil {
			return "", fmt.Errorf("List 缺少元素类型")
		}
		inner, err := swiftConvert(*t.Elem, "", "$0")
		if err != nil {
			return "", err
		}
		return "try raArray(" + expr + ") { " + inner + " }", nil
	case model.Map:
		if t.Elem == nil {
			return "", fmt.Errorf("Map 缺少元素类型")
		}
		inner, err := swiftConvert(*t.Elem, "", "$0")
		if err != nil {
			return "", err
		}
		return "try raDict(" + expr + ") { " + inner + " }", nil
	}
	return "", fmt.Errorf("参数类型 %s 不能转换为 Swift", t.String())
}

func swiftDialectType(t model.Type) string {
	switch t.Kind {
	case model.String:
		return "String"
	case model.Int32:
		return "Int32"
	case model.Int, model.Int64:
		return "Int"
	case model.Float64:
		return "Double"
	case model.Float32:
		return "Float"
	case model.Bool:
		return "Bool"
	case model.List:
		return "[" + swiftDialectType(*t.Elem) + "]"
	case model.Map:
		return "[String: " + swiftDialectType(*t.Elem) + "]"
	case model.Optional:
		return swiftDialectType(*t.Elem) + "?"
	}
	return "Any"
}

func swiftEncode(t model.Type, expr string) string {
	switch t.Kind {
	case model.String:
		return "raEncString(" + expr + ")"
	case model.Bool:
		return "raEncBool(" + expr + ")"
	case model.Int32:
		return "raEncInt32(" + expr + ")"
	case model.Int, model.Int64:
		return "raEncInt(" + expr + ")"
	case model.Float64:
		return "raEncDouble(" + expr + ")"
	case model.Float32:
		return "raEncFloat(" + expr + ")"
	case model.Optional:
		if t.Elem == nil {
			return "NSNull()"
		}
		return "raEncOpt(" + expr + ") { " + swiftEncode(*t.Elem, "$0") + " }"
	case model.List:
		if t.Elem == nil {
			return "NSNull()"
		}
		return "raEncArray(" + expr + ") { " + swiftEncode(*t.Elem, "$0") + " }"
	case model.Map:
		if t.Elem == nil {
			return "NSNull()"
		}
		return "raEncDict(" + expr + ") { " + swiftEncode(*t.Elem, "$0") + " }"
	}
	return "NSNull()"
}

const swiftDriverCodec = `// 由 golang-anything 生成；运行原始 Swift 函数并写 JSONL 用例。
import Foundation

struct RAInputError: Error { let text: String }

func raArg(_ args: [Any], _ i: Int) -> Any? {
    guard i < args.count else { return nil }
    let v = args[i]
    if let d = v as? [String: Any], d.count == 1, d["$undefined"] != nil { return nil }
    return v
}

func raOpt<T>(_ v: Any?, _ f: (Any?) throws -> T) throws -> T? {
    if v == nil || v is NSNull { return nil }
    return try f(v)
}

func raString(_ v: Any?) throws -> String {
    if let s = v as? String { return s }
    throw RAInputError(text: "TypeError: expected string")
}

func raBool(_ v: Any?) throws -> Bool {
    if let n = v as? NSNumber { return n.boolValue }
    if let b = v as? Bool { return b }
    throw RAInputError(text: "TypeError: expected bool")
}

func raInt(_ v: Any?) throws -> Int {
    guard let n = v as? NSNumber else { throw RAInputError(text: "TypeError: expected int") }
    return n.intValue
}

func raInt64(_ v: Any?) throws -> Int64 {
    guard let n = v as? NSNumber else { throw RAInputError(text: "TypeError: expected int64") }
    return n.int64Value
}

func raInt32(_ v: Any?) throws -> Int32 {
    guard let n = v as? NSNumber else { throw RAInputError(text: "TypeError: expected int32") }
    return n.int32Value
}

func raInt16(_ v: Any?) throws -> Int16 {
    guard let n = v as? NSNumber else { throw RAInputError(text: "TypeError: expected int16") }
    return n.int16Value
}

func raInt8(_ v: Any?) throws -> Int8 {
    guard let n = v as? NSNumber else { throw RAInputError(text: "TypeError: expected int8") }
    return n.int8Value
}

func raDouble(_ v: Any?) throws -> Double {
    if let d = v as? [String: Any], let marker = d["$num"] as? String {
        switch marker {
        case "NaN": return Double.nan
        case "Infinity": return Double.infinity
        case "-Infinity": return -Double.infinity
        case "-0": return -0.0
        default: break
        }
    }
    guard let n = v as? NSNumber else { throw RAInputError(text: "TypeError: expected number") }
    return n.doubleValue
}

func raFloat(_ v: Any?) throws -> Float {
    return Float(try raDouble(v))
}

func raArray<T>(_ v: Any?, _ f: (Any?) throws -> T) throws -> [T] {
    guard let a = v as? [Any] else { throw RAInputError(text: "TypeError: expected array") }
    return try a.map { try f($0) }
}

func raDict<T>(_ v: Any?, _ f: (Any?) throws -> T) throws -> [String: T] {
    guard let d = v as? [String: Any] else { throw RAInputError(text: "TypeError: expected object") }
    var out: [String: T] = [:]
    for (k, x) in d { out[k] = try f(x) }
    return out
}

func raEncString(_ v: String) -> Any { v }
func raEncBool(_ v: Bool) -> Any { v }
func raEncInt(_ v: Int) -> Any { v }
func raEncInt32(_ v: Int32) -> Any { v }
func raEncDouble(_ v: Double) -> Any {
    if v.isNaN { return ["$num": "NaN"] }
    if v.isInfinite { return ["$num": v > 0 ? "Infinity" : "-Infinity"] }
    if v == 0 && v.sign == .minus { return ["$num": "-0"] }
    return v
}
func raEncFloat(_ v: Float) -> Any { return raEncDouble(Double(v)) }
func raEncOpt<T>(_ v: T?, _ f: (T) -> Any) -> Any { return v.map(f) ?? NSNull() }
func raEncArray<T>(_ v: [T], _ f: (T) -> Any) -> Any { return v.map(f) }
func raEncDict<T>(_ v: [String: T], _ f: (T) -> Any) -> Any {
    var out: [String: Any] = [:]
    for (k, x) in v { out[k] = f(x) }
    return out
}

func raErr(_ e: Error) -> String {
    let text = String(describing: e)
    if let input = e as? RAInputError { return input.text }
    return String(describing: type(of: e)) + ": " + text
}

let argv = CommandLine.arguments
let input = String(decoding: (try? Data(contentsOf: URL(fileURLWithPath: argv[1]))) ?? Data(), as: UTF8.self)
FileManager.default.createFile(atPath: argv[2], contents: nil)
let handle = FileHandle(forWritingAtPath: argv[2])!
for line in input.split(separator: "\n") {
    let text = String(line).trimmingCharacters(in: .whitespaces)
    if text.isEmpty { continue }
    guard let data = text.data(using: .utf8),
          let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { continue }
    let fn = obj["fn"] as? String ?? ""
    let args = obj["args"] as? [Any] ?? []
    var out: [String: Any] = ["fn": fn, "args": args]
    do {
        switch fn {
__ARMS__
        default:
            out["err"] = "ReferenceError: unknown function " + fn
        }
    } catch let e as RAInputError {
        out["err"] = e.text
    } catch {
        out["err"] = raErr(error)
    }
    if let data = try? JSONSerialization.data(withJSONObject: out),
       let line = String(data: data, encoding: .utf8) {
        handle.write((line + "\n").data(using: .utf8)!)
    }
}
handle.closeFile()
`
