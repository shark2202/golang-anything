// Package tsparse is a pure-Go tree-sitter adapter shared by the Python,
// Java, TypeScript/JavaScript and C# front ends.
//
// It wraps github.com/odvcencio/gotreesitter so the language packages only
// deal in syntax: top-level declarations, their parameter/return/default
// pieces, decorators and parse errors. Mapping those pieces to the model
// dialect (Python/Java/C#/TS type rules and kept reasons) stays in pyparse,
// javaparse, csparse and lang, which keep their risk scanners.
package tsparse

import (
	"fmt"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/c_sharp"
	"github.com/odvcencio/gotreesitter/grammars/java"
	"github.com/odvcencio/gotreesitter/grammars/javascript"
	"github.com/odvcencio/gotreesitter/grammars/python"
	"github.com/odvcencio/gotreesitter/grammars/swift"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

// gotreesitterNode is the node type used by the per-language extractors.
type gotreesitterNode = gotreesitter.Node

// Lang identifies one of the grammars this adapter exposes.
type Lang int

const (
	Python Lang = iota
	Java
	TypeScript
	JavaScript
	TSX
	CSharp
	Swift
)

// Language returns the grammar for lang.
func (l Lang) Language() *gotreesitter.Language {
	switch l {
	case Python:
		return python.Language()
	case Java:
		return java.Language()
	case TypeScript:
		return typescript.Language()
	case JavaScript:
		return javascript.Language()
	case TSX:
		return tsx.Language()
	case CSharp:
		return c_sharp.Language()
	case Swift:
		return swift.Language()
	}
	return nil
}

func (l Lang) String() string {
	switch l {
	case Python:
		return "python"
	case Java:
		return "java"
	case TypeScript:
		return "typescript"
	case JavaScript:
		return "javascript"
	case TSX:
		return "tsx"
	case CSharp:
		return "csharp"
	case Swift:
		return "swift"
	}
	return "unknown"
}

// File is one parsed source file. Close releases the tree when done.
type File struct {
	lang     Lang
	language *gotreesitter.Language
	src      []byte
	tree     *gotreesitter.Tree
}

// Parse parses src with the grammar for lang. A syntax error is not a Go
// error: the tree still exists and HasError reports it, so callers can keep
// whatever declarations the parser recovered.
func Parse(lang Lang, src []byte) (*File, error) {
	language := lang.Language()
	if language == nil {
		return nil, fmt.Errorf("tsparse: unknown language %d", lang)
	}
	parser := gotreesitter.NewParser(language)
	tree, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("tsparse: %s: %w", lang, err)
	}
	return &File{lang: lang, language: language, src: src, tree: tree}, nil
}

// Close releases the underlying tree.
func (f *File) Close() {
	if f != nil && f.tree != nil {
		f.tree.Release()
		f.tree = nil
	}
}

// Lang returns the parsed language.
func (f *File) Lang() Lang { return f.lang }

// Source returns the parsed bytes.
func (f *File) Source() []byte { return f.src }

// Root returns the root node.
func (f *File) Root() *gotreesitter.Node {
	if f == nil || f.tree == nil {
		return nil
	}
	return f.tree.RootNode()
}

// HasError reports whether the tree holds a syntax error or a missing node.
func (f *File) HasError() bool {
	root := f.Root()
	return root == nil || root.HasErrorOrMissing()
}

// Type returns a node's grammar type.
func (f *File) Type(n *gotreesitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Type(f.language)
}

// Text returns a node's source text.
func (f *File) Text(n *gotreesitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(f.src)
}

// Line returns a node's 1-based starting line.
func (f *File) Line(n *gotreesitter.Node) int {
	if n == nil {
		return 0
	}
	return int(n.StartPoint().Row) + 1
}

// Field returns the named field child of n, if any.
func (f *File) Field(n *gotreesitter.Node, name string) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name, f.language)
}

// Child returns the first direct child of n with type typ.
func (f *File) Child(n *gotreesitter.Node, typ string) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if f.Type(c) == typ {
			return c
		}
	}
	return nil
}

// Children returns the direct children of n with type typ.
func (f *File) Children(n *gotreesitter.Node, typ string) []*gotreesitter.Node {
	if n == nil {
		return nil
	}
	var out []*gotreesitter.Node
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if f.Type(c) == typ {
			out = append(out, c)
		}
	}
	return out
}

// NamedChild returns the first direct named child of n with type typ.
func (f *File) NamedChild(n *gotreesitter.Node, typ string) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if f.Type(c) == typ {
			return c
		}
	}
	return nil
}

// HasChild reports whether a direct child has type typ.
func (f *File) HasChild(n *gotreesitter.Node, typ string) bool {
	return f.Child(n, typ) != nil
}

// FieldName returns the grammar field name of n's i-th child.
func (f *File) FieldName(n *gotreesitter.Node, i int) string {
	if n == nil {
		return ""
	}
	return n.FieldNameForChild(i, f.language)
}

// TopLevel returns root's named children.
func (f *File) TopLevel() []*gotreesitter.Node {
	root := f.Root()
	if root == nil {
		return nil
	}
	var out []*gotreesitter.Node
	for i := 0; i < root.NamedChildCount(); i++ {
		out = append(out, root.NamedChild(i))
	}
	return out
}

// Walk visits n and every descendant in source order.
func (f *File) Walk(n *gotreesitter.Node, fn func(*gotreesitter.Node) bool) {
	if n == nil {
		return
	}
	if !fn(n) {
		return
	}
	for i := 0; i < n.ChildCount(); i++ {
		f.Walk(n.Child(i), fn)
	}
}

// Descendants appends every descendant of n (n included) whose type is typ.
func (f *File) Descendants(n *gotreesitter.Node, typ string) []*gotreesitter.Node {
	var out []*gotreesitter.Node
	f.Walk(n, func(c *gotreesitter.Node) bool {
		if f.Type(c) == typ {
			out = append(out, c)
		}
		return true
	})
	return out
}

// Unquote strips one level of matching ' or " quotes from a literal text.
func Unquote(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return "", false
	}
	q := s[0]
	if (q != '\'' && q != '"') || s[len(s)-1] != q {
		return "", false
	}
	return s[1 : len(s)-1], true
}
