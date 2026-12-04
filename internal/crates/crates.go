// Package crates 把源语言导入的库映射到 Go 标准库或模块。
//
// 表刻意保持小且有主见：它给出移植时应当先尝试的目标。表里没有的库报告为
// unknown，绝不猜测。
package crates

import "strings"

// Fit 表示 Go 目标对源库的覆盖程度。
type Fit string

const (
	// Good：标准库或成熟模块做同样的事。
	Good Fit = "good"
	// Partial：覆盖常见用法，其余行为需要核对或额外工作。
	Partial Fit = "partial"
	// None：没有 Go 对应物，留在源语言或通过边界调用。
	None Fit = "none"
)

// CrateMatch 是源库对应的 Go 目标。
type CrateMatch struct {
	Crates string
	Fit    Fit
	Note   string
	// Row 是表里匹配的行；同一行的两个名字是同一个库的两种拼写。
	Row int
}

type entry struct {
	names    []string
	prefixes []string
	crates   string
	fit      Fit
	note     string
}

var table = map[string][]entry{
	"ts": {
		{names: []string{"yaml", "js-yaml"}, crates: "gopkg.in/yaml.v3", fit: Partial,
			note: "解析已覆盖；没有保留注释与排版的 YAML 重写库。"},
		{names: []string{"json5"}, crates: "github.com/titanous/json5", fit: Partial,
			note: "JSON5 解析可用；写入要自行实现。"},
		{names: []string{"express", "koa", "fastify"}, crates: "net/http", fit: Partial,
			note: "路由与中间件需要自己组合；没有同名的框架。"},
		{names: []string{"axios", "node-fetch", "undici", "got"}, crates: "net/http", fit: Partial,
			note: "HTTP 客户端在标准库；重试与拦截器要自己实现。"},
		{names: []string{"lodash", "underscore"}, crates: "slices, maps, strings", fit: Partial,
			note: "常见集合操作在标准库；链式调用与边缘行为需改写。"},
		{names: []string{"dayjs", "moment", "date-fns"}, crates: "time", fit: Partial,
			note: "日期计算在标准库；格式化布局字符串不同。"},
		{names: []string{"uuid", "nanoid"}, crates: "github.com/google/uuid", fit: Good,
			note: "UUID 生成与解析一致。"},
		{names: []string{"dotenv"}, crates: "os.Getenv", fit: Partial,
			note: "环境变量读取在标准库；.env 文件解析需自行实现。"},
		{names: []string{"commander", "yargs", "minimist"}, crates: "flag", fit: Partial,
			note: "标准库 flag；子命令与短选项组合需自己组织。"},
		{names: []string{"pg", "postgres"}, crates: "database/sql + github.com/jackc/pgx/v5/stdlib", fit: Partial,
			note: "SQL 驱动接入 database/sql；方言与类型映射要核对。"},
		{names: []string{"mysql", "mysql2"}, crates: "database/sql + github.com/go-sql-driver/mysql", fit: Partial,
			note: "驱动接入 database/sql；MySQL 方言保持一致。"},
		{names: []string{"redis", "ioredis"}, crates: "github.com/redis/go-redis/v9", fit: Good,
			note: "客户端 API 不同，命令集一致。"},
		{names: []string{"ws", "socket.io"}, crates: "github.com/coder/websocket", fit: Partial,
			note: "WebSocket 可用；socket.io 的协议没有直接对应。"},
		{names: []string{"zod", "valibot", "yup", "superstruct"}, crates: "", fit: None,
			note: "没有等价的 schema 校验库；用类型加手写校验。"},
		{names: []string{"react", "react-dom", "vue", "svelte", "preact"}, crates: "", fit: None,
			note: "UI 框架没有 Go 对应物；这部分留在前端。"},
		{names: []string{"jest", "vitest", "mocha", "ava"}, crates: "testing", fit: Partial,
			note: "测试在标准库；mock 与快照断言要重写。"},
		{prefixes: []string{"@babel/", "oxc-parser", "acorn", "espree"}, crates: "", fit: None,
			note: "JS/TS 解析器是移植工具本身的工作，不在 Go 端口里重现。"},
	},
	"python": {
		{names: []string{"requests", "httpx", "urllib3"}, crates: "net/http", fit: Partial,
			note: "HTTP 客户端在标准库；会话、重试与钩子要自己实现。"},
		{names: []string{"flask", "fastapi", "django", "starlette"}, crates: "net/http", fit: Partial,
			note: "路由与中间件需要自己组合；没有同名框架。"},
		{names: []string{"pyyaml", "yaml", "ruamel.yaml"}, crates: "gopkg.in/yaml.v3", fit: Partial,
			note: "解析已覆盖；保留注释的往返重写没有对应。"},
		{names: []string{"numpy"}, crates: "gonum.org/v1/gonum", fit: Partial,
			note: "常见线性代数已覆盖；广播与 dtype 语义不同。"},
		{names: []string{"pandas", "polars"}, crates: "", fit: None,
			note: "没有等价的 DataFrame 库；需要重写数据处理。"},
		{names: []string{"pillow", "PIL"}, crates: "image + golang.org/x/image", fit: Partial,
			note: "常见格式已覆盖；滤镜与色彩空间要核对。"},
		{names: []string{"sqlalchemy"}, crates: "database/sql", fit: Partial,
			note: "SQL 在标准库；ORM 与关系映射要重写。"},
		{names: []string{"pydantic"}, crates: "encoding/json", fit: Partial,
			note: "JSON 编解码在标准库；模式校验要手写。"},
		{names: []string{"pytest", "unittest"}, crates: "testing", fit: Partial,
			note: "测试在标准库；fixture 与参数化要重写。"},
		{names: []string{"click", "typer", "argparse"}, crates: "flag", fit: Partial,
			note: "标准库 flag；子命令 Nest 要自己组织。"},
		{names: []string{"pycryptodome", "cryptography"}, crates: "crypto + golang.org/x/crypto", fit: Partial,
			note: "标准库覆盖常见算法；协议层要核对。"},
		{names: []string{"psycopg2", "psycopg"}, crates: "database/sql + github.com/jackc/pgx/v5/stdlib", fit: Partial,
			note: "驱动接入 database/sql。"},
		{names: []string{"redis"}, crates: "github.com/redis/go-redis/v9", fit: Good,
			note: "命令集一致，客户端 API 不同。"},
		{names: []string{"jinja2"}, crates: "text/template", fit: Partial,
			note: "模板语法完全不同，需要改写。"},
		{names: []string{"matplotlib"}, crates: "gonum.org/v1/plot", fit: Partial,
			note: "基础绘图可用；样式与交互不同。"},
	},
	"java": {
		{names: []string{"org.slf4j.Logger", "org.slf4j.LoggerFactory"}, prefixes: []string{"org.slf4j"},
			crates: "log/slog", fit: Partial,
			note: "结构化日志在标准库；绑定与格式不同。"},
		{names: []string{"com.google.gson", "org.json", "com.fasterxml.jackson"}, prefixes: []string{"com.google.gson", "com.fasterxml.jackson"},
			crates: "encoding/json", fit: Partial,
			note: "JSON 在标准库；注解驱动的映射要重写。"},
		{names: []string{"java.net.http", "okhttp3", "org.apache.http"}, prefixes: []string{"okhttp3", "org.apache.http"},
			crates: "net/http", fit: Partial,
			note: "HTTP 客户端在标准库；拦截器与重试要自己实现。"},
		{names: []string{"org.junit", "junit"}, prefixes: []string{"org.junit", "junit"},
			crates: "testing", fit: Partial,
			note: "测试在标准库；参数化与断言要重写。"},
		{names: []string{"java.util", "java.lang", "java.time"}, crates: "标准库", fit: Partial,
			note: "集合、字符串、时间在标准库；API 名称与语义不同。"},
		{names: []string{"org.apache.commons.lang3"}, prefixes: []string{"org.apache.commons"},
			crates: "strings, slices", fit: Partial,
			note: "常见字符串工具在标准库。"},
		{names: []string{"java.sql", "org.hibernate"}, crates: "database/sql", fit: Partial,
			note: "SQL 在标准库；ORM 与实体映射要重写。"},
		{prefixes: []string{"androidx.", "android."}, crates: "", fit: None,
			note: "Android API 没有 Go 对应物；这部分留在原工程。"},
	},
	"swift": {
		{names: []string{"Foundation"}, prefixes: []string{"Foundation"},
			crates: "标准库", fit: Partial,
			note: "字符串、集合与日期在标准库；Foundation 的日期/URL 格式化要重写。"},
		{names: []string{"Alamofire"}, prefixes: []string{"Alamofire"},
			crates: "net/http", fit: Partial,
			note: "HTTP 客户端在标准库；重试与拦截要自己组合。"},
		{names: []string{"SwiftNIO", "NIO"}, prefixes: []string{"NIO"},
			crates: "net", fit: Partial,
			note: "网络在标准库；事件循环模型没有直接对应物。"},
		{names: []string{"XCTest", "Testing"}, prefixes: []string{"XCTest"},
			crates: "testing", fit: Partial,
			note: "测试在标准库；XCTest 断言要重写。"},
		{names: []string{"Collections"}, prefixes: []string{"Collections"},
			crates: "slices, maps", fit: Partial,
			note: "常见集合操作在标准库。"},
	},
	"csharp": {
		{names: []string{"Newtonsoft.Json", "System.Text.Json", "Json.NET"}, prefixes: []string{"Newtonsoft.Json"},
			crates: "encoding/json", fit: Partial,
			note: "JSON 在标准库；特性驱动的映射、日期与数字的默认格式要重写。"},
		{names: []string{"Serilog", "NLog", "Microsoft.Extensions.Logging"}, prefixes: []string{"Serilog", "NLog", "Microsoft.Extensions.Logging"},
			crates: "log/slog", fit: Partial,
			note: "结构化日志在标准库；sink 与 enricher 要换成 handler。"},
		{names: []string{"System.Linq"}, prefixes: []string{"System.Linq"},
			crates: "slices, maps", fit: Partial,
			note: "常见集合操作在标准库；惰性查询的求值时机要改写。"},
		{names: []string{"System.Net.Http", "RestSharp", "Refit", "Flurl"}, prefixes: []string{"System.Net.Http", "RestSharp", "Refit", "Flurl"},
			crates: "net/http", fit: Partial,
			note: "HTTP 客户端在标准库；重试、拦截与反序列化要自己组合。"},
		{names: []string{"Dapper", "Microsoft.EntityFrameworkCore", "EntityFramework"}, prefixes: []string{"Dapper", "Microsoft.EntityFrameworkCore", "EntityFramework"},
			crates: "database/sql", fit: Partial,
			note: "SQL 在标准库；ORM 的跟踪与迁移没有直接对应物。"},
		{names: []string{"StackExchange.Redis"}, prefixes: []string{"StackExchange.Redis"},
			crates: "github.com/redis/go-redis/v9", fit: Good,
			note: "客户端 API 不同，Redis 命令集一致。"},
		{names: []string{"YamlDotNet"}, prefixes: []string{"YamlDotNet"},
			crates: "gopkg.in/yaml.v3", fit: Partial,
			note: "解析可用；注释与排版不保留。"},
		{names: []string{"CsvHelper"}, prefixes: []string{"CsvHelper"},
			crates: "encoding/csv", fit: Partial,
			note: "CSV 在标准库；列映射与类型转换要手写。"},
		{names: []string{"xunit", "NUnit", "MSTest.TestFramework"}, prefixes: []string{"xunit", "NUnit", "MSTest."},
			crates: "testing", fit: Partial,
			note: "测试在标准库；Theory、fixture 与断言要重写。"},
		{names: []string{"AutoMapper"}, crates: "", fit: None,
			note: "没有等价的运行时映射；用显式转换函数。"},
		{names: []string{"MediatR", "Microsoft.Extensions.DependencyInjection"}, prefixes: []string{"MediatR", "Microsoft.Extensions.DependencyInjection"},
			crates: "", fit: None,
			note: "DI 容器与 mediator 没有 Go 对应物；用构造函数参数和显式接口。"},
		{names: []string{"Polly"}, prefixes: []string{"Polly"},
			crates: "", fit: Partial,
			note: "重试与断路器要自己实现或用成熟库组合。"},
		{prefixes: []string{"System", "Microsoft.Win32", "Microsoft.VisualBasic"},
			crates: "标准库", fit: Partial,
			note: "System 命名空间多数有标准库对应物；API 名称与语义不同。"},
		{prefixes: []string{"Microsoft.AspNetCore", "Microsoft.Extensions", "Microsoft.EntityFrameworkCore"},
			crates: "net/http", fit: Partial,
			note: "Web 框架按中间件与路由的组合重写。"},
	},
}

// Find 返回 lang 表中第一个名字等于 name 或以 name 为前缀的项。
func Find(lang, name string) *CrateMatch {
	for row, e := range table[lang] {
		matched := false
		for _, n := range e.names {
			if n == name {
				matched = true
				break
			}
		}
		if !matched {
			for _, p := range e.prefixes {
				if strings.HasPrefix(name, p) {
					matched = true
					break
				}
			}
		}
		if matched {
			return &CrateMatch{Crates: e.crates, Fit: e.fit, Note: e.note, Row: row}
		}
	}
	return nil
}

// LongestPrefix 是 lang 表中 name 的最长非命名空间前缀。以 `.` 结尾的前缀
// 覆盖整个命名空间，不作为单个模块返回。
func LongestPrefix(lang, name string) (string, bool) {
	best := ""
	for _, e := range table[lang] {
		for _, p := range e.prefixes {
			if strings.HasSuffix(p, ".") || !strings.HasPrefix(name, p) {
				continue
			}
			if len(p) > len(best) {
				best = p
			}
		}
	}
	return best, best != ""
}
