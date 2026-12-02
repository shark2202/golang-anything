"""Callbacks, async and generators through the Python host bridge."""

from typing import Callable, Iterator

seen: list[int] = []


def apply_twice(x: int, f: Callable[[int], int]) -> int:
    return f(f(x))


def each(xs: list[int], f: Callable[[int], None]) -> int:
    for x in xs:
        f(x)
    return len(xs)


async def later(x: int) -> int:
    # Go 端口用 int64；超出范围时取 0，避免把 Python 的任意精度
    # 整数误当成可桥接语义。
    if -1000 < x < 1000:
        return x * 2
    return 0


def count(n: int) -> Iterator[int]:
    for i in range(n):
        yield i * i


def _double(x: int) -> int:
    return x * 2


def _note(x: int) -> None:
    seen.append(x)


def _fail(x: int) -> int:
    raise ValueError("callback failed")
