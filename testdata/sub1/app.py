"""未改动的调用点：用原模块的正常导入方式使用 textkit.slug。

golang-anything 的 c-shared 回桥通过 PYTHONPATH 前置替换 textkit.slug，
本文件在原始实现和 Go 回桥下都必须得到相同输出。
"""

try:
    from textkit.slug import slugify, truncate, word_count
except ImportError:  # pragma: no cover - 让脚本同时能作为扁平模块运行
    from slug import slugify, truncate, word_count


def main():
    print(repr(slugify("Hello, World!")))
    print(repr(slugify("Hello, World!", 5)))
    print(repr(slugify("  Already--slugged  ", 42)))
    print(repr(word_count("one two   three\nfour")))
    print(repr(truncate("abcdef", 3)))
    try:
        truncate("abcdef", -1)
    except ValueError as exc:
        print("ValueError:", exc)
    else:
        print("ValueError: <not raised>")


if __name__ == "__main__":
    main()
