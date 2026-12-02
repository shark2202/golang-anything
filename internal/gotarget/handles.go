package gotarget

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// handleRuntimeSource 是 c-shared 与 WASM 回桥共用的不透明句柄协议。
//
// 协议（GoCall 的保留函数名）：
//
//	__ga_new     [class, ...ctorArgs]        -> {$handle, $class}
//	__ga_method  [handle, method, ...args]   -> 结果
//	__ga_get     [handle, field]             -> 字段值
//	__ga_set     [handle, field, value]      -> nil
//	__ga_retain  [handle]                    -> 引用计数
//	__ga_release [handle]                    -> 引用计数
//	__ga_info    [handle]                    -> {id,class,refs}
//	__ga_stats   []                          -> {handles,next}
//
// 句柄是进程级的不透明整数。注册表强引用 Go 对象，所以 Go GC 不会回收仍被
// 宿主持有的实例；宿主 finalizer 只是兜底，显式 release 才是确定性的释放。
// 同一句柄上的方法由入口互斥锁串行化；不同句柄可被不同线程并发调用，句柄
// 本身不绑定线程。释放后的句柄返回 ReferenceError，而不是未定义行为。
func handleRuntimeSource(m model.Manifest) string {
	var b strings.Builder
	b.WriteString(handleRuntimeCommon)
	for i := range m.Classes {
		class := m.Classes[i]
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		b.WriteString(handleClassSource(class))
	}
	b.WriteString(handleEncodeSource(m))
	b.WriteString(handleNewSource(m))
	b.WriteString(handleRuntimeTail)
	return b.String()
}

