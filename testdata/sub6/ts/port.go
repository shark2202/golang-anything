// 由 golang-anything 生成。保留签名，实现函数体。
package wallet

import "fmt"

// Currency 是自定义枚举（字符串底层）。
type Currency string

const (
	CurrencyUSD Currency = "usd"
	CurrencyEUR Currency = "eur"
)

// Wallet 移植自 textkit/wallet.ts。实例以不透明句柄跨桥。
type Wallet struct {
	ownerName     string
	balanceValue  float64
	currencyValue Currency
	tagsValue     []string
}

// NewWallet 是 Wallet 的构造函数。
func NewWallet(owner string, balance float64) (*Wallet, error) {
	return &Wallet{ownerName: owner, balanceValue: balance, currencyValue: CurrencyUSD}, nil
}

func (o *Wallet) Owner() (string, error) {
	return o.ownerName, nil
}

func (o *Wallet) Balance() (float64, error) {
	return o.balanceValue, nil
}

func (o *Wallet) Deposit(amount float64) (float64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("RangeError: amount must be positive")
	}
	o.balanceValue += amount
	return o.balanceValue, nil
}

func (o *Wallet) Withdraw(amount float64) (float64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("RangeError: amount must be positive")
	}
	if amount > o.balanceValue {
		return 0, fmt.Errorf("RangeError: insufficient funds")
	}
	o.balanceValue -= amount
	return o.balanceValue, nil
}

func (o *Wallet) AddTag(tag string) error {
	o.tagsValue = append(o.tagsValue, tag)
	return nil
}

func (o *Wallet) Tags() ([]string, error) {
	out := make([]string, len(o.tagsValue))
	copy(out, o.tagsValue)
	return out, nil
}

func (o *Wallet) Currency() (Currency, error) {
	return o.currencyValue, nil
}

func (o *Wallet) SetCurrency(currency Currency) error {
	o.currencyValue = currency
	return nil
}

func (o *Wallet) Merge(groups map[string][]float64) (float64, error) {
	var total float64
	for _, values := range groups {
		for _, value := range values {
			total += value
		}
	}
	return total, nil
}

func (o *Wallet) TransferTo(other *Wallet, amount float64) (float64, error) {
	if _, err := o.Withdraw(amount); err != nil {
		return 0, err
	}
	if _, err := other.Deposit(amount); err != nil {
		return 0, err
	}
	return o.balanceValue, nil
}
