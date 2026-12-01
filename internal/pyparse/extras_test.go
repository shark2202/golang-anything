package pyparse

import (
	"reflect"
	"testing"
)

func TestPythonCompiled(t *testing.T) {
	source := `import numba
import jax

@numba.jit
def fast(x):
    return x

@jax.jit
def also_fast(x):
    return x

@cython.boundscheck(False)
def cy(x):
    return x

def plain(x):
    return x
`
	got := PythonCompiled(source)
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	want := []string{"fast", "also_fast", "cy"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("compiled = %v, want %v", names, want)
	}
	if got[0].Compiler != "numba" || got[1].Compiler != "JAX" || got[2].Compiler != "Cython" {
		t.Fatalf("compilers = %+v", got)
	}
}

func TestDataclassTypes(t *testing.T) {
	source := `from dataclasses import dataclass
from typing import ClassVar

@dataclass
class Point:
    x: int
    y: int = 0
    label: ClassVar[str] = "p"
    def norm(self) -> float:
        return 0.0

class Plain:
    x: int
`
	types := DataclassTypes(source)
	if len(types) != 1 || types[0].Name != "Point" {
		t.Fatalf("dataclasses = %+v", types)
	}
	if len(types[0].Fields) != 2 {
		t.Fatalf("fields = %+v", types[0].Fields)
	}
	if types[0].Fields[0].Name != "x" || types[0].Fields[0].Type != "int" || types[0].Fields[0].Optional {
		t.Fatalf("x = %+v", types[0].Fields[0])
	}
	if types[0].Fields[1].Name != "y" || !types[0].Fields[1].Optional {
		t.Fatalf("y = %+v", types[0].Fields[1])
	}
}
