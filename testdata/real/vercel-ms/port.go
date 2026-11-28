package index

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	second = 1000.0
	minute = second * 60
	hour   = minute * 60
	day    = hour * 24
	week   = day * 7
	year   = day * 365.25
	month  = year / 12
)

var parseRe = regexp.MustCompile(`(?i)^(-?\d*\.?\d+) *(milliseconds?|msecs?|ms|seconds?|secs?|s|minutes?|mins?|m|hours?|hrs?|h|days?|d|weeks?|w|months?|mo|years?|yrs?|y)?$`)

func Ms(value any, options *map[string]any) (any, error) {
	switch v := value.(type) {
	case string:
		n, err := Parse(v)
		if err != nil {
			return nil, err
		}
		return n, nil
	case float64:
		return Format(v, options)
	case int64:
		return Format(float64(v), options)
	case int:
		return Format(float64(v), options)
	}
	raw, _ := json.Marshal(value)
	return nil, fmt.Errorf("Error: Value provided to ms() must be a string or number. value=%s", raw)
}

func Parse(str string) (float64, error) {
	if utf16Len(str) == 0 || utf16Len(str) > 100 {
		raw, _ := json.Marshal(str)
		return 0, fmt.Errorf("Error: Value provided to ms.parse() must be a string with length between 1 and 99. value=%s", raw)
	}
	m := parseRe.FindStringSubmatch(str)
	if m == nil {
		return math.NaN(), nil
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return math.NaN(), nil
	}
	switch strings.ToLower(m[2]) {
	case "years", "year", "yrs", "yr", "y":
		return n * year, nil
	case "months", "month", "mo":
		return n * month, nil
	case "weeks", "week", "w":
		return n * week, nil
	case "days", "day", "d":
		return n * day, nil
	case "hours", "hour", "hrs", "hr", "h":
		return n * hour, nil
	case "minutes", "minute", "mins", "min", "m":
		return n * minute, nil
	case "seconds", "second", "secs", "sec", "s":
		return n * second, nil
	case "milliseconds", "millisecond", "msecs", "msec", "ms", "":
		return n, nil
	}
	return math.NaN(), nil
}

func ParseStrict(value any) (float64, error) {
	if s, ok := value.(string); ok {
		return Parse(s)
	}
	raw, _ := json.Marshal(value)
	return 0, fmt.Errorf("Error: Value provided to ms.parse() must be a string with length between 1 and 99. value=%s", raw)
}

func Format(ms float64, options *map[string]any) (string, error) {
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return "", fmt.Errorf("Error: Value provided to ms.format() must be of type number.")
	}
	long := false
	if options != nil {
		long = truthy((*options)["long"])
	}
	if long {
		return fmtLong(ms), nil
	}
	return fmtShort(ms), nil
}

func fmtShort(ms float64) string {
	a := math.Abs(ms)
	switch {
	case a >= year:
		return jsNumber(jsRound(ms/year)) + "y"
	case a >= month:
		return jsNumber(jsRound(ms/month)) + "mo"
	case a >= week:
		return jsNumber(jsRound(ms/week)) + "w"
	case a >= day:
		return jsNumber(jsRound(ms/day)) + "d"
	case a >= hour:
		return jsNumber(jsRound(ms/hour)) + "h"
	case a >= minute:
		return jsNumber(jsRound(ms/minute)) + "m"
	case a >= second:
		return jsNumber(jsRound(ms/second)) + "s"
	}
	return jsNumber(ms) + "ms"
}

func fmtLong(ms float64) string {
	a := math.Abs(ms)
	switch {
	case a >= year:
		return plural(ms, a, year, "year")
	case a >= month:
		return plural(ms, a, month, "month")
	case a >= week:
		return plural(ms, a, week, "week")
	case a >= day:
		return plural(ms, a, day, "day")
	case a >= hour:
		return plural(ms, a, hour, "hour")
	case a >= minute:
		return plural(ms, a, minute, "minute")
	case a >= second:
		return plural(ms, a, second, "second")
	}
	return jsNumber(ms) + " ms"
}

func plural(ms, a, n float64, name string) string {
	out := jsNumber(jsRound(ms/n)) + " " + name
	if a >= n*1.5 {
		out += "s"
	}
	return out
}

func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

func jsNumber(f float64) string {
	if f == 0 {
		return "0"
	}
	a := math.Abs(f)
	if a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	s = strings.Replace(s, "e-0", "e-", 1)
	s = strings.Replace(s, "e+0", "e+", 1)
	return s
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case int64:
		return x != 0
	case int:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }
