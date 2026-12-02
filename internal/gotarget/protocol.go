package gotarget

// protocolSource 是 c-shared、WASM 和 diff 驱动共用的回桥挂起协议。
//
// 一次调用在 Go 侧是一个 session：
//
//   - 端口代码调用宿主回调时，调用 goroutine 把请求放进 events 并阻塞在
//     resume 上；导出的 GoCall 立即把 {"call": {...}} 返回给宿主。
//   - 宿主完成回调后调用 GoResume(token, {"ok": ...} | {"err": ...})，
//     GoResume 把结果送回同一个 goroutine，并返回下一段。
//   - 因此 C/JS 边界上永远没有跨语言函数指针，也没有宿主代码在 Go 线程上
//     执行：异常、重入和线程亲和都由宿主自己的调用栈决定。
//
// token/handle 只是字符串句柄；session 和 pending goroutine 由 registry
// 持有，GC 不会在挂起期间回收它们。
const protocolSource = `package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
)

// bridgeTrace 是录制时一次宿主回调的调用记录。diff 回放没有宿主，
// 就用它依次回答端口发起的回调。
type bridgeTrace struct {
	Args []any   ` + "`json:\"args\"`" + `
	OK   any     ` + "`json:\"ok,omitempty\"`" + `
	Err  *string ` + "`json:\"err,omitempty\"`" + `
}

type bridgeReply struct {
	value any
	err   error
}

type bridgeCallRequest struct {
	Token  string ` + "`json:\"token\"`" + `
	Handle any    ` + "`json:\"handle\"`" + `
	Args   []any  ` + "`json:\"args\"`" + `
}

type bridgeEvent struct {
	call   *bridgeCallRequest
	result any
	err    error
	done   bool
}

type bridgeSession struct {
	events   chan bridgeEvent
	resume   chan bridgeReply
	cancel   chan struct{}
	once     sync.Once
	mu       sync.Mutex
	tokens   []string
	iterDone bool
	task     *bridgeTask
}

var (
	bridgeSessions sync.Map // token -> *bridgeSession
	bridgeSeq      uint64
	bridgeSeqMu    sync.Mutex
	bridgeTaskMap  sync.Map // task id -> *bridgeTask
	bridgeIterMap  sync.Map // iterator id -> *bridgeIterator
)

func bridgeNextID(prefix string) string {
	bridgeSeqMu.Lock()
	bridgeSeq++
	n := bridgeSeq
	bridgeSeqMu.Unlock()
	return fmt.Sprintf("%s%d", prefix, n)
}

func newBridgeSession() *bridgeSession {
	return &bridgeSession{
		events: make(chan bridgeEvent, 8),
		resume: make(chan bridgeReply),
		cancel: make(chan struct{}),
	}
}

func (s *bridgeSession) stop() { s.once.Do(func() { close(s.cancel) }) }

func (s *bridgeSession) addToken(token string) {
	s.mu.Lock()
	s.tokens = append(s.tokens, token)
	s.mu.Unlock()
}

func (s *bridgeSession) cleanup() {
	s.mu.Lock()
	tokens := s.tokens
	s.tokens = nil
	s.mu.Unlock()
	for _, token := range tokens {
		bridgeSessions.Delete(token)
	}
}

// next 返回宿主看到的下一段。done 时通常是 {"ok": ...}/{"err": ...}；
// 生成器的下一项用 {"done": true} 表示流结束。
func (s *bridgeSession) next() any {
	select {
	case ev := <-s.events:
		if ev.done {
			if s.task != nil {
				s.task.done = true
				s.task.result = ev.result
				s.task.err = ev.err
			}
			s.cleanup()
			if ev.err != nil {
				return map[string]any{"err": ev.err.Error()}
			}
			if s.iterDone {
				return map[string]any{"done": true}
			}
			return map[string]any{"ok": wireify(ev.result)}
		}
		token := bridgeNextID("cb")
		ev.call.Token = token
		s.addToken(token)
		bridgeSessions.Store(token, s)
		return map[string]any{"call": map[string]any{
			"token":  token,
			"handle": wireify(ev.call.Handle),
			"args":   wireify(ev.call.Args),
		}}
	case <-s.cancel:
		s.cleanup()
		return map[string]any{"err": "CancelledError: 调用已取消"}
	}
}

// bridgeStart 开始一次同步调用，并返回第一段。
func bridgeStart(fn, argsJSON string) any {
	s := newBridgeSession()
	go func() {
		res, err := call(s, fn, argsJSON)
		select {
		case s.events <- bridgeEvent{result: res, err: err, done: true}:
		case <-s.cancel:
		}
	}()
	return s.next()
}

// bridgeResume 把宿主回调的结果送回挂起的 goroutine，并返回下一段。
func bridgeResume(token, replyJSON string) any {
	v, ok := bridgeSessions.Load(token)
	if !ok {
		return map[string]any{"err": "CancelledError: 回调令牌已失效"}
	}
	s := v.(*bridgeSession)
	bridgeSessions.Delete(token)
	reply := parseBridgeReply(replyJSON)
	select {
	case s.resume <- reply:
	case <-s.cancel:
		return map[string]any{"err": "CancelledError: 调用已取消"}
	}
	return s.next()
}

func parseBridgeReply(raw string) bridgeReply {
	var obj map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return bridgeReply{err: fmt.Errorf("回调结果不是 JSON 对象: %v", err)}
	}
	if e, ok := obj["err"]; ok && e != nil {
		return bridgeReply{err: fmt.Errorf("%v", e)}
	}
	return bridgeReply{value: normalize(obj["ok"])}
}

func bridgeCancel(token string) any {
	if v, ok := bridgeSessions.Load(token); ok {
		v.(*bridgeSession).stop()
		bridgeSessions.Delete(token)
	}
	return map[string]any{"ok": true}
}

func bridgeInvokeCallback(s *bridgeSession, handle any, t reflect.Type, args []reflect.Value) []reflect.Value {
	return s.invokeCallback(handle, t, args)
}

// invokeCallback 在端口 goroutine 中调用宿主回调：请求交给 GoCall 的
// 驱动方，自己在 resume 上等待。port 拿到的 error 就是宿主异常。
func (s *bridgeSession) invokeCallback(handle any, t reflect.Type, args []reflect.Value) []reflect.Value {
	out := make([]reflect.Value, t.NumOut())
	for i := range out {
		out[i] = reflect.Zero(t.Out(i))
	}
	values := make([]any, len(args))
	for i := range args {
		values[i] = encode(args[i].Interface())
	}
	select {
	case s.events <- bridgeEvent{call: &bridgeCallRequest{Handle: handle, Args: values}}:
	case <-s.cancel:
		return callbackFailure(out, t, fmt.Errorf("CancelledError: 调用已取消"))
	}
	var reply bridgeReply
	select {
	case reply = <-s.resume:
	case <-s.cancel:
		reply.err = fmt.Errorf("CancelledError: 调用已取消")
	}
	if reply.err != nil {
		return callbackFailure(out, t, reply.err)
	}
	return callbackResults(out, t, reply.value)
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

// ---------------------------------------------------------------------------
// diff 回放的录制回调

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

// bridgeLeftoverTraces 返回没有被端口调用完的回调名：调用次数少于此数
// 说明端口跳过了回调，用例必须判失败。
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

func bridgeArgsEqual(want, got any) bool { return reflect.DeepEqual(want, got) }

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

// cloneJSON 把录制值重新编码一遍，避免 normalize 原地改写 trace。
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

// ---------------------------------------------------------------------------
// 异步任务：端口函数跑在 goroutine 中，宿主轮询/恢复。

type bridgeTask struct {
	id     string
	sess   *bridgeSession
	done   bool
	result any
	err    error
}

func bridgeAsyncStart(fn, argsJSON string) any {
	s := newBridgeSession()
	id := bridgeNextID("task")
	task := &bridgeTask{id: id, sess: s}
	s.task = task
	bridgeTaskMap.Store(id, task)
	go func() {
		res, err := call(s, fn, argsJSON)
		select {
		case s.events <- bridgeEvent{result: res, err: err, done: true}:
		case <-s.cancel:
		}
	}()
	return map[string]any{"task": id}
}

func bridgeTaskResponse(task *bridgeTask) any {
	if task.err != nil {
		return map[string]any{"err": task.err.Error()}
	}
	return map[string]any{"ok": wireify(task.result)}
}

func bridgeAsyncPoll(id string, waitMs int) any {
	v, ok := bridgeTaskMap.Load(id)
	if !ok {
		return map[string]any{"err": "CancelledError: 任务不存在或已取消"}
	}
	task := v.(*bridgeTask)
	if task.done {
		bridgeTaskMap.Delete(id)
		return bridgeTaskResponse(task)
	}
	var timeout <-chan time.Time
	if waitMs > 0 {
		timeout = time.After(time.Duration(waitMs) * time.Millisecond)
	}
	select {
	case ev := <-task.sess.events:
		if ev.done {
			task.done = true
			task.result = ev.result
			task.err = ev.err
			bridgeTaskMap.Delete(id)
			return bridgeTaskResponse(task)
		}
		token := bridgeNextID("cb")
		ev.call.Token = token
		task.sess.addToken(token)
		bridgeSessions.Store(token, task.sess)
		return map[string]any{"call": map[string]any{
			"token":  token,
			"handle": wireify(ev.call.Handle),
			"args":   wireify(ev.call.Args),
		}}
	case <-timeout:
		return map[string]any{"pending": true}
	case <-task.sess.cancel:
		bridgeTaskMap.Delete(id)
		return map[string]any{"err": "CancelledError: 调用已取消"}
	}
}

func bridgeAsyncCancel(id string) any {
	if v, ok := bridgeTaskMap.Load(id); ok {
		task := v.(*bridgeTask)
		task.sess.stop()
		bridgeTaskMap.Delete(id)
	}
	return map[string]any{"ok": true}
}

// ---------------------------------------------------------------------------
// 生成器：端口持有状态机闭包，宿主每次拉一项。

type bridgeIterator struct {
	id     string
	next   func() (any, bool, error)
	mu     sync.Mutex
	active *bridgeSession
	closed bool
}

func bridgeIterStart(fn, argsJSON string) any {
	s := newBridgeSession()
	go func() {
		next, err := iterCall(s, fn, argsJSON)
		if err != nil {
			s.events <- bridgeEvent{err: err, done: true}
			return
		}
		id := bridgeNextID("iter")
		bridgeIterMap.Store(id, &bridgeIterator{id: id, next: next})
		s.events <- bridgeEvent{result: map[string]any{"$iter": id}, done: true}
	}()
	return s.next()
}

func bridgeIterNext(id string) any {
	v, ok := bridgeIterMap.Load(id)
	if !ok {
		return map[string]any{"err": "StopIteration: 迭代器不存在或已关闭"}
	}
	it := v.(*bridgeIterator)
	it.mu.Lock()
	if it.closed || it.next == nil {
		it.mu.Unlock()
		return map[string]any{"err": "StopIteration: 迭代器已关闭"}
	}
	if it.active != nil {
		it.mu.Unlock()
		return map[string]any{"err": "RuntimeError: 迭代器正在执行上一次 next"}
	}
	next := it.next
	s := newBridgeSession()
	s.iterDone = true
	it.active = s
	it.mu.Unlock()

	go func() {
		value, more, err := next()
		if err != nil {
			s.events <- bridgeEvent{err: err, done: true}
			return
		}
		if !more {
			s.events <- bridgeEvent{done: true}
			return
		}
		s.iterDone = false
		s.events <- bridgeEvent{result: value, done: true}
	}()
	resp := s.next()
	it.mu.Lock()
	if it.active == s {
		it.active = nil
	}
	it.mu.Unlock()
	return resp
}

func bridgeIterClose(id string) any {
	if v, ok := bridgeIterMap.LoadAndDelete(id); ok {
		it := v.(*bridgeIterator)
		it.mu.Lock()
		it.closed = true
		if it.active != nil {
			it.active.stop()
			it.active = nil
		}
		it.mu.Unlock()
	}
	return map[string]any{"ok": true}
}
`
