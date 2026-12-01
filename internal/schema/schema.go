// Package schema 用 checked-in JSON Schema 校验 golang-anything 的机器可读
// 输出（analyze、diff、gate 和 app 子命令）。schema 文件在 schemas/ 下，
// 由 go:embed 带进二进制；CI 和验收脚本运行这里的测试作为契约门禁。
package schema

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// BaseURL 是内嵌 schema 的资源地址前缀；schema 之间用完整 URL 互相引用。
const BaseURL = "https://golang-anything.local/schemas/"

// Names 是全部输出契约的名称，与 schemas/<name>.json 一一对应。
var Names = []string{
	"analyze",
	"diff",
	"gate",
	"app-record",
	"app-replay",
	"app-drift",
	"app-front-door",
	"app-wire",
	"app-lift",
	"app-shadow",
}

//go:embed schemas/*.json
var files embed.FS

var (
	once     sync.Once
	compiled map[string]*jsonschema.Schema
	loadErr  error
)

func load() {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	for _, name := range Names {
		raw, err := files.ReadFile("schemas/" + name + ".json")
		if err != nil {
			loadErr = fmt.Errorf("读取 %s schema：%w", name, err)
			return
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			loadErr = fmt.Errorf("解析 %s schema：%w", name, err)
			return
		}
		if err := compiler.AddResource(BaseURL+name+".json", doc); err != nil {
			loadErr = fmt.Errorf("注册 %s schema：%w", name, err)
			return
		}
	}
	compiled = make(map[string]*jsonschema.Schema, len(Names))
	for _, name := range Names {
		sch, err := compiler.Compile(BaseURL + name + ".json")
		if err != nil {
			loadErr = fmt.Errorf("编译 %s schema：%w", name, err)
			return
		}
		compiled[name] = sch
	}
}

// Schema 返回已编译的 schema；name 必须是 Names 中的一项。
func Schema(name string) (*jsonschema.Schema, error) {
	once.Do(load)
	if loadErr != nil {
		return nil, loadErr
	}
	sch, ok := compiled[name]
	if !ok {
		return nil, fmt.Errorf("未知 schema %q；可选 %v", name, Names)
	}
	return sch, nil
}

// Validate 校验一个 Go 值编码后的 JSON。它先 Marshal，保证校验的是真正
// 会写到 stdout 的形状，而不是 Go 结构体。
func Validate(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("编码 %s JSON：%w", name, err)
	}
	return ValidateJSON(name, b)
}

// ValidateJSON 校验一段 JSON 字节。
func ValidateJSON(name string, data []byte) error {
	sch, err := Schema(name)
	if err != nil {
		return err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("解析 %s JSON：%w", name, err)
	}
	if err := sch.Validate(doc); err != nil {
		return fmt.Errorf("%s JSON 不符合 checked-in schema：%w", name, err)
	}
	return nil
}

// Bytes 返回内嵌 schema 的原始字节，便于诊断和外部工具复核。
func Bytes(name string) ([]byte, error) {
	b, err := files.ReadFile("schemas/" + name + ".json")
	if err != nil {
		return nil, fmt.Errorf("读取 %s schema：%w", name, err)
	}
	return b, nil
}
