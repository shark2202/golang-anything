package relevance

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Fuse.js relevance: Bitap search and string-list scoring. Translated from the
// official Rust reference port; Fuse.js is Copyright Kiro Risk, Apache-2.0.

const maxBits = 32

type options struct {
	isCaseSensitive    bool
	ignoreDiacritics   bool
	ignoreLocation     bool
	findAllMatches     bool
	ignoreFieldNorm    bool
	threshold          float64
	location           float64
	distance           float64
	minMatchCharLength float64
	fieldNormWeight    float64
}

func defaultOptions() options {
	return options{
		threshold:          0.6,
		location:           0,
		distance:           100,
		minMatchCharLength: 1,
		fieldNormWeight:    1,
	}
}

func typeError(format string, args ...any) error {
	return fmt.Errorf("TypeError: "+format, args...)
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	}
	return 0, false
}

func parseOptions(v map[string]any) (options, error) {
	o := defaultOptions()
	if v == nil {
		return o, typeError("options must be an object")
	}
	for key, value := range v {
		switch key {
		case "isCaseSensitive":
			b, ok := value.(bool)
			if !ok {
				return o, typeError("%s must be a boolean", key)
			}
			o.isCaseSensitive = b
		case "ignoreDiacritics":
			b, ok := value.(bool)
			if !ok {
				return o, typeError("%s must be a boolean", key)
			}
			o.ignoreDiacritics = b
		case "ignoreLocation":
			b, ok := value.(bool)
			if !ok {
				return o, typeError("%s must be a boolean", key)
			}
			o.ignoreLocation = b
		case "findAllMatches":
			b, ok := value.(bool)
			if !ok {
				return o, typeError("%s must be a boolean", key)
			}
			o.findAllMatches = b
		case "ignoreFieldNorm":
			b, ok := value.(bool)
			if !ok {
				return o, typeError("%s must be a boolean", key)
			}
			o.ignoreFieldNorm = b
		case "threshold", "location", "distance", "minMatchCharLength", "fieldNormWeight":
			n, ok := number(value)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
				return o, typeError("%s must be a finite number", key)
			}
			if key == "location" && math.Trunc(n) != n {
				return o, typeError("location must be an integer")
			}
			switch key {
			case "threshold":
				o.threshold = n
			case "location":
				o.location = n
			case "distance":
				o.distance = n
			case "minMatchCharLength":
				o.minMatchCharLength = n
			case "fieldNormWeight":
				o.fieldNormWeight = n
			}
		default:
			return o, typeError("unsupported option %s", key)
		}
	}
	return o, nil
}

// JS String.prototype.trim whitespace.
func isBlank(text string) bool {
	for _, c := range text {
		switch {
		case c >= 0x9 && c <= 0xD, c == ' ', c == 0xA0, c == 0x1680,
			c >= 0x2000 && c <= 0x200A, c == 0x2028, c == 0x2029,
			c == 0x202F, c == 0x205F, c == 0x3000, c == 0xFEFF:
			continue
		}
		return false
	}
	return true
}

func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

func fieldNorm(tokens int, weight float64) float64 {
	return jsRound(1000/math.Pow(float64(tokens), 0.5*weight)) / 1000
}

func tokenCount(units []uint16) int {
	tokens := 0
	inWord := false
	for _, c := range units {
		if (c >= 9 && c <= 13) || c == 32 || c == 160 {
			inWord = false
		} else if !inWord {
			tokens++
			inWord = true
		}
	}
	if tokens < 1 {
		return 1
	}
	return tokens
}

func decompose(r rune, out *[]rune) {
	if r >= 0xAC00 && r <= 0xD7A3 {
		const (
			sBase  = 0xAC00
			lBase  = 0x1100
			vBase  = 0x1161
			tBase  = 0x11A7
			tCount = 28
			nCount = 588
		)
		index := int(r - sBase)
		l := rune(lBase + index/nCount)
		v := rune(vBase + (index%nCount)/tCount)
		t := rune(tBase + index%tCount)
		*out = append(*out, l, v)
		if t != tBase {
			*out = append(*out, t)
		}
		return
	}
	if d, ok := nfdTable[r]; ok {
		for _, x := range d {
			decompose(x, out)
		}
		return
	}
	*out = append(*out, r)
}

