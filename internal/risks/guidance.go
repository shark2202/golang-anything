// Package risks 提供源语言风险在 Go 目标中的处理建议。
package risks

import (
	"fmt"
	"strings"

	"golang-anything/internal/model"
)

// Guidance 是一条风险在 Go 端口中的检查建议。风险标题由各源语言解析器
// 产生；未知标题按等级给出通用提示。
func Guidance(r model.Risk) string {
	title := r.Title
	switch {
	case strings.Contains(title, "动态代码"):
		return "eval、exec、new Function 和动态导入在 Go 中没有对应物；把这段留在源语言，或换成显式的注册表。"
	case strings.Contains(title, "动态类型"):
		return "动态类型检查（isinstance、getattr、instanceof）要改成静态类型或显式类型断言，并为失败路径写测试。"
	case strings.Contains(title, "正则"):
		return "Go 的 regexp 不支持环视、反向引用和 `y` 标志；改用 RE2 兼容写法或显式解析，并在非 ASCII 文本上测试。"
	case strings.Contains(title, "哈希迭代顺序"):
		return "Go 的 map 迭代顺序随机；输出顺序稳定时，先对键排序，或用切片保存插入顺序。"
	case strings.Contains(title, "整数宽度"):
		return "核对源语言的整数宽度与溢出语义；Go 的 int 宽度随平台变化，需要固定宽度时用 int32/int64。"
	case strings.Contains(title, "除法与取模"):
		return "负数的除法与取模在源语言和 Go 中可能不同；为边界值写用例。"
	case strings.Contains(title, "字符串偏移"), strings.Contains(title, "字符串切片"):
		return "源语言的字符串索引单位（UTF-16/字符）与 Go 的字节偏移不同；换算偏移并在非 ASCII 文本上测试。"
	case strings.Contains(title, "时钟"), strings.Contains(title, "随机"):
		return "时钟与随机数要能被固定；用注入的时钟/随机源，录制时固定值。"
	case strings.Contains(title, "异步"), strings.Contains(title, "Promise"):
		return "异步与 Promise 没有直接的 Go 对应物；改成同步代码、goroutine 加 channel，或留在源语言。"
	case strings.Contains(title, "生成器"):
		return "生成器要改写成返回切片、回调或 channel；注意惰性与提前退出的语义。"
	case strings.Contains(title, "类继承"):
		return "类继承改成组合与接口；方法集与动态派发要逐个核对。"
	case strings.Contains(title, "JSON"):
		return "JSON 往返要保持字段名、数字精度和空值语义；Go 的 encoding/json 默认转义与顺序不同。"
	case strings.Contains(title, "Intl"), strings.Contains(title, "区域"):
		return "区域感知的格式化与大小写折叠在 Go 标准库中不同；用 x/text 并写多语言用例。"
	case strings.Contains(title, "URL"), strings.Contains(title, "编码"):
		return "URL 与编码 API 的转义规则不同；用 net/url 并与原程序的输出逐字节比较。"
	case strings.Contains(title, "反射"), strings.Contains(title, "原型"):
		return "反射与原型链在 Go 中没有对应物；改成显式接口或代码生成。"
	case strings.Contains(title, "数字语义"):
		return "数字格式化、parseInt/parseFloat 与 toFixed 的舍入和边界要和源语言一致；用已录制的用例核对。"
	case strings.Contains(title, "大小写不敏感"):
		return "Go 的 strings.EqualFold 与源语言的折叠规则不同；非 ASCII 文本要单独覆盖。"
	case strings.Contains(title, "泛型"):
		return "泛型在桥接边界会擦除；把泛型实例化后逐个移植，或在 Go 侧用具体类型。"
	case strings.Contains(title, "并发"):
		return "并发原语的可见性与顺序保证不同；用 -race 运行并用同步原语保护共享状态。"
	case strings.Contains(title, "异常"):
		return "异常要改成 error 返回值；保留错误文本与失败路径的用例。"
	case strings.Contains(title, "已编译"):
		return "numba/Cython/JAX 编译过的代码已接近原生速度；先测量，再只移植 Python 包装层。"
	case strings.Contains(title, "数组参数"), strings.Contains(title, "numpy"):
		return "numpy 数组的 dtype、广播与视图语义要逐个核对；必要时留在源语言。"
	}
	switch r.Severity {
	case "high":
		return "高风险：先在录制用例中固定这项行为，再移植并逐例比较。"
	case "medium":
		return "中风险：为边界值与特殊输入写用例，移植后逐例比较。"
	default:
		return fmt.Sprintf("低风险：确认 %q 在 Go 端口中的行为一致。", title)
	}
}
