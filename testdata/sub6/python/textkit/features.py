"""Callbacks, async and generators through the Python host bridge."""

from typing import Callable, Iterator


def apply_twice(x: int, f: Callable[[int], int]) -> int:
    return f(f(x))


def each(xs: list[int], f: Callable[[int], None]) -> int:
    for x in xs:
        f(x)
    return len(xs)


async def later(x: int) -> int:
    return x * 2


def count(n: int) -> Iterator[int]:
    for i in range(n):
        yield i * i


def _double(x: int) -> int:
    return x * 2


def _note(x: int) -> None:
    seen.append(x)


def _fail(x: int) -> int:
    raise ValueError("callback failed")


seen: list[int] = []