func stripDiacritics(s string) string {
	var out []rune
	for _, r := range s {
		var d []rune
		decompose(r, &d)
		for _, x := range d {
			if isCombining(x) {
				continue
			}
			switch x {
			case 'ł':
				out = append(out, 'l')
			case 'Ł':
				out = append(out, 'L')
			case 'đ':
				out = append(out, 'd')
			case 'Đ':
				out = append(out, 'D')
			case 'ø':
				out = append(out, 'o')
			case 'Ø':
				out = append(out, 'O')
			case 'ħ':
				out = append(out, 'h')
			case 'Ħ':
				out = append(out, 'H')
			case 'ŧ':
				out = append(out, 't')
			case 'Ŧ':
				out = append(out, 'T')
			case 'ı':
				out = append(out, 'i')
			case 'ß':
				out = append(out, 's', 's')
			default:
				out = append(out, x)
			}
		}
	}
	return string(out)
}

func jsLower(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == 0x0130 { // İ: JavaScript/Rust full lowercase is i + combining dot
			b.WriteString("i\u0307")
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func prepare(s string, o options) []uint16 {
	if !o.isCaseSensitive {
		s = jsLower(s)
	}
	if o.ignoreDiacritics {
		s = stripDiacritics(s)
	}
	return utf16.Encode([]rune(s))
}

type chunk struct {
	pattern    []uint16
	alphabet   map[uint16]int32
	ascii      [128]int32
	startIndex int
}

func newChunk(pattern []uint16, start int) chunk {
	length := len(pattern)
	alphabet := map[uint16]int32{}
	for i, c := range pattern {
		alphabet[c] |= int32(1) << uint(length-i-1)
	}
	var ascii [128]int32
	for c, m := range alphabet {
		if c < 128 {
			ascii[c] = m
		}
	}
	return chunk{pattern: pattern, alphabet: alphabet, ascii: ascii, startIndex: start}
}

func (c chunk) charMatch(r uint16) int32 {
	if r < 128 {
		return c.ascii[r]
	}
	return c.alphabet[r]
}

type searcher struct {
	options options
	pattern []uint16
	chunks  []chunk
}

func newSearcher(pattern string, o options) searcher {
	patternUnits := prepare(pattern, o)
	var chunks []chunk
	length := len(patternUnits)
	if length > maxBits {
		remainder := length % maxBits
		end := length - remainder
		for i := 0; i < end; i += maxBits {
			chunks = append(chunks, newChunk(patternUnits[i:i+maxBits], i))
		}
		if remainder > 0 {
			start := length - maxBits
			chunks = append(chunks, newChunk(patternUnits[start:], start))
		}
	} else if length > 0 {
		chunks = append(chunks, newChunk(patternUnits, 0))
	}
	return searcher{options: o, pattern: patternUnits, chunks: chunks}
}

func (s searcher) searchIn(text []uint16) (bool, float64) {
	if equalUnits(s.pattern, text) {
		if float64(len(text)) < s.options.minMatchCharLength {
			return false, 1.0
		}
		return true, 0.0
	}
	total := 0.0
	any := false
	for _, c := range s.chunks {
		matched, score := bitap(text, c, s.options)
		any = any || matched
		total += score
	}
	if any && len(s.chunks) > 0 {
		return true, total / float64(len(s.chunks))
	}
	return false, 1.0
}

func equalUnits(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func indexOf(text, pattern []uint16, from int) (int, bool) {
	if from > len(text) || len(pattern) > len(text)-from {
		return 0, false
	}
	for i := from; i+len(pattern) <= len(text); i++ {
		ok := true
		for j := range pattern {
			if text[i+j] != pattern[j] {
				ok = false
				break
			}
		}
		if ok {
			return i, true
		}
	}
	return 0, false
}

func bitap(text []uint16, c chunk, o options) (bool, float64) {
	patternLen := int64(len(c.pattern))
	textLen := int64(len(text))
	location := o.location + float64(c.startIndex)
	expected := int64(math.Max(0, math.Min(location, float64(textLen))))
	threshold := o.threshold
	calc := func(errors, current int64) float64 {
		accuracy := float64(errors) / float64(patternLen)
		if o.ignoreLocation {
			return accuracy
		}
		proximity := math.Abs(float64(expected - current))
		if o.distance == 0 {
			if proximity != 0 {
				return 1.0
			}
			return accuracy
		}
		return accuracy + proximity/o.distance
	}
	computeMatches := o.minMatchCharLength > 1
	var matchMask []bool
	if computeMatches {
		matchMask = make([]bool, len(text))
	}
	bestLocation := expected
	for {
		index, ok := indexOf(text, c.pattern, int(bestLocation))
		if !ok {
			break
		}
		threshold = math.Min(threshold, calc(0, int64(index)))
		bestLocation = int64(index) + patternLen
		if computeMatches {
			for k := int64(0); k < patternLen; k++ {
				pos := int64(index) + k
				if pos >= 0 && pos < int64(len(matchMask)) {
					matchMask[pos] = true
				}
			}
		}
	}
	found := searchErrors(text, c, o, calc, expected, threshold)
	return found.finish(text, c, o, computeMatches, matchMask)
}

type found struct {
	bestLocation int64
	bestErrors   int64
	finalScore   float64
}

func (f found) finish(text []uint16, c chunk, o options, computeMatches bool, matchMask []bool) (bool, float64) {
	patternLen := int64(len(c.pattern))
	textLen := int64(len(text))
	if computeMatches && f.bestLocation >= 0 {
		end := textLen - 1
		if v := f.bestLocation + patternLen - 1 + f.bestErrors; v < end {
			end = v
		}
		for k := f.bestLocation; k <= end; k++ {
			if k >= 0 && k < textLen && c.charMatch(text[k]) != 0 {
				matchMask[k] = true
			}
		}
	}
	isMatch := f.bestLocation >= 0
	score := math.Max(f.finalScore, 0.001)
	if computeMatches && !hasIndices(matchMask, o.minMatchCharLength) {
		isMatch = false
	}
	return isMatch, score
}

func searchErrors(text []uint16, c chunk, o options, calc func(int64, int64) float64, expected int64, threshold float64) found {
	patternLen := int64(len(c.pattern))
	textLen := int64(len(text))
	bestLocation := int64(-1)
	finalScore := 1.0
	bestErrors := int64(0)
	binMax := patternLen + textLen
	mask := int32(1) << uint(patternLen-1)
	var last []int32
	lastAt := func(k int64) int32 {
		if k >= 0 && k < int64(len(last)) {
			return last[k]
		}
		return 0
	}
	for i := int64(0); i < patternLen; i++ {
		binMin := int64(0)
		binMid := binMax
		for binMin < binMid {
			if calc(i, expected+binMid) <= threshold {
				binMin = binMid
			} else {
				binMax = binMid
			}
			binMid = binMin + (binMax-binMin)/2
		}
		binMax = binMid
		start := expected - binMid + 1
		if start < 1 {
			start = 1
		}
		var finish int64
		if o.findAllMatches {
			finish = textLen
		} else {
			finish = minInt64(expected+binMid, textLen) + patternLen
		}
		bits := make([]int32, finish+2)
		bits[finish+1] = int32(uint32(1)<<uint(i)) - 1
		for j := finish; j >= start; j-- {
			current := j - 1
			var charMatch int32
			if current < textLen {
				charMatch = c.charMatch(text[current])
			}
			b := (bits[j+1]<<1 | 1) & charMatch
			if i > 0 {
				b |= ((lastAt(j+1) | lastAt(j)) << 1) | 1 | lastAt(j+1)
			}
			bits[j] = b
			if b&mask != 0 {
				finalScore = calc(i, current)
				if finalScore <= threshold {
					threshold = finalScore
					bestLocation = current
					bestErrors = i
					if bestLocation <= expected {
						break
					}
					start = maxInt64(2*expected-bestLocation, 1)
				}
			}
		}
		if calc(i+1, expected) > threshold {
			break
		}
		last = bits
	}
	return found{bestLocation: bestLocation, bestErrors: bestErrors, finalScore: finalScore}
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func hasIndices(mask []bool, min float64) bool {
	start := int64(-1)
	for i, m := range mask {
		idx := int64(i)
		if m && start == -1 {
			start = idx
		} else if !m && start != -1 {
			if float64(idx-start) >= min {
				return true
			}
			start = -1
		}
	}
	length := int64(len(mask))
	return length > 0 && mask[len(mask)-1] && float64(length-start) >= min
}

type item struct {
	blank   bool
	tokens  int
	text    string
	lowered []uint16
}

func newItem(text string) item {
	units := utf16.Encode([]rune(text))
	return item{
		blank:   isBlank(text),
		tokens:  tokenCount(units),
		text:    text,
		lowered: utf16.Encode([]rune(jsLower(text))),
	}
}

func (it item) relevance(s searcher) float64 {
	if it.blank {
		return math.Inf(-1)
	}
	var text []uint16
	if !s.options.isCaseSensitive && !s.options.ignoreDiacritics {
		text = it.lowered
	} else {
		text = prepare(it.text, s.options)
	}
	matched, score := s.searchIn(text)
	if !matched {
		return math.Inf(-1)
	}
	exponent := 1.0
	if !s.options.ignoreFieldNorm {
		exponent = fieldNorm(it.tokens, s.options.fieldNormWeight)
	}
	return -math.Pow(score, exponent)
}

// Relevance is the port of Fuse's relevance for one string.
func Relevance(text, pattern string, options map[string]any) (float64, error) {
	o, err := parseOptions(options)
	if err != nil {
		return 0, err
	}
	return newItem(text).relevance(newSearcher(pattern, o)), nil
}
