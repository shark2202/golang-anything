"""fixture 中要移植到 Go 的文本工具。"""

__all__ = ["slugify", "word_count", "truncate"]


def slugify(text: str, max_length: int = 42) -> str:
    """转小写，把非字母数字的连续片段换成短横线，再去掉首尾短横线。"""
    out = []
    last_dash = False
    for ch in text.lower():
        if ch.isalnum():
            out.append(ch)
            last_dash = False
        elif not last_dash:
            out.append("-")
            last_dash = True
    slug = "".join(out).strip("-")
    if len(slug) > max_length:
        slug = slug[:max_length].rstrip("-")
    return slug


def word_count(text: str) -> int:
    """按空白切分后，统计非空片段的数量。"""
    return len([w for w in text.split() if w])


def truncate(text: str, limit: int) -> str:
    """超过 limit 个码点时截断并追加省略号；limit 为负时抛出 ValueError。"""
    if limit < 0:
        raise ValueError("limit must not be negative")
    if len(text) <= limit:
        return text
    return text[:limit] + "..."
