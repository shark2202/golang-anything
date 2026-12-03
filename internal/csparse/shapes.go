package csparse

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang-anything/internal/model"
	"golang-anything/internal/tsparse"
)

// ShapeField is one member of a record or plain class that can cross as a JSON
// object.
type ShapeField struct {
	Name string
	Type string
}

// Shape is a public record/plain class and its members. Valid is false when
// rust-anything's shape rules reject it (generic, inherited, constructor
// arguments, public fields, non-auto properties, or declared twice).
type Shape struct {
	Name   string
	Fields []ShapeField
	Valid  bool
	Why    string
}

var shapeSkipDirs = map[string]bool{
	"bin": true, "obj": true, ".git": true, ".vs": true, "node_modules": true,
	"TestResults": true, "artifacts": true, ".golang-anything": true,
}

// CollectShapes scans the repository's C# sources and returns the types that
// can cross as JSON objects, keyed by simple name. A name declared more than
// once is invalid, as in rust-anything.
func CollectShapes(root string) map[string]Shape {
	shapes := map[string]Shape{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && shapeSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".cs") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		AddShapes(shapes, src)
		return nil
	})
	return shapes
}

// AddShapes adds the shapes declared in one source file.
func AddShapes(shapes map[string]Shape, src []byte) {
	file, err := tsparse.Parse(tsparse.CSharp, src)
	if err != nil {
		return
	}
	defer file.Close()
	for _, t := range file.CSharp().Types {
		sh := shapeOf(t)
		if prev, ok := shapes[t.Name]; ok {
			prev.Valid = false
			prev.Why = "declared more than once"
			shapes[t.Name] = prev
			continue
		}
		shapes[t.Name] = sh
	}
}

func shapeOf(t tsparse.CSharpType) Shape {
	sh := Shape{Name: t.Name}
	invalid := func(why string) Shape {
		sh.Valid = false
		sh.Why = why
		return sh
	}
	switch {
	case !t.Public:
		return invalid("not public")
	case t.Static:
		return invalid("static")
	case t.Abstract:
		return invalid("abstract")
	case t.Generic:
		return invalid("generic")
	case t.HasBase:
		return invalid("inherited")
	case t.CtorArgs:
		return invalid("has a constructor with arguments")
	case t.PublicField:
		return invalid("has a public field")
	}
	seen := map[string]bool{}
	if t.Kind == "record" {
		for _, p := range t.Positional {
			if p.Name == "" || p.Type == "" {
				return invalid("has a positional parameter without a type")
			}
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			sh.Fields = append(sh.Fields, ShapeField{Name: p.Name, Type: p.Type})
		}
	}
	for _, p := range t.Properties {
		if !p.Auto || !p.Get || !p.Set {
			return invalid("has a property without automatic get and set/init")
		}
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		sh.Fields = append(sh.Fields, ShapeField{Name: p.Name, Type: p.Type})
	}
	if len(sh.Fields) == 0 {
		return invalid("has no members")
	}
	sh.Valid = true
	return sh
}

// shapeType maps a C# type to the Go dialect, treating a valid shape as a JSON
// object (map[string]any), like rust-anything's serde_json::Value.
func shapeType(expr string, shapes map[string]Shape) model.Type {
	return shapeTypeAt(expr, shapes, 0, map[string]bool{})
}

func shapeTypeAt(expr string, shapes map[string]Shape, depth int, stack map[string]bool) model.Type {
	s := strings.TrimSpace(expr)
	for {
		trimmed := s
		for _, prefix := range []string{"global::", "ref ", "out ", "in ", "params "} {
			trimmed = strings.TrimPrefix(trimmed, prefix)
		}
		trimmed = strings.TrimSpace(trimmed)
		if trimmed == s {
			break
		}
		s = trimmed
	}
	if s == "" {
		return model.Type{Kind: model.Any}
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		return model.ParseCsharpType(s)
	}
	if strings.HasSuffix(s, "?") && !strings.HasSuffix(s, "??") {
		e := shapeTypeAt(strings.TrimSuffix(s, "?"), shapes, depth, stack)
		return model.Type{Kind: model.Optional, Elem: &e}
	}
	if strings.HasSuffix(s, "[]") {
		elem := strings.TrimSpace(strings.TrimSuffix(s, "[]"))
		if elem == "byte" || elem == "Byte" {
			return model.Type{Kind: model.Bytes}
		}
		e := shapeTypeAt(elem, shapes, depth, stack)
		return model.Type{Kind: model.List, Elem: &e}
	}
	name, args := model.SplitGeneric(s)
	simple := name
	if i := strings.LastIndexByte(simple, '.'); i >= 0 {
		simple = simple[i+1:]
	}
	simple = strings.TrimSpace(simple)
	if _, ok := shapes[simple]; ok {
		if why := shapeReason(simple, shapes, depth, stack); why != "" {
			return model.Type{Kind: model.Any, Opaque: why}
		}
		return model.Type{Kind: model.Map, Key: &model.Type{Kind: model.String}, Elem: &model.Type{Kind: model.Any}}
	}
	switch simple {
	case "List", "IList", "IReadOnlyList", "ICollection", "IReadOnlyCollection", "IEnumerable", "HashSet", "ISet":
		if len(args) == 0 {
			return model.Type{Kind: model.List, Elem: &model.Type{Kind: model.Any}}
		}
		e := shapeTypeAt(args[0], shapes, depth, stack)
		return model.Type{Kind: model.List, Elem: &e}
	case "Dictionary", "IDictionary", "IReadOnlyDictionary", "SortedDictionary":
		if len(args) < 2 {
			return model.Type{Kind: model.Map, Key: &model.Type{Kind: model.String}, Elem: &model.Type{Kind: model.Any}}
		}
		k := shapeTypeAt(args[0], shapes, depth, stack)
		v := shapeTypeAt(args[1], shapes, depth, stack)
		if k.Kind != model.String {
			return model.Type{Kind: model.Any, Opaque: s}
		}
		return model.Type{Kind: model.Map, Key: &k, Elem: &v}
	case "Nullable":
		if len(args) == 1 {
			e := shapeTypeAt(args[0], shapes, depth, stack)
			return model.Type{Kind: model.Optional, Elem: &e}
		}
	}
	return model.ParseCsharpType(s)
}

// shapeReason explains why a shape cannot cross, checking its fields at the
// point a method uses it. Recursive shapes are refused after depth 8, as in
// rust-anything.
func shapeReason(name string, shapes map[string]Shape, depth int, stack map[string]bool) string {
	sh, ok := shapes[name]
	if !ok {
		return ""
	}
	if !sh.Valid {
		why := sh.Why
		if why == "" {
			why = "not a plain record or class"
		}
		return "uses the type `" + name + "`, which is not a plain record or class (" + why + ")"
	}
	if stack[name] || depth > 8 {
		return "uses the recursive type `" + name + "`"
	}
	stack[name] = true
	defer delete(stack, name)
	for _, field := range sh.Fields {
		t := shapeTypeAt(field.Type, shapes, depth+1, stack)
		if t.Opaque != "" {
			return "`" + name + "." + field.Name + "` " + t.Opaque
		}
		if ok, why := t.Bridgeable(); !ok {
			return "`" + name + "." + field.Name + "` " + why
		}
	}
	return ""
}
