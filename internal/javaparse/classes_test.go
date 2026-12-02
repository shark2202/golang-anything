package javaparse

import (
	"testing"

	"golang-anything/internal/model"
)

func TestParseClassMembersAndEnum(t *testing.T) {
	src := `package demo;

enum Mode {
    FAST("fast"),
    SLOW("slow");
    private final String wire;
    Mode(String wire) { this.wire = wire; }
}

public final class Counter {
    private int value;
    public Counter(int value) { this.value = value; }
    public int value() { return value; }
    public int add(int delta) { value += delta; return value; }
    public Mode mode() { return Mode.FAST; }
    public void setMode(Mode mode) { }
    public Counter copy(Counter other) { return other; }
}
`
	unit := Parse("demo/Counter.java", []byte(src))
	if len(unit.Classes) != 2 {
		t.Fatalf("classes = %+v", unit.Classes)
	}
	var counter, mode model.Class
	for _, class := range unit.Classes {
		if class.Kind == "enum" {
			mode = class
		} else {
			counter = class
		}
	}
	if mode.Name != "Mode" || len(mode.EnumMembers) != 2 || mode.EnumMembers[0].Value != "fast" {
		t.Fatalf("enum = %+v", mode)
	}
	if len(counter.Constructor) != 1 || counter.Constructor[0].Type.String() != "int32" {
		t.Fatalf("constructor = %+v", counter.Constructor)
	}
	if len(counter.Methods) != 5 {
		t.Fatalf("methods = %+v", counter.Methods)
	}
	if counter.Methods[4].Params[0].Type.Kind != model.Named {
		t.Fatalf("copy param = %s", counter.Methods[4].Params[0].Type)
	}
	found := false
	for _, method := range counter.Methods {
		if method.Name == "mode" && method.Results[0].Kind == model.EnumRef {
			found = true
		}
	}
	if !found {
		t.Fatalf("mode result did not link to enum: %+v", counter.Methods)
	}
}
