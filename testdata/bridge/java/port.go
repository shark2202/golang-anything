package features

import "fmt"

// Features 是静态工具类；回桥的类句柄协议要求端口里存在同名类型。
type Features struct{}

// ApplyTwice 调用宿主回调两次；回调抛出的异常作为 error 返回。
func ApplyTwice(x int64, f func(int64) (int64, error)) (int64, error) {
	first, err := f(x)
	if err != nil {
		return 0, err
	}
	return f(first)
}

// Each 对每个元素调用宿主回调，返回元素个数。
func Each(xs []int64, f func(int64) error) (int32, error) {
	for _, x := range xs {
		if err := f(x); err != nil {
			return 0, err
		}
	}
	return int32(len(xs)), nil
}

// Later 是异步函数的同步端口。
func Later(x int64) (int64, error) {
	if x > -1000 && x < 1000 {
		return x * 2, nil
	}
	return 0, nil
}

// Count 是生成器端口：返回一个每次拉取一项的状态机闭包。
func Count(n int64) (func() (int64, bool, error), error) {
	i := int64(0)
	return func() (int64, bool, error) {
		if i >= n {
			return 0, false, nil
		}
		value := i * i
		i++
		return value, true, nil
	}, nil
}

func DoubleIt(x int64) (int64, error) {
	return x * 2, nil
}

func Boom(x int64) (int64, error) {
	return 0, fmt.Errorf("IllegalArgumentException: callback failed")
}
