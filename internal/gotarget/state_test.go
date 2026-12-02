package gotarget

import (
	"strings"
	"testing"

	"golang-anything/internal/model"
)

func TestStateThroughCallsPropagatesChain(t *testing.T) {
	fns := []model.Func{
		{Name: "now", Kept: "reads the clock (`System.currentTimeMillis`)", Calls: []string{"System.currentTimeMillis"}},
		{Name: "stamp", Calls: []string{"now"}},
		{Name: "echo"},
	}
	reasons := StateThroughCalls(fns)
	if !strings.HasPrefix(reasons[0], "reads the clock (") {
		t.Fatalf("now = %q", reasons[0])
	}
	want := "calls `now`, which reads the clock (`System.currentTimeMillis`)"
	if reasons[1] != want {
		t.Fatalf("stamp = %q，期望 %q", reasons[1], want)
	}
	if reasons[2] != "" {
		t.Fatalf("echo = %q", reasons[2])
	}
}

func TestStateThroughCallsWithOutside(t *testing.T) {
	fns := []model.Func{{Name: "stamp", Calls: []string{"Helper.now"}}}
	outside := []model.Func{{Name: "now", Receiver: "Helper",
		Kept: "reads the clock (`System.currentTimeMillis`)"}}
	reasons := StateThroughCallsWith(fns, outside)
	want := "calls `Helper.now`, which reads the clock (`System.currentTimeMillis`)"
	if reasons[0] != want {
		t.Fatalf("stamp = %q，期望 %q", reasons[0], want)
	}
}

// 签名类保留（重载/回调）不沿调用链传播：调用者仍可移植。
func TestStateThroughCallsIgnoresSignatureKeeps(t *testing.T) {
	fns := []model.Func{
		{Name: "overloaded", Kept: "重载签名"},
		{Name: "caller", Calls: []string{"overloaded"}},
	}
	if reasons := StateThroughCalls(fns); reasons[1] != "" {
		t.Fatalf("caller = %q", reasons[1])
	}
}
