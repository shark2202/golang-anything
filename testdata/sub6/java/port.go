// 由 golang-anything 生成。保留签名，实现函数体。
package wallet

import "fmt"

// Currency 是自定义枚举（字符串底层）。
type Currency string

const (
	CurrencyUSD Currency = "usd"
	CurrencyEUR Currency = "eur"
)

// Wallet 移植自 Wallet.java。实例以不透明句柄跨桥。
type Wallet struct {
	owner    string
	balance  int32
	currency Currency
	tags     []string
}

// NewWallet 是 Wallet 的构造函数。
func NewWallet(owner string, balance int32) (*Wallet, error) {
	return &Wallet{owner: owner, balance: balance, currency: CurrencyUSD}, nil
}

func (o *Wallet) Owner() (string, error) {
	return o.owner, nil
}

func (o *Wallet) Balance() (int32, error) {
	return o.balance, nil
}

func (o *Wallet) Deposit(amount int32) (int32, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("IllegalArgumentException: amount must be positive")
	}
	o.balance += amount
	return o.balance, nil
}

func (o *Wallet) Withdraw(amount int32) (int32, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("IllegalArgumentException: amount must be positive")
	}
	if amount > o.balance {
		return 0, fmt.Errorf("IllegalArgumentException: insufficient funds")
	}
	o.balance -= amount
	return o.balance, nil
}

func (o *Wallet) AddTag(tag string) error {
	o.tags = append(o.tags, tag)
	return nil
}

func (o *Wallet) Tags() ([]string, error) {
	out := make([]string, len(o.tags))
	copy(out, o.tags)
	return out, nil
}

func (o *Wallet) Currency() (Currency, error) {
	return o.currency, nil
}

func (o *Wallet) SetCurrency(currency Currency) error {
	o.currency = currency
	return nil
}

func (o *Wallet) TransferTo(other *Wallet, amount int32) (int32, error) {
	if _, err := o.Withdraw(amount); err != nil {
		return 0, err
	}
	if _, err := other.Deposit(amount); err != nil {
		return 0, err
	}
	return o.balance, nil
}
