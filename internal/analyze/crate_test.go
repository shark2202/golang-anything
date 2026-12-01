package analyze

import (
	"testing"

	"golang-anything/internal/model"
)

func TestCrateFor(t *testing.T) {
	if m := CrateFor(model.Ts, "yaml"); m == nil || m.Crates != "gopkg.in/yaml.v3" {
		t.Fatalf("ts yaml = %+v", m)
	}
	if m := CrateFor(model.Python, "requests"); m == nil || m.Crates != "net/http" {
		t.Fatalf("python requests = %+v", m)
	}
	if m := CrateFor(model.Ruby, "sinatra"); m != nil {
		t.Fatalf("ruby = %+v", m)
	}
}

func TestChangedPorts(t *testing.T) {
	ports := []Port{
		{Dir: "a", ChangedUpstream: "source changed"},
		{Dir: "b"},
		{Dir: "c", ChangedUpstream: "cases changed"},
	}
	if got := ChangedPorts(ports); got != 2 {
		t.Fatalf("ChangedPorts = %d, want 2", got)
	}
}