const handleRuntimeCommon = `
// gaObject 是一个跨桥实例。实现类型由生成器为每个类写出，方法/字段名保持
// 源语言拼写。
type gaObject interface {
	gaClass() string
	gaValue() any
	gaIdentity() any
	gaMethod(name string, args []any) (any, error)
	gaGet(name string) (any, error)
	gaSet(name string, value any) error
}

type gaEntry struct {
	mu    sync.Mutex
	id    uint64
	class string
	obj   gaObject
	refs  int
	dead  bool
}

var (
	gaMu       sync.Mutex
	gaEntries  = map[uint64]*gaEntry{}
	gaByObject = map[any]uint64{}
	gaNextID   uint64 = 1
)

type gaEnumValue struct {
	Type   string
	Member string
	Value  string
}

func (e gaEnumValue) gaEnumType() string   { return e.Type }
func (e gaEnumValue) gaEnumMember() string { return e.Member }
func (e gaEnumValue) gaEnumValue() string  { return e.Value }

func gaEnumMarker(typ, member, value string) map[string]any {
	return map[string]any{"$enum": map[string]any{
		"type": typ, "member": member, "value": value,
	}}
}

func gaMarker(id uint64, class string) map[string]any {
	return map[string]any{"$handle": id, "$class": class}
}

func gaToID(v any) (uint64, bool) {
	switch x := v.(type) {
	case int:
		if x >= 0 {
			return uint64(x), true
		}
	case int64:
		if x >= 0 {
			return uint64(x), true
		}
	case float64:
		if x >= 0 && x == float64(uint64(x)) {
			return uint64(x), true
		}
	case float32:
		if x >= 0 && float64(x) == float64(uint64(x)) {
			return uint64(x), true
		}
	}
	return 0, false
}

// gaRegister 把一个新对象交给宿主。已有同一指针的句柄时复用 id 并增加引用，
// 因此同一个 Go 对象在宿主侧保持身份（identity）相等。
func gaRegister(obj gaObject) map[string]any {
	gaMu.Lock()
	defer gaMu.Unlock()
	key := obj.gaIdentity()
	if key != nil {
		if id, ok := gaByObject[key]; ok {
			if entry := gaEntries[id]; entry != nil {
				entry.refs++
				return gaMarker(id, entry.class)
			}
		}
	}
	id := gaNextID
	gaNextID++
	entry := &gaEntry{id: id, class: obj.gaClass(), obj: obj, refs: 1}
	gaEntries[id] = entry
	if key != nil {
		gaByObject[key] = id
	}
	return gaMarker(id, obj.gaClass())
}

// gaAcquire 取一个临时引用，让 release 在方法运行期间不能删除对象。
func gaAcquire(id uint64) *gaEntry {
	gaMu.Lock()
	defer gaMu.Unlock()
	entry := gaEntries[id]
	if entry == nil || entry.dead {
		return nil
	}
	entry.refs++
	return entry
}

func gaDone(entry *gaEntry) {
	gaMu.Lock()
	defer gaMu.Unlock()
	entry.refs--
	if entry.refs <= 0 {
		entry.dead = true
		delete(gaEntries, entry.id)
		if key := entry.obj.gaIdentity(); key != nil {
			if gaByObject[key] == entry.id {
				delete(gaByObject, key)
			}
		}
	}
}

func gaRelease(id uint64) (int, error) {
	gaMu.Lock()
	defer gaMu.Unlock()
	entry := gaEntries[id]
	if entry == nil || entry.dead {
		return 0, fmt.Errorf("ReferenceError: 句柄 %d 已释放或不存在", id)
	}
	entry.refs--
	if entry.refs <= 0 {
		entry.dead = true
		delete(gaEntries, id)
		if key := entry.obj.gaIdentity(); key != nil {
			if gaByObject[key] == id {
				delete(gaByObject, key)
			}
		}
		return 0, nil
	}
	return entry.refs, nil
}

func gaRetain(id uint64) (int, error) {
	gaMu.Lock()
	defer gaMu.Unlock()
	entry := gaEntries[id]
	if entry == nil || entry.dead {
		return 0, fmt.Errorf("ReferenceError: 句柄 %d 已释放或不存在", id)
	}
	entry.refs++
	return entry.refs, nil
}

func gaInfo(id uint64) (any, error) {
	gaMu.Lock()
	defer gaMu.Unlock()
	entry := gaEntries[id]
	if entry == nil || entry.dead {
		return nil, fmt.Errorf("ReferenceError: 句柄 %d 已释放或不存在", id)
	}
	return map[string]any{"id": id, "class": entry.class, "refs": entry.refs}, nil
}

func gaStats() any {
	gaMu.Lock()
	defer gaMu.Unlock()
	return map[string]any{"handles": len(gaEntries), "next": gaNextID}
}

func gaHandleID(v any) (uint64, error) {
	id, ok := gaToID(v)
	if !ok {
		return 0, fmt.Errorf("TypeError: 期望句柄整数，实际 %T", v)
	}
	return id, nil
}

// gaResolveInput 把宿主传来的 $handle / $enum 标记变成 Go 值。convert 会先
// 调用它，因此类参数、类容器元素和枚举参数都走同一套解析。
func gaResolveInput(m map[string]any) (any, bool) {
	if raw, ok := m["$handle"]; ok {
		id, err := gaHandleID(raw)
		if err != nil {
			panic(convPanic{msg: err.Error()})
		}
		entry := gaAcquire(id)
		if entry == nil {
			panic(convPanic{msg: fmt.Sprintf("ReferenceError: 句柄 %d 已释放或不存在", id)})
		}
		value := entry.obj.gaValue()
		gaDone(entry)
		return value, true
	}
	if raw, ok := m["$enum"]; ok {
		fields, ok := raw.(map[string]any)
		if !ok {
			panic(convPanic{msg: "TypeError: $enum 标记不是对象"})
		}
		e := gaEnumValue{}
		if s, ok := fields["type"].(string); ok {
			e.Type = s
		}
		if s, ok := fields["member"].(string); ok {
			e.Member = s
		}
		if s, ok := fields["value"].(string); ok {
			e.Value = s
		}
		if e.Type == "" || e.Member == "" {
			panic(convPanic{msg: "TypeError: $enum 标记缺少 type/member"})
		}
		return e, true
	}
	return nil, false
}
`

