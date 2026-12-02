package pyparse

import (
	"testing"

	"golang-anything/internal/model"
)

func TestParseClassAndEnum(t *testing.T) {
	src := `from enum import Enum

class Color(Enum):
    RED = "red"
    BLUE = "blue"

class Point:
    def __init__(self, x: int, y: int = 0):
        self.x: int = x
        self.y: int = y
        self._secret: str = ""

    def shift(self, dx: int) -> int:
        self.x += dx
        return self.x

    def other(self, peer: "Point") -> int:
        return 0
`
	unit := Parse("shapes.py", []byte(src))
	if len(unit.Classes) != 2 {
		t.Fatalf("classes = %+v", unit.Classes)
	}
	color := unit.Classes[0]
	if color.Kind != "enum" || len(color.EnumMembers) != 2 || color.EnumMembers[0].Value != "red" {
		t.Fatalf("enum = %+v", color)
	}
	point := unit.Classes[1]
	if len(point.Constructor) != 2 || point.Constructor[0].Type.String() != "int" {
		t.Fatalf("constructor = %+v", point.Constructor)
	}
	if len(point.Fields) != 2 || point.Fields[0].Name != "x" || point.Fields[1].Name != "y" {
		t.Fatalf("fields = %+v", point.Fields)
	}
	if len(point.Methods) != 2 || point.Methods[0].Name != "shift" {
		t.Fatalf("methods = %+v", point.Methods)
	}
	if point.Methods[1].Params[0].Type.Kind != model.Named {
		t.Fatalf("peer param = %s", point.Methods[1].Params[0].Type)
	}
}
