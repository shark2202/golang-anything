package crates

import "testing"

func TestFind(t *testing.T) {
	if m := Find("ts", "yaml"); m == nil || m.Crates != "gopkg.in/yaml.v3" || m.Fit != Partial {
		t.Fatalf("yaml = %+v", m)
	}
	if m := Find("ts", "left-pad-but-new"); m != nil {
		t.Fatalf("unknown = %+v", m)
	}
	if m := Find("python", "requests"); m == nil || m.Crates != "net/http" {
		t.Fatalf("requests = %+v", m)
	}
	if m := Find("java", "org.slf4j.Logger"); m == nil || m.Crates != "log/slog" {
		t.Fatalf("slf4j = %+v", m)
	}
	if m := Find("ruby", "sinatra"); m != nil {
		t.Fatalf("ruby has no Go table: %+v", m)
	}
	for name, crates := range map[string]string{
		"Newtonsoft.Json":              "encoding/json",
		"Serilog":                      "log/slog",
		"Dapper":                       "database/sql",
		"StackExchange.Redis":          "github.com/redis/go-redis/v9",
		"Microsoft.Extensions.Logging": "log/slog",
	} {
		if m := Find("csharp", name); m == nil || m.Crates != crates {
			t.Fatalf("csharp %s = %+v, want %s", name, m, crates)
		}
	}
}

func TestLongestPrefix(t *testing.T) {
	if p, ok := LongestPrefix("ts", "@babel/core"); !ok || p != "@babel/" {
		t.Fatalf("@babel = %q %v", p, ok)
	}
	// 以 `.` 结尾的前缀是整个命名空间，不作为单个模块返回。
	if p, ok := LongestPrefix("java", "androidx.core.widget.TextView"); ok || p != "" {
		t.Fatalf("androidx = %q %v", p, ok)
	}
	if _, ok := LongestPrefix("ts", "lodash"); ok {
		t.Fatal("lodash has no prefix")
	}
}
