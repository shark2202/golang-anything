import asyncio

import textkit.features as features
from textkit.features import apply_twice, count, each, later


def double(x):
    return x * 2


def main():
    print(apply_twice(4, double))
    seen = []
    print(each([1, 2, 3], seen.append))
    print(seen)
    print(asyncio.run(later(21)))
    print([x for x in count(5)])
    try:
        apply_twice(1, features._fail)
    except Exception as error:  # noqa: BLE001 - the type and message are the output
        print(type(error).__name__ + ": " + str(error))


main()
