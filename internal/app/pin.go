package app

import (
	"errors"
	"fmt"
	"strings"

	"golang-anything/internal/pin"
)

// PinConfig 是 app record --pin-clock 的值。录制和回放都通过环境变量把它交给
// Python 的 sitecustomize 钩子，Go 构建也可以读取同样的变量。
type PinConfig = pin.Config

// DefaultPin 是固定的 2023-11-14T22:13:20Z 与种子 1。
func DefaultPin() *PinConfig {
	return pin.Default()
}

func clonePin(cfg *PinConfig) *PinConfig {
	return pin.Clone(cfg)
}

// resolvePin 合并命令行与已保存配置，并在不支持的模式上明确报错。
func resolvePin(existing *Config, opts RecordOptions, run []string, httpMode bool) (*PinConfig, error) {
	if opts.PinClock && opts.NoPinClock {
		return nil, errors.New("--pin-clock 与 --no-pin-clock 不能同时使用")
	}
	if opts.NoPinClock {
		return nil, nil
	}
	var saved *PinConfig
	if existing != nil {
		saved = existing.Pin
	}
	supported := isPythonRun(run) || isNodeRun(run)
	if !opts.PinClock {
		if saved == nil {
			return nil, nil
		}
		// 已保存的固定时钟继续生效，但换了录制方式时必须说清楚，而不是静默忽略。
		if httpMode {
			return nil, errors.New("已保存 --pin-clock 只支持 Python 或 Node/JS/TS CLI 录制；HTTP 录制请加 --no-pin-clock")
		}
		if !supported {
			return nil, errors.New("已保存 --pin-clock 只支持 Python 或 Node/JS/TS CLI 录制；当前命令不是 Python 或 Node，请加 --no-pin-clock")
		}
		return clonePin(saved), nil
	}
	if httpMode {
		return nil, errors.New("--pin-clock 目前只支持 Python 或 Node/JS/TS CLI 录制，不支持 --http")
	}
	if !supported {
		return nil, fmt.Errorf("--pin-clock 目前只支持 Python 或 Node/JS/TS 录制：命令需以 python/python3、node/nodejs 启动，或运行 .py/.js/.ts 脚本，实际为 %q", strings.Join(run, " "))
	}
	if saved != nil {
		return clonePin(saved), nil
	}
	return DefaultPin(), nil
}

// preparePin 把 Python 和 Node 的钩子写到临时目录；返回 PYTHONPATH 与
// NODE_OPTIONS 共用的目录。
func preparePin(cfg *PinConfig) (string, func(), error) {
	return pin.Prepare(cfg)
}

// applyPinEnv 把固定时钟/种子写入命令环境；同时前置 Python 的
// PYTHONPATH 与 Node 的 NODE_OPTIONS，命令是哪一种语言都能读到。
func applyPinEnv(env []string, cfg *PinConfig, dir string) []string {
	env = pin.ApplyEnv(env, cfg, dir)
	return pin.ApplyNodeEnv(env, cfg, dir)
}
