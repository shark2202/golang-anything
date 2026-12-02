package gotarget

// protocolDiffSource 是 diff 驱动需要的协议子集：录制回调的轨迹和重放。
// diff 没有宿主，也没有会话/任务，因此只生成这一部分；c-shared 与 WASM
// 使用完整的 protocolSource。
const protocolDiffSource = `package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// bridgeSession 只是让共享的 convRuntime 通过类型检查；diff 永远以
// nil 会话调用 convertWith。
type bridgeSession struct{}

func bridgeInvokeCallback(s *bridgeSession, handle any, t reflect.Type, args []reflect.Value) []reflect.Value {
	panic(convPanic{msg: "diff 回放不能调用实时宿主回调"})
}

type bridgeTrace struct {
	Args []any   ` + "`json:\"args\"`" + `
	OK   any     ` + "`json:\"ok,omitempty\"`" + `
	Err  *string ` + "`json:\"err,omitempty\"`" + `
}

func callbackFailure(out []reflect.Value, t reflect.Type, err error) []reflect.Value {
	out[t.NumOut()-1] = reflect.ValueOf(err)
	return out
}

func callbackResults(out []reflect.Value, t reflect.Type, value any) []reflect.Value {
	n := t.NumOut() - 1
	if n <= 0 {
		return out
	}
	if n == 1 {
		out[0] = convertWith(value, t.Out(0), nil)
		return out
	}
	items, ok := value.([]any)
	if !ok || len(items) != n {
		panic(convPanic{msg: fmt.Sprintf("回调返回 %d 个结果，期望 %d", len(items), n)})
	}
	for i := 0; i < n; i++ {
		out[i] = convertWith(items[i], t.Out(i), nil)
	}
	return out
}

var (
	bridgeTraceMu sync.Mutex
	bridgeTraces  map[string][]bridgeTrace
	bridgeTraceAt map[string]int
)

func bridgeResetTraces(traces map[string][]bridgeTrace) {
	bridgeTraceMu.Lock()
	bridgeTraces = traces
	bridgeTraceAt = map[string]int{}
	bridgeTraceMu.Unlock()
}

func bridgeLeftoverTraces() []string {
	bridgeTraceMu.Lock()
	defer bridgeTraceMu.Unlock()
	var out []string
	for key, list := range bridgeTraces {
		if bridgeTraceAt[key] < len(list) {
			out = append(out, key)
		}
	}
	return out
}

func bridgeArgsEqual(want, got any) bool {
	ok, _ := equal(want, got, 0)
	return ok
}

func replayCallback(t reflect.Type, handle any, args []reflect.Value) []reflect.Value {
	out := make([]reflect.Value, t.NumOut())
	for i := range out {
		out[i] = reflect.Zero(t.Out(i))
	}
	key := fmt.Sprint(handle)
	bridgeTraceMu.Lock()
	list := bridgeTraces[key]
	at := bridgeTraceAt[key]
	if at >= len(list) {
		bridgeTraceMu.Unlock()
		panic(convPanic{msg: fmt.Sprintf("端口调用了比录制更多次的回调 %s", key)})
	}
	entry := list[at]
	bridgeTraceAt[key] = at + 1
	bridgeTraceMu.Unlock()

	actual := make([]any, len(args))
	for i := range args {
		actual[i] = normalize(encode(args[i].Interface()))
	}
	if !bridgeArgsEqual(normalize(cloneJSON(entry.Args)), actual) {
		panic(convPanic{msg: fmt.Sprintf("回调 %s 第 %d 次参数不同", key, at+1)})
	}
	if entry.Err != nil && *entry.Err != "" {
		return callbackFailure(out, t, fmt.Errorf("%s", *entry.Err))
	}
	return callbackResults(out, t, normalize(cloneJSON(entry.OK)))
}

func cloneJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return v
	}
	return out
}
`