const handleEncodePrefix = `
// gaEncodeValue 在通用反射编码前把跨桥实例和枚举变成标记；容器元素由
// encodeValue 递归走到这里，所以 list/map 里的对象也保持句柄身份。
func gaEncodeValue(v reflect.Value) (any, bool) {
	if !v.IsValid() {
		return nil, false
	}
	switch x := v.Interface().(type) {
`

const handleEncodeSuffix = `	default:
		_ = x
	}
	return nil, false
}
`

const handleNewPrefix = `
func gaNew(class string, args []any) (any, error) {
	switch class {
`

const handleOpsSource = `	}
	return nil, fmt.Errorf("%s: 未知类 %q", conversionType, class)
}

func gaCallMethod(raw any, method string, args []any) (any, error) {
	id, err := gaHandleID(raw)
	if err != nil {
		return nil, err
	}
	entry := gaAcquire(id)
	if entry == nil {
		return nil, fmt.Errorf("ReferenceError: 句柄 %d 已释放或不存在", id)
	}
	defer gaDone(entry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return entry.obj.gaMethod(method, args)
}

func gaGetField(raw any, field string) (any, error) {
	id, err := gaHandleID(raw)
	if err != nil {
		return nil, err
	}
	entry := gaAcquire(id)
	if entry == nil {
		return nil, fmt.Errorf("ReferenceError: 句柄 %d 已释放或不存在", id)
	}
	defer gaDone(entry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return entry.obj.gaGet(field)
}

func gaSetField(raw any, field string, value any) (any, error) {
	id, err := gaHandleID(raw)
	if err != nil {
		return nil, err
	}
	entry := gaAcquire(id)
	if entry == nil {
		return nil, fmt.Errorf("ReferenceError: 句柄 %d 已释放或不存在", id)
	}
	defer gaDone(entry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if err := entry.obj.gaSet(field, value); err != nil {
		return nil, err
	}
	return nil, nil
}
`

const handleRuntimeTail = `
func init() {
	bridgeResolve = gaResolveInput
	bridgeEncodeValue = gaEncodeValue
}
`

// cabiHandleCases 插进同步 call 分派的最前面。它们是保留函数名，用户函数
// 不能以 __ga_ 开头（bridge 在生成前会拒绝）。
const cabiHandleCases = `
	case "__ga_new":
		if len(args) < 1 {
			return nil, fmt.Errorf("%s: __ga_new 期望类名", conversionType)
		}
		class, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("%s: __ga_new 的类名不是字符串", conversionType)
		}
		return gaNew(class, args[1:])
	case "__ga_method":
		if len(args) < 2 {
			return nil, fmt.Errorf("%s: __ga_method 期望句柄和方法名", conversionType)
		}
		method, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("%s: __ga_method 的方法名不是字符串", conversionType)
		}
		return gaCallMethod(args[0], method, args[2:])
	case "__ga_get":
		if len(args) < 2 {
			return nil, fmt.Errorf("%s: __ga_get 期望句柄和字段名", conversionType)
		}
		field, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("%s: __ga_get 的字段名不是字符串", conversionType)
		}
		return gaGetField(args[0], field)
	case "__ga_set":
		if len(args) < 3 {
			return nil, fmt.Errorf("%s: __ga_set 期望句柄、字段名和值", conversionType)
		}
		field, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("%s: __ga_set 的字段名不是字符串", conversionType)
		}
		return gaSetField(args[0], field, args[2])
	case "__ga_retain":
		if len(args) < 1 {
			return nil, fmt.Errorf("%s: __ga_retain 期望句柄", conversionType)
		}
		id, err := gaHandleID(args[0])
		if err != nil {
			return nil, err
		}
		return gaRetain(id)
	case "__ga_release":
		if len(args) < 1 {
			return nil, fmt.Errorf("%s: __ga_release 期望句柄", conversionType)
		}
		id, err := gaHandleID(args[0])
		if err != nil {
			return nil, err
		}
		return gaRelease(id)
	case "__ga_info":
		if len(args) < 1 {
			return nil, fmt.Errorf("%s: __ga_info 期望句柄", conversionType)
		}
		id, err := gaHandleID(args[0])
		if err != nil {
			return nil, err
		}
		return gaInfo(id)
	case "__ga_stats":
		return gaStats(), nil
`

