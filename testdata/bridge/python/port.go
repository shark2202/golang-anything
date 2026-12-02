package features

// ApplyTwice 调用宿主回调两次；回调抛出的异常作为 error 返回。
func ApplyTwice(x int64, f func(int64) (int64, error)) (int64, error) {
	first, err := f(x)
	if err != nil {
		return 0, err
	}
	return f(first)
}

// Each 对每个元素调用宿主回调，返回元素个数。
func Each(xs []int64, f func(int64) error) (int64, error) {
	for _, x := range xs {
		if err := f(x); err != nil {
			return 0, err
		}
	}
	return int64(len(xs)), nil
}

// Later 是异步函数的同步端口：宿主 wrapper 把结果放进 awaitable。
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
