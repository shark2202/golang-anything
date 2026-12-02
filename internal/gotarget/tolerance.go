package gotarget

import "fmt"

// LargeTolerance 是不需要显式许可的最大容差。数值代码移植后浮点差异在 1e-9 附近；
// 高于它的容差会放过真实差异（0.5 会让相差一倍的数也算匹配），所以必须点名要求。
// 与 rust-anything 的 tolerance::LARGE 相同。
const LargeTolerance = 1e-6

// CheckTolerance 对应 rust-anything 的 tolerance::check：容差必须在 [0, 1) 内。
func CheckTolerance(tolerance float64) error {
	if !(tolerance >= 0 && tolerance < 1) {
		return fmt.Errorf("--float-tolerance 必须至少为 0 且小于 1（例如 1e-9），不是 %v", tolerance)
	}
	return nil
}

// CheckBoundedTolerance 对应 rust-anything 的 tolerance::check_bounded：在上面那条之上，
// 高于 LargeTolerance 的容差只有显式给出 allowLarge（--allow-large-tolerance）才接受。
func CheckBoundedTolerance(tolerance float64, allowLarge bool) error {
	if err := CheckTolerance(tolerance); err != nil {
		return err
	}
	if allowLarge || tolerance <= LargeTolerance {
		return nil
	}
	return fmt.Errorf("--float-tolerance %v 高于 %v，会放过不是舍入的差异（每个判定都会把它们算成匹配）；"+
		"改用更小的值（例如 1e-9），或者确实要这样时加 --allow-large-tolerance", tolerance, LargeTolerance)
}
