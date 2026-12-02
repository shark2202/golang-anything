package features

import "fmt"

// ApplyTwice 调用宿主回调两次；回调抛出的异常作为 error 返回。
func ApplyTwice(x float64, f func(float64) (float64, error)) (float64, error) {
	first, err := f(x)
	if err != nil {
		return 0, err
	}
	return f(first)
}

// Each 对每个元素调用宿主回调，返回元素个数。
func Each(xs []float64, f func(float64) error) (float64, error) {
	for _, x := range xs {
		if err := f(x); err != nil {
			return 0, err
		}
	}
	return float64(len(xs)), nil
}

// Later 是异步函数的同步端口。
func Later(x float64) (float64, error) {
	if x > -1000 && x < 1000 {
		return x * 2, nil
	}
	return 0, nil
}

// Count 是生成器端口：返回一个每次拉取一项的状态机闭包。
func Count(n float64) (func() (float64, bool, error), error) {
	i := 0.0
	return func() (float64, bool, error) {
		if i >= n {
			return 0, false, nil
		}
		value := i * i
		i++
		return value, true, nil
	}, nil
}

func Double(x float64) (float64, error) {
	return x * 2, nil
}

func Boom(x float64) (float64, error) {
	return 0, fmt.Errorf("RangeError: callback failed")
}