func handleEncodeSource(m model.Manifest) string {
	var b strings.Builder
	b.WriteString(handleEncodePrefix)
	for i := range m.Classes {
		class := m.Classes[i]
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		if class.Kind == "enum" {
			fmt.Fprintf(&b, "\tcase port.%s:\n\t\tif name, ok := ga%sName(x); ok {\n\t\t\treturn gaEnumMarker(%q, name, string(x)), true\n\t\t}\n",
				class.GoName, class.GoName, class.Name)
			continue
		}
		fmt.Fprintf(&b, "\tcase *port.%s:\n\t\tif x == nil {\n\t\t\treturn nil, true\n\t\t}\n\t\treturn gaRegister(&ga%sObject{x}), true\n",
			class.GoName, class.GoName)
	}
	b.WriteString(handleEncodeSuffix)
	return b.String()
}

func handleNewSource(m model.Manifest) string {
	var b strings.Builder
	b.WriteString(handleNewPrefix)
	for i := range m.Classes {
		class := m.Classes[i]
		if ok, _ := class.Bridgeable(); !ok {
			continue
		}
		if class.Kind == "enum" {
			fmt.Fprintf(&b, "\tcase %q:\n\t\treturn nil, fmt.Errorf(\"%%s: 枚举 %s 没有构造函数\", conversionType)\n", class.Name, class.Name)
			continue
		}
		fmt.Fprintf(&b, "\tcase %q:\n\t\treturn gaNew%s(args)\n", class.Name, class.GoName)
	}
	b.WriteString(handleOpsSource)
	return b.String()
}

