// 由 golang-anything 生成。保留签名，实现函数体。
package wallet

import "fmt"

// Currency 是自定义枚举（字符串底层）。
type Currency string

const (
	CurrencyUSD Currency = "usd"
	CurrencyEUR Currency = "eur"
)

// Wallet 移植自 wallet.py。实例以不透明句柄跨桥。
type Wallet struct {
	Owner    string
	Balance  int64
	currency Currency
	tags     []string
}

// NewWallet 是 Wallet 的构造函数。
func NewWallet(owner string, balance int64) (*Wallet, error) {
	return &Wallet{Owner: owner, Balance: balance, currency: CurrencyUSD}, nil
}

func (o *Wallet) Deposit(amount int64) (int64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("ValueError: amount must be positive")
	}
	o.Balance += amount
	return o.Balance, nil
}

func (o *Wallet) Withdraw(amount int64) (int64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("ValueError: amount must be positive")
	}
	if amount > o.Balance {
		return 0, fmt.Errorf("ValueError: insufficient funds")
	}
	o.Balance -= amount
	return o.Balance, nil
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

func (o *Wallet) Merge(groups map[string][]int64) (int64, error) {
	var total int64
	for _, values := range groups {
		for _, value := range values {
			total += value
		}
	}
	return total, nil
}

func (o *Wallet) TransferTo(other *Wallet, amount int64) (int64, error) {
	if _, err := o.Withdraw(amount); err != nil {
		return 0, err
	}
	if _, err := other.Deposit(amount); err != nil {
		return 0, err
	}
	return o.Balance, nil
}
