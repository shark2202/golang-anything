package lang

import (
	"testing"

	"golang-anything/internal/model"
)

func TestParseTSClassAndConstEnum(t *testing.T) {
	src := `export const Color = { RED: 'red', BLUE: 'blue' } as const;
export type Color = (typeof Color)[keyof typeof Color];

export class Point {
  private x: number;
  constructor(x: number) { this.x = x; }
  shift(dx: number): number { return this.x + dx; }
  color(): Color { return Color.RED; }
  setColor(color: Color): void {}
  peer(other: Point): Point { return other; }
}
`
	unit, err := Parse(model.Ts, "shapes.ts", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(unit.Classes) != 2 {
		t.Fatalf("classes = %+v", unit.Classes)
	}
	var color, point model.Class
	for _, class := range unit.Classes {
		if class.Kind == "enum" {
			color = class
		} else {
			point = class
		}
	}
	if len(color.EnumMembers) != 2 || color.EnumMembers[0].Value != "red" {
		t.Fatalf("enum = %+v", color)
	}
	if len(point.Constructor) != 1 || point.Constructor[0].Type.String() != "float64" {
		t.Fatalf("constructor = %+v", point.Constructor)
	}
	for _, method := range point.Methods {
		if method.Name == "color" && method.Results[0].Kind != model.EnumRef {
			t.Fatalf("color result = %s", method.Results[0])
		}
		if method.Name == "peer" && method.Params[0].Type.Kind != model.Named {
			t.Fatalf("peer param = %s", method.Params[0].Type)
		}
	}
}
