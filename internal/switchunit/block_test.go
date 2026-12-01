package switchunit

import (
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func manifestForName(pkg string) model.Manifest {
	return model.Manifest{Package: pkg}
}

func sampleBlock(pkg string) string {
	return blockSource(pkg, "util", "GOLANG_ANYTHING_UNIT_UTIL", "../go/util/wrapper/util.py", "../go/util",
		[]string{"one", "two"})
}

func TestInsertBeforeMainGuardAndRemoveByteForByte(t *testing.T) {
	text := "def one(a):\n    return a\n\nif __name__ == \"__main__\":\n    print(one(1))\n"
	block := sampleBlock("util")
	on := insertBlock(text, block)
	if strings.Index(on, ">>> golang-anything") > strings.Index(on, "if __name__") {
		t.Fatalf("block went after the main guard:\n%s", on)
	}
	off, found := removeBlock(on, "util")
	if !found {
		t.Fatal("block not found")
	}
	if off != text {
		t.Fatalf("not restored byte for byte:\n%q\n%q", off, text)
	}
}

func TestFileWithoutFinalNewlineGetsItBack(t *testing.T) {
	text := "def one(a):\n    return a"
	on := insertBlock(text, sampleBlock("util"))
	if !strings.Contains(on, eofNote) {
		t.Fatalf("no newline note:\n%s", on)
	}
	off, found := removeBlock(on, "util")
	if !found || off != text {
		t.Fatalf("not restored byte for byte: found=%v\n%q\n%q", found, off, text)
	}
}

func TestRemoveLeavesOtherTextAlone(t *testing.T) {
	text := "def two(a):\n    return a\n"
	on := insertBlock(text, sampleBlock("util"))
	before := "x = 1\n" + on + "\ny = 2\n"
	off, found := removeBlock(before, "util")
	if !found || off != "x = 1\n"+text+"\ny = 2\n" {
		t.Fatalf("wrong removal: %v\n%q", found, off)
	}
	if _, found := removeBlock(text, "util"); found {
		t.Fatal("found a block that is not there")
	}
}

func TestInsertingTwiceKeepsOneBlock(t *testing.T) {
	text := "def one(a):\n    return a\n"
	once := insertBlock(text, sampleBlock("util"))
	base, _ := removeBlock(once, "util")
	twice := insertBlock(base, sampleBlock("util"))
	if once != twice {
		t.Fatalf("second enable differs:\n%s\n%s", once, twice)
	}
	if strings.Count(twice, startTag+" util is on.") != 1 {
		t.Fatalf("more than one block:\n%s", twice)
	}
}

func TestSwitchName(t *testing.T) {
	for pkg, want := range map[string]string{
		"slug":       "GOLANG_ANYTHING_UNIT_SLUG",
		"text-kit":   "GOLANG_ANYTHING_UNIT_TEXT_KIT",
		"Text.Kit 2": "GOLANG_ANYTHING_UNIT_TEXT_KIT_2",
		"9lives":     "GOLANG_ANYTHING_UNIT_9LIVES",
	} {
		m := manifestForName(pkg)
		if got := SwitchName(m); got != want {
			t.Fatalf("SwitchName(%q) = %q, want %q", pkg, got, want)
		}
	}
}

func TestNodeBlockUsesJSCommentAndRestores(t *testing.T) {
	text := "export function one(a) {\n  return a;\n}\n"
	sample := nodeBlock(manifestForName("util"), "../go/util/wrapper/node/util.ts", "../go/util", true, []string{"one"})
	if !strings.HasPrefix(sample, "// >>> golang-anything:") {
		t.Fatalf("Node block does not use a JS comment:\n%s", sample)
	}
	on := insertAfterPreamble(text, sample)
	off, found := removeBlock(on, "util")
	if !found || off != text {
		t.Fatalf("not restored byte for byte: found=%v\n%q\n%q", found, off, text)
	}
}

func TestRemoveJavaGuardsRestores(t *testing.T) {
	m := manifestForName("util")
	fn := model.Func{Name: "one", Params: []model.Param{{Name: "a", Type: model.Type{Kind: model.Int32}}},
		Results: []model.Type{{Kind: model.Int32}}}
	original := "    public static int one(int a) {\n        return a;\n    }\n"
	at := strings.Index(original, "{") + 1
	edited := original[:at] + "\n" + javaGuard(m, fn, "GolangAnythingUtil") + original[at:]
	if !hasJavaGuards(edited, "util") {
		t.Fatal("guard marker not found")
	}
	restored, found := removeJavaGuards(edited, "util")
	if !found || restored != original {
		t.Fatalf("not restored byte for byte: found=%v\n%q\n%q", found, restored, original)
	}
	if restored, found := removeJavaGuards(original, "util"); found || restored != original {
		t.Fatal("removal changed a source with no guard")
	}
}
