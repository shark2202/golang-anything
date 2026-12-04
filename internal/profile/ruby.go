package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// rubyTracer 通过 RUBYOPT 载入，在主线程上给每个 Ruby 方法调用计时，退出时写
// cProfile 形状的 JSON。TracePoint 会拖慢程序，但份额仍可比较。
const rubyTracer = `require "json"

module GolangAnythingProfile
  STATS = Hash.new { |h, k| h[k] = { calls: 0, self: 0.0, total: 0.0 } }
  STACK = []
  ACTIVE = Hash.new(0)
  MAIN = Thread.current
  TRACE = TracePoint.new(:call, :return) do |tp|
    next unless Thread.current == MAIN
    now = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    if tp.event == :call
      path = tp.path
      path = File.expand_path(path) unless path.start_with?("<")
      key = [path, tp.lineno, tp.method_id.to_s]
      ACTIVE[key] += 1
      STACK << [key, now, 0.0]
    elsif (frame = STACK.pop)
      key, start, child = frame
      elapsed = now - start
      ACTIVE[key] -= 1
      outer = ACTIVE[key].zero?
      s = STATS[key]
      s[:calls] += 1
      s[:self] += elapsed - child
      s[:total] += elapsed if outer
      if (parent = STACK.last)
        parent[2] += elapsed
      end
    end
  end
  TRACE.enable

  at_exit do
    TRACE.disable
    rows = STATS.map do |(file, line, name), s|
      { file: file, line: line, name: name, calls: s[:calls], self: s[:self] * 1000, total: s[:total] * 1000 }
    end
    out = ENV["GOLANG_ANYTHING_PROFILE_OUT"] || ENV["RUST_ANYTHING_PROFILE_OUT"]
    File.write(out, JSON.generate(rows)) if out
  end
end
`

type rubyEntry struct {
	File  string  `json:"file"`
	Line  int     `json:"line"`
	Name  string  `json:"name"`
	Calls int64   `json:"calls"`
	Self  float64 `json:"self"`
	Total float64 `json:"total"`
}

func runRuby(repo string, opts Options) (Result, error) {
	dir, err := os.MkdirTemp("", "golang-anything-profile-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	tracer := filepath.Join(dir, "profile_tracer.rb")
	if err := os.WriteFile(tracer, []byte(rubyTracer), 0o644); err != nil {
		return Result{}, err
	}
	outPath := filepath.Join(dir, "profile.json")
	rubyopt := strings.TrimSpace(os.Getenv("RUBYOPT") + " -r" + tracer)
	cmd := exec.Command(opts.Command[0], opts.Command[1:]...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(),
		"RUBYOPT="+rubyopt,
		"GOLANG_ANYTHING_PROFILE_OUT="+outPath,
		"CI=1",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = runTimeout(cmd, opts.Timeout)
	if _, statErr := os.Stat(outPath); statErr != nil {
		return Result{}, fmt.Errorf("Ruby tracer 没有写出 profile：%v\n%s", err, out.String())
	}
	b, err := os.ReadFile(outPath)
	if err != nil {
		return Result{}, err
	}
	var entries []rubyEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return Result{}, fmt.Errorf("解析 Ruby profile：%v", err)
	}
	root := repo
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	var hot []Hot
	for _, e := range entries {
		file := e.File
		if real, err := filepath.EvalSymlinks(file); err == nil {
			file = real
		}
		if rel, err := filepath.Rel(root, file); err == nil && !strings.HasPrefix(rel, "..") {
			file = filepath.ToSlash(rel)
		}
		hot = append(hot, Hot{Name: e.Name, File: file, Line: e.Line, Calls: e.Calls, SelfMS: e.Self, CumMS: e.Total})
	}
	sort.Slice(hot, func(i, j int) bool {
		if hot[i].CumMS != hot[j].CumMS {
			return hot[i].CumMS > hot[j].CumMS
		}
		return hot[i].Name < hot[j].Name
	})
	if len(hot) > 50 {
		hot = hot[:50]
	}
	return Result{
		Schema: "golang-anything/profile@1", Repo: repo, Tool: "ruby-tracer",
		Command: opts.Command, Exit: exitCode(err), Output: out.String(), Hot: hot,
		Notes: []string{"Ruby 的 TracePoint 只追踪主线程，并会拖慢程序；份额可比较，绝对时间不可比"},
	}, nil
}
