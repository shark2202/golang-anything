package colorsys

import (
	"fmt"
	"math"
)

const (
	oneThird = 1.0 / 3.0
	oneSixth = 1.0 / 6.0
	twoThird = 2.0 / 3.0
)

// Python rounds every binary operation; Go may fuse a*b+c on arm64. These
// noinline helpers keep each operation rounded so the port matches the CPython
// recording bit for bit.
//
//go:noinline
func add(a, b float64) float64 { return a + b }

//go:noinline
func sub(a, b float64) float64 { return a - b }

//go:noinline
func mul(a, b float64) float64 { return a * b }

func RgbToYiq(r, g, b float64) (any, error) {
	y := add(add(mul(0.30, r), mul(0.59, g)), mul(0.11, b))
	i := sub(mul(0.74, sub(r, y)), mul(0.27, sub(b, y)))
	q := add(mul(0.48, sub(r, y)), mul(0.41, sub(b, y)))
	return []float64{y, i, q}, nil
}

func YiqToRgb(y, i, q float64) (any, error) {
	r := add(add(y, mul(0.9468822170900693, i)), mul(0.6235565819861433, q))
	g := sub(sub(y, mul(0.27478764629897834, i)), mul(0.6356910791873801, q))
	b := add(sub(y, mul(1.1085450346420322, i)), mul(1.7090069284064666, q))
	if r < 0.0 {
		r = 0.0
	}
	if g < 0.0 {
		g = 0.0
	}
	if b < 0.0 {
		b = 0.0
	}
	if r > 1.0 {
		r = 1.0
	}
	if g > 1.0 {
		g = 1.0
	}
	if b > 1.0 {
		b = 1.0
	}
	return []float64{r, g, b}, nil
}

func RgbToHls(r, g, b float64) (any, error) {
	maxc := pyMax(r, g, b)
	minc := pyMin(r, g, b)
	sumc := add(maxc, minc)
	rangec := sub(maxc, minc)
	l := sumc / 2.0
	if minc == maxc {
		return []float64{0.0, l, 0.0}, nil
	}
	var s float64
	if l <= 0.5 {
		if sumc == 0 {
			return nil, fmt.Errorf("ZeroDivisionError: float division by zero")
		}
		s = rangec / sumc
	} else {
		den := sub(sub(2.0, maxc), minc)
		if den == 0 {
			return nil, fmt.Errorf("ZeroDivisionError: float division by zero")
		}
		s = rangec / den
	}
	rc := sub(maxc, r) / rangec
	gc := sub(maxc, g) / rangec
	bc := sub(maxc, b) / rangec
	var h float64
	if r == maxc {
		h = sub(bc, gc)
	} else if g == maxc {
		h = add(2.0, sub(rc, bc))
	} else {
		h = add(4.0, sub(gc, rc))
	}
	h = pyMod(h/6.0, 1.0)
	return []float64{h, l, s}, nil
}

func HlsToRgb(h, l, s float64) (any, error) {
	if s == 0.0 {
		return []float64{l, l, l}, nil
	}
	var m2 float64
	if l <= 0.5 {
		m2 = mul(l, add(1.0, s))
	} else {
		m2 = sub(add(l, s), mul(l, s))
	}
	m1 := sub(mul(2.0, l), m2)
	return []float64{_v(m1, m2, add(h, oneThird)), _v(m1, m2, h), _v(m1, m2, sub(h, oneThird))}, nil
}

func _v(m1, m2, hue float64) float64 {
	hue = pyMod(hue, 1.0)
	if hue < oneSixth {
		return add(m1, mul(mul(sub(m2, m1), hue), 6.0))
	}
	if hue < 0.5 {
		return m2
	}
	if hue < twoThird {
		return add(m1, mul(mul(sub(m2, m1), sub(twoThird, hue)), 6.0))
	}
	return m1
}

func RgbToHsv(r, g, b float64) (any, error) {
	maxc := pyMax(r, g, b)
	minc := pyMin(r, g, b)
	rangec := sub(maxc, minc)
	v := maxc
	if minc == maxc {
		return []float64{0.0, 0.0, v}, nil
	}
	if maxc == 0 {
		return nil, fmt.Errorf("ZeroDivisionError: float division by zero")
	}
	s := rangec / maxc
	rc := sub(maxc, r) / rangec
	gc := sub(maxc, g) / rangec
	bc := sub(maxc, b) / rangec
	var h float64
	if r == maxc {
		h = sub(bc, gc)
	} else if g == maxc {
		h = add(2.0, sub(rc, bc))
	} else {
		h = add(4.0, sub(gc, rc))
	}
	h = pyMod(h/6.0, 1.0)
	return []float64{h, s, v}, nil
}

func HsvToRgb(h, s, v float64) (any, error) {
	if s == 0.0 {
		return []float64{v, v, v}, nil
	}
	x := mul(h, 6.0)
	if math.IsNaN(x) {
		return nil, fmt.Errorf("ValueError: cannot convert float NaN to integer")
	}
	if math.IsInf(x, 0) {
		return nil, fmt.Errorf("OverflowError: cannot convert float infinity to integer")
	}
	i := int64(x)
	f := sub(x, float64(i))
	p := mul(v, sub(1.0, s))
	q := mul(v, sub(1.0, mul(s, f)))
	t := mul(v, sub(1.0, mul(s, sub(1.0, f))))
	i = pyModInt(i, 6)
	switch i {
	case 0:
		return []float64{v, t, p}, nil
	case 1:
		return []float64{q, v, p}, nil
	case 2:
		return []float64{p, v, t}, nil
	case 3:
		return []float64{p, q, v}, nil
	case 4:
		return []float64{t, p, v}, nil
	case 5:
		return []float64{v, p, q}, nil
	}
	return nil, nil
}

func pyMax(a, b, c float64) float64 {
	m := a
	if b > m {
		m = b
	}
	if c > m {
		m = c
	}
	return m
}

func pyMin(a, b, c float64) float64 {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

func pyMod(a, b float64) float64 {
	r := math.Mod(a, b)
	if r != 0 && (r < 0) != (b < 0) {
		r += b
	}
	return r
}

func pyModInt(a, b int64) int64 {
	r := a % b
	if r != 0 && (r < 0) != (b < 0) {
		r += b
	}
	return r
}
