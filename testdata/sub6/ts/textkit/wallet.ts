export const Currency = {
  USD: 'usd',
  EUR: 'eur',
} as const;

export type Currency = (typeof Currency)[keyof typeof Currency];

export class Wallet {
  private ownerName: string;
  private balanceValue: number;
  private currencyValue: Currency;
  private tagsValue: string[];

  constructor(owner: string, balance: number = 0) {
    this.ownerName = owner;
    this.balanceValue = balance;
    this.currencyValue = Currency.USD;
    this.tagsValue = [];
  }

  owner(): string {
    return this.ownerName;
  }

  balance(): number {
    return this.balanceValue;
  }

  deposit(amount: number): number {
    if (amount <= 0) throw new RangeError('amount must be positive');
    this.balanceValue += amount;
    return this.balanceValue;
  }

  withdraw(amount: number): number {
    if (amount <= 0) throw new RangeError('amount must be positive');
    if (amount > this.balanceValue) throw new RangeError('insufficient funds');
    this.balanceValue -= amount;
    return this.balanceValue;
  }

  addTag(tag: string): void {
    this.tagsValue.push(tag);
  }

  tags(): string[] {
    return [...this.tagsValue];
  }

  currency(): Currency {
    return this.currencyValue;
  }

  setCurrency(currency: Currency): void {
    this.currencyValue = currency;
  }

  merge(groups: Map<string, number[]>): number {
    let total = 0;
    for (const values of groups.values()) {
      for (const value of values) total += value;
    }
    return total;
  }

  transferTo(other: Wallet, amount: number): number {
    this.withdraw(amount);
    other.deposit(amount);
    return this.balanceValue;
  }
}