func handleClassSource(class model.Class) string {
	var b strings.Builder
	if class.Kind == "enum" {
		b.WriteString("\nfunc ga" + class.GoName + "Name(v port." + class.GoName + ") (string, bool) {\n\tswitch v {\n")
		for _, member := range class.EnumMembers {
			fmt.Fprintf(&b, "\tcase port.%s%s:\n\t\treturn %q, true\n", class.GoName, model.GoName(member.Name), member.Name)
		}
		b.WriteString("\t}\n\treturn \"\", false\n}\n")
		return b.String()
	}
	obj := "ga" + class.GoName + "Object"
	fmt.Fprintf(&b, "\ntype %s struct{ v *port.%s }\n", obj, class.GoName)
	fmt.Fprintf(&b, "\nfunc (o *%s) gaClass() string { return %q }\n", obj, class.Name)
	fmt.Fprintf(&b, "func (o *%s) gaValue() any { return o.v }\n", obj)
	fmt.Fprintf(&b, "func (o *%s) gaIdentity() any { return o.v }\n", obj)
	fmt.Fprintf(&b, "\nfunc (o *%s) gaMethod(name string, args []any) (any, error) {\n\tswitch name {\n", obj)
	for i := range class.Methods {
		method := class.Methods[i]
		fmt.Fprintf(&b, "\tcase %q:\n", method.Name)
		fmt.Fprintf(&b, "\t\tif len(args) != %d {\n\t\t\treturn nil, fmt.Errorf(\"%%s: %s.%s 期望 %d 个参数，实际 %%d\", conversionType, len(args))\n\t\t}\n",
			len(method.Params), class.Name, method.Name, len(method.Params))
		var callArgs []string
		for j, p := range method.Params {
			callArgs = append(callArgs, fmt.Sprintf("as[%s](args[%d])", handleGoType(p.Type), j))
		}
		argList := strings.Join(callArgs, ", ")
		switch len(method.Results) {
		case 0:
			fmt.Fprintf(&b, "\t\treturn nil, o.v.%s(%s)\n", method.GoName, argList)
		case 1:
			fmt.Fprintf(&b, "\t\treturn o.v.%s(%s)\n", method.GoName, argList)
		default:
			var names []string
			for j := range method.Results {
				names = append(names, fmt.Sprintf("r%d", j))
			}
			fmt.Fprintf(&b, "\t\t%s, e := o.v.%s(%s)\n", strings.Join(names, ", "), method.GoName, argList)
			b.WriteString("\t\tif e != nil {\n\t\t\treturn nil, e\n\t\t}\n")
			fmt.Fprintf(&b, "\t\treturn []any{%s}, nil\n", strings.Join(names, ", "))
		}
	}
	b.WriteString("\t}\n\treturn nil, fmt.Errorf(\"%s: ")
	b.WriteString(class.Name)
	b.WriteString(" 没有方法 %q\", conversionType, name)\n}\n")
	fmt.Fprintf(&b, "\nfunc (o *%s) gaGet(name string) (any, error) {\n\tswitch name {\n", obj)
	for _, field := range class.Fields {
		fmt.Fprintf(&b, "\tcase %q:\n\t\treturn o.v.%s, nil\n", field.Name, field.GoName)
	}
	b.WriteString("\t}\n\treturn nil, fmt.Errorf(\"%s: ")
	b.WriteString(class.Name)
	b.WriteString(" 没有可读字段 %q\", conversionType, name)\n}\n")
	fmt.Fprintf(&b, "\nfunc (o *%s) gaSet(name string, value any) error {\n\tswitch name {\n", obj)
	for _, field := range class.Fields {
		if !field.Mutable {
			continue
		}
		fmt.Fprintf(&b, "\tcase %q:\n\t\to.v.%s = as[%s](value)\n\t\treturn nil\n", field.Name, field.GoName, handleGoType(field.Type))
	}
	b.WriteString("\t}\n\treturn fmt.Errorf(\"%s: ")
	b.WriteString(class.Name)
	b.WriteString(" 没有可写字段 %q\", conversionType, name)\n}\n")

	fmt.Fprintf(&b, "\nfunc gaNew%s(args []any) (any, error) {\n", class.GoName)
	fmt.Fprintf(&b, "\tif len(args) != %d {\n\t\treturn nil, fmt.Errorf(\"%%s: %s 构造函数期望 %d 个参数，实际 %%d\", conversionType, len(args))\n\t}\n",
		len(class.Constructor), class.Name, len(class.Constructor))
	if len(class.Constructor) == 0 {
		fmt.Fprintf(&b, "\tv := &port.%s{}\n", class.GoName)
	} else {
		var callArgs []string
		for j, p := range class.Constructor {
			callArgs = append(callArgs, fmt.Sprintf("as[%s](args[%d])", handleGoType(p.Type), j))
		}
		fmt.Fprintf(&b, "\tv, err := port.New%s(%s)\n", class.GoName, strings.Join(callArgs, ", "))
		b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	}
	fmt.Fprintf(&b, "\treturn gaRegister(&%s{v}), nil\n}\n", obj)
	return b.String()
}

// handleGoType renders a dialect type in the generated bridge package, where
// class and enum types live in the imported port package.
func handleGoType(t model.Type) string {
	switch t.Kind {
	case model.Named:
		return "*port." + t.Named
	case model.EnumRef:
		return "port." + t.Named
	case model.List:
		return "[]" + handleGoType(handleElem(t))
	case model.Map:
		return "map[" + handleGoType(handleKey(t)) + "]" + handleGoType(handleElem(t))
	case model.Optional:
		return "*" + handleGoType(handleElem(t))
	}
	return t.GoType()
}

func handleElem(t model.Type) model.Type {
	if t.Elem == nil {
		return model.Type{Kind: model.Any}
	}
	return *t.Elem
}

func handleKey(t model.Type) model.Type {
	if t.Key == nil {
		return model.Type{Kind: model.String}
	}
	return *t.Key
}
