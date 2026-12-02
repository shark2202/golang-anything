package gotarget

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// pyClassRuntime is shared by every generated Python wrapper that has
// classes. It speaks the __ga_* handle protocol through the same GoCall
// transport as functions, so c-shared and package install need no extra
// exports.
const pyClassRuntime = `
_ga_proxies = weakref.WeakValueDictionary()
_ga_classes = {}
_ga_enums = {}


def _ga_call_raw(fn, args):
    return _drive(_segment(_lib.GoCall(fn.encode("utf-8"), _snapshot(args)), fn)).get("ok")


def _ga_create(cls, args):
    marker = _ga_call_raw("__ga_new", [cls] + list(args))
    if not isinstance(marker, dict) or "$handle" not in marker:
        raise RuntimeError("回桥没有返回 $handle")
    return marker["$handle"], marker.get("$class", cls)


def _ga_wrap(marker):
    if not isinstance(marker, dict) or "$handle" not in marker:
        raise RuntimeError("回桥没有返回 $handle")
    handle = marker["$handle"]
    cls_name = marker.get("$class")
    key = (cls_name, handle)
    existing = _ga_proxies.get(key)
    if existing is not None:
        return existing
    cls = _ga_classes.get(cls_name)
    if cls is None:
        raise RuntimeError("未知回桥类 %r" % (cls_name,))
    return cls._ga_from(handle)


def _ga_method(handle, name, args):
    return _call("__ga_method", [handle, name] + list(args))


def _ga_get(handle, name):
    return _call("__ga_get", [handle, name])


def _ga_set(handle, name, value):
    return _call("__ga_set", [handle, name, value])


def _ga_release(handle):
    try:
        _call("__ga_release", [handle])
    except Exception:
        pass


def _ga_stats():
    return _call("__ga_stats", [])


def _ga_info(handle):
    return _call("__ga_info", [handle])


def _ga_enum(marker):
    if not isinstance(marker, dict):
        return marker
    cls = _ga_enums.get(marker.get("type"))
    value = marker.get("value", marker.get("member"))
    if cls is None:
        return value
    try:
        return cls(value)
    except ValueError:
        member = marker.get("member")
        if member in cls.__members__:
            return cls[member]
        return value
`

func pythonClassSource(class model.Class) string {
	var b strings.Builder
	if class.Kind == "enum" {
		fmt.Fprintf(&b, "\n\nclass %s(_enum.Enum):\n", class.Name)
		for _, member := range class.EnumMembers {
			fmt.Fprintf(&b, "    %s = %s\n", member.Name, pyQuote(member.Value))
		}
		fmt.Fprintf(&b, "_ga_enums[%s] = %s\n", pyQuote(class.Name), class.Name)
		return b.String()
	}
	fmt.Fprintf(&b, "\n\nclass %s:\n", class.Name)
	b.WriteString("    __slots__ = (\"_ga_handle\", \"_ga_class\", \"_ga_closed\", \"__weakref__\")\n")
	fmt.Fprintf(&b, "\n    def __init__(%s):\n", pythonParams(class.Constructor, true))
	fmt.Fprintf(&b, "        self._ga_handle, self._ga_class = _ga_create(%s, [%s])\n", pyQuote(class.Name), pythonArgs(class.Constructor))
	b.WriteString("        self._ga_closed = False\n")
	b.WriteString("        _ga_proxies[(self._ga_class, self._ga_handle)] = self\n")
	b.WriteString("\n    @classmethod\n    def _ga_from(cls, handle):\n")
	b.WriteString("        obj = cls.__new__(cls)\n        obj._ga_handle = handle\n        obj._ga_class = cls.__name__\n        obj._ga_closed = False\n")
	b.WriteString("        _ga_proxies[(obj._ga_class, handle)] = obj\n        return obj\n")
	b.WriteString("\n    def close(self):\n")
	b.WriteString("        if not getattr(self, \"_ga_closed\", True):\n            self._ga_closed = True\n            _ga_release(self._ga_handle)\n")
	b.WriteString("\n    def __del__(self):\n        try:\n            self.close()\n        except Exception:\n            pass\n")
	b.WriteString("\n    def __enter__(self):\n        return self\n")
	b.WriteString("\n    def __exit__(self, *exc):\n        self.close()\n        return False\n")
	for _, field := range class.Fields {
		fmt.Fprintf(&b, "\n    @property\n    def %s(self):\n        return _ga_get(self._ga_handle, %s)\n", field.Name, pyQuote(field.Name))
		if field.Mutable {
			fmt.Fprintf(&b, "\n    @%s.setter\n    def %s(self, value):\n        _ga_set(self._ga_handle, %s, value)\n", field.Name, field.Name, pyQuote(field.Name))
		}
	}
	for _, method := range class.Methods {
		fmt.Fprintf(&b, "\n    def %s(%s):\n", method.Name, pythonParams(method.Params, false))
		fmt.Fprintf(&b, "        return _ga_method(self._ga_handle, %s, [%s])\n", pyQuote(method.Name), pythonArgs(method.Params))
	}
	fmt.Fprintf(&b, "\n_ga_classes[%s] = %s\n", pyQuote(class.Name), class.Name)
	return b.String()
}

func pythonClassFallback(m model.Manifest) string {
	var kept []string
	for _, class := range m.Classes {
		if ok, _ := class.Bridgeable(); !ok {
			kept = append(kept, class.Name)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n_GA_KEPT_CLASSES = %s\n", pyStringList(kept))
	b.WriteString("\n\ndef __getattr__(name):\n")
	b.WriteString("    if name in _GA_KEPT_CLASSES:\n")
	b.WriteString("        return getattr(_original(), name)\n")
	b.WriteString("    raise AttributeError(name)\n")
	return b.String()
}

// pythonParams renders a Python parameter list, skipping `self` for methods.
func pythonParams(params []model.Param, isConstructor bool) string {
	var out []string
	if isConstructor {
		out = append(out, "self")
	} else {
		out = append(out, "self")
	}
	for _, p := range params {
		name := p.Name
		if name == "" {
			name = "arg"
		}
		if p.HasDefault {
			def := p.Default
			if def == "" {
				def = "None"
			}
			out = append(out, name+"="+def)
		} else {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

func pythonArgs(params []model.Param) string {
	var out []string
	for _, p := range params {
		name := p.Name
		if name == "" {
			name = "arg"
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}
