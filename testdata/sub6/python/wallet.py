"""fixture：带自定义枚举和复杂容器的类，用于验证句柄协议。"""

from enum import Enum

__all__ = ["Currency", "Wallet"]


class Currency(Enum):
    USD = "usd"
    EUR = "eur"


class Wallet:
    def __init__(self, owner: str, balance: int = 0):
        self.owner: str = owner
        self.balance: int = balance
        self._currency: Currency = Currency.USD
        self._tags: list[str] = []

    def deposit(self, amount: int) -> int:
        if amount <= 0:
            raise ValueError("amount must be positive")
        self.balance += amount
        return self.balance

    def withdraw(self, amount: int) -> int:
        if amount <= 0:
            raise ValueError("amount must be positive")
        if amount > self.balance:
            raise ValueError("insufficient funds")
        self.balance -= amount
        return self.balance

    def add_tag(self, tag: str) -> None:
        self._tags.append(tag)

    def tags(self) -> list[str]:
        return list(self._tags)

    def currency(self) -> Currency:
        return self._currency

    def set_currency(self, currency: Currency) -> None:
        self._currency = currency

    def merge(self, groups: dict[str, list[int]]) -> int:
        total = 0
        for values in groups.values():
            for value in values:
                total += value
        return total

    def transfer_to(self, other: "Wallet", amount: int) -> int:
        self.withdraw(amount)
        other.deposit(amount)
        return self.balance
