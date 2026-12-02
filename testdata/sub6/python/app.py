"""未改动的调用点：只使用 Wallet/Currency 的原始 API。"""

from wallet import Currency, Wallet


def main():
    a = Wallet("Ada", 10)
    b = Wallet("Bob")
    print(type(a).__name__, a.owner, a.balance)
    print(a.deposit(5))
    a.owner = "Ada L."
    print(a.owner, a.withdraw(3))
    a.add_tag("alpha")
    a.add_tag("beta")
    print(a.tags())
    print(a.currency(), a.currency().name, isinstance(a.currency(), Currency))
    a.set_currency(Currency.EUR)
    print(a.currency(), a.currency() is Currency.EUR)
    print(a.transfer_to(b, 2), a.balance, b.balance)
    print(a.merge({"first": [1, 2], "second": [3, 4, 5]}))
    try:
        a.withdraw(1000)
    except ValueError as exc:
        print("ValueError:", exc)
    try:
        a.deposit(0)
    except ValueError as exc:
        print("ValueError:", exc)
    print(isinstance(b, Wallet), b is a)


if __name__ == "__main__":
    main()
