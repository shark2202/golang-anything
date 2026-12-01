#!/usr/bin/env python3
"""把 CONSISTENCY.md 渲染成自包含的 consistency.html。

用法：
    python3 scripts/consistency_html.py

只使用 Python 标准库。HTML 内嵌 CSS/JS，不依赖网络；证据编号 [E5] 会链接到
证据索引中的对应行（id="E5"）。
"""

from __future__ import annotations

import hashlib
import html
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "CONSISTENCY.md"
OUT = ROOT / "consistency.html"

ICONS = [
    ("✅", "ok", "一致"),
    ("🟡", "partial", "部分"),
    ("❌", "missing", "缺失"),
    ("➖", "na", "不适用"),
    ("⚠️", "warn", "同名不同义"),
]
ICON_BY_CHAR = {icon: (cls, label) for icon, cls, label in ICONS}

CSS = r"""
:root {
  --bg: #f6f8fa;
  --panel: #ffffff;
  --text: #1f2328;
  --muted: #59636e;
  --border: #d1d9e0;
  --hover: #f3f6f9;
  --code-bg: #eff2f5;
  --accent: #0969da;
  --ok: #1a7f37;
  --partial: #9a6700;
  --missing: #cf222e;
  --na: #6e7781;
  --warn: #8250df;
  --shadow: 0 1px 2px rgba(31, 35, 40, .06), 0 8px 24px rgba(31, 35, 40, .06);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0d1117;
    --panel: #161b22;
    --text: #e6edf3;
    --muted: #8b949e;
    --border: #30363d;
    --hover: #1c2129;
    --code-bg: #21262d;
    --accent: #4493f8;
    --ok: #2ea043;
    --partial: #d29922;
    --missing: #f85149;
    --na: #8b949e;
    --warn: #a371f7;
    --shadow: 0 1px 2px rgba(0, 0, 0, .3), 0 8px 24px rgba(0, 0, 0, .25);
  }
}
* { box-sizing: border-box; }
html { scroll-behavior: smooth; }
body {
  margin: 0;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "Noto Sans SC",
    "PingFang SC", "Microsoft YaHei", sans-serif;
  background: var(--bg);
  color: var(--text);
  line-height: 1.65;
  font-size: 15px;
}
a { color: var(--accent); text-decoration: none; }
a:hover { text-decoration: underline; }
header.top {
  position: sticky;
  top: 0;
  z-index: 50;
  background: var(--panel);
  border-bottom: 1px solid var(--border);
  box-shadow: var(--shadow);
}
header.top .inner {
  max-width: 1440px;
  margin: 0 auto;
  padding: 10px 20px;
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}
header.top .brand { font-weight: 700; font-size: 16px; }
header.top .meta { color: var(--muted); font-size: 13px; }
header.top .spacer { flex: 1; }
header.top nav a {
  margin-left: 14px;
  font-size: 13px;
  color: var(--muted);
}
header.top nav a:hover { color: var(--accent); }
main {
  max-width: 1440px;
  margin: 0 auto;
  padding: 24px 20px 80px;
}
h1 { font-size: 30px; line-height: 1.25; margin: 8px 0 6px; }
h2 {
  font-size: 22px;
  margin: 38px 0 12px;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--border);
}
h3 { font-size: 17px; margin: 26px 0 10px; }
p { margin: 10px 0; }
.lead { color: var(--muted); font-size: 14px; }
.dashboard {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 12px;
  margin: 20px 0 8px;
}
.stat {
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 12px 14px;
  box-shadow: var(--shadow);
}
.stat .n { display: block; font-size: 26px; font-weight: 700; line-height: 1.1; }
.stat .l { color: var(--muted); font-size: 12px; }
.stat.ok .n { color: var(--ok); }
.stat.partial .n { color: var(--partial); }
.stat.missing .n { color: var(--missing); }
.stat.na .n { color: var(--na); }
.stat.warn .n { color: var(--warn); }
.toc {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 4px 18px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 12px 16px;
  margin: 14px 0 8px;
  font-size: 13px;
}
.toc a { display: block; padding: 2px 0; }
.filters {
  position: sticky;
  top: 58px;
  z-index: 40;
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
  background: var(--bg);
  padding: 10px 0;
}
.filters input {
  flex: 1 1 240px;
  min-width: 180px;
  padding: 8px 12px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--panel);
  color: var(--text);
  font-size: 14px;
}
.filters button {
  padding: 7px 12px;
  border: 1px solid var(--border);
  border-radius: 999px;
  background: var(--panel);
  color: var(--text);
  font-size: 13px;
  cursor: pointer;
}
.filters button.active { border-color: var(--accent); color: var(--accent); font-weight: 600; }
.table-wrap {
  overflow-x: auto;
  border: 1px solid var(--border);
  border-radius: 10px;
  margin: 12px 0 18px;
  background: var(--panel);
  box-shadow: var(--shadow);
}
table {
  width: 100%;
  min-width: 960px;
  border-collapse: collapse;
  font-size: 13.5px;
}
thead th {
  position: sticky;
  top: 0;
  background: var(--panel);
  text-align: left;
  font-size: 12px;
  letter-spacing: .02em;
  color: var(--muted);
  border-bottom: 1px solid var(--border);
  padding: 10px 10px;
}
td, th { border-bottom: 1px solid var(--border); padding: 8px 10px; vertical-align: top; }
tbody tr:last-child td { border-bottom: none; }
tbody tr:hover { background: var(--hover); }
tbody tr:target { outline: 2px solid var(--accent); outline-offset: -2px; }
.badge {
  display: inline-block;
  white-space: nowrap;
  border-radius: 999px;
  padding: 1px 9px;
  font-size: 12px;
  font-weight: 600;
  line-height: 1.7;
}
.badge.ok { background: var(--ok); color: #fff; }
.badge.partial { background: var(--partial); color: #fff; }
.badge.missing { background: var(--missing); color: #fff; }
.badge.na { background: var(--na); color: #fff; }
.badge.warn { background: var(--warn); color: #fff; }
.note { color: var(--muted); font-size: 12.5px; }
.ev {
  display: inline-block;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 11px;
  line-height: 1.6;
  border: 1px solid var(--border);
  border-radius: 999px;
  padding: 0 6px;
  margin: 1px 2px 1px 0;
  color: var(--accent);
  background: var(--panel);
}
.ev:hover { border-color: var(--accent); text-decoration: none; }
code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12.5px;
  background: var(--code-bg);
  border-radius: 4px;
  padding: 1px 5px;
}
pre {
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 14px;
  overflow: auto;
  font-size: 12.5px;
  line-height: 1.55;
}
pre code { background: none; padding: 0; }
ul.checklist { list-style: none; padding-left: 0; }
ul.checklist li { margin: 5px 0; padding-left: 26px; position: relative; }
ul.checklist li::before {
  content: "☐";
  position: absolute;
  left: 4px;
  color: var(--muted);
}
ul.checklist li.done::before { content: "☑"; color: var(--ok); }
blockquote {
  margin: 14px 0;
  padding: 10px 16px;
  border-left: 4px solid var(--accent);
  background: var(--panel);
  color: var(--muted);
  border-radius: 0 8px 8px 0;
}
footer {
  max-width: 1440px;
  margin: 0 auto;
  padding: 20px;
  border-top: 1px solid var(--border);
  color: var(--muted);
  font-size: 12.5px;
}
@media (max-width: 720px) {
  h1 { font-size: 24px; }
  main { padding: 16px 12px 60px; }
  .filters { top: 0; position: static; }
  header.top nav { display: none; }
}
@media print {
  header.top, .filters, footer { display: none; }
  body { background: #fff; color: #000; }
  .table-wrap { overflow: visible; box-shadow: none; }
  table { min-width: 0; font-size: 10.5px; }
  a { color: #000; }
}
"""

JS = r"""
(function () {
  var search = document.getElementById('search');
  var buttons = Array.prototype.slice.call(document.querySelectorAll('.filters button'));
  var active = 'all';
  function apply() {
    var q = (search && search.value ? search.value : '').trim().toLowerCase();
    document.querySelectorAll('tbody tr').forEach(function (tr) {
      var status = tr.getAttribute('data-status');
      var okStatus = active === 'all' || status === null || status === active;
      var hay = (tr.getAttribute('data-search') || '').toLowerCase();
      var okSearch = !q || hay.indexOf(q) >= 0;
      tr.style.display = okStatus && okSearch ? '' : 'none';
    });
  }
  buttons.forEach(function (b) {
    b.addEventListener('click', function () {
      active = b.getAttribute('data-filter');
      buttons.forEach(function (x) { x.classList.remove('active'); });
      b.classList.add('active');
      apply();
    });
  });
  if (search) search.addEventListener('input', apply);
})();
"""


def esc(text: str) -> str:
    return html.escape(text, quote=False)


def inline(text: str) -> str:
    """行内 Markdown：代码、链接、证据编号、粗体。"""
    codes: list[str] = []

    def keep_code(m: re.Match[str]) -> str:
        codes.append(m.group(1))
        return "\x00%d\x00" % (len(codes) - 1)

    text = re.sub(r"`([^`]+)`", keep_code, text)
    text = esc(text)
    text = re.sub(
        r"\[([^\]]+)\]\(([^)]+)\)",
        lambda m: '<a href="%s">%s</a>' % (m.group(2), m.group(1)),
        text,
    )
    text = re.sub(
        r"\[(E\d+)\]",
        lambda m: '<a class="ev" href="#%s">%s</a>' % (m.group(1), m.group(1)),
        text,
    )
    text = re.sub(r"\*\*([^*]+)\*\*", r"<strong>\1</strong>", text)
    return re.sub(
        r"\x00(\d+)\x00",
        lambda m: "<code>%s</code>" % esc(codes[int(m.group(1))]),
        text,
    )


def split_row(line: str) -> list[str]:
    """按 | 拆表格行，尊重反引号内的 |。"""
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|"):
        line = line[:-1]
    cells: list[str] = []
    cur: list[str] = []
    in_code = False
    for ch in line:
        if ch == "`":
            in_code = not in_code
            cur.append(ch)
        elif ch == "|" and not in_code:
            cells.append("".join(cur).strip())
            cur = []
        else:
            cur.append(ch)
    cells.append("".join(cur).strip())
    return cells


def badge(cell: str) -> str:
    for icon, cls, label in ICONS:
        if cell.startswith(icon):
            rest = cell[len(icon):].strip()
            out = '<span class="badge %s">%s %s</span>' % (cls, icon, label)
            if rest:
                out += ' <span class="note">%s</span>' % inline(rest)
            return out
    return inline(cell)


def plain(cell: str) -> str:
    text = re.sub(r"`([^`]+)`", r"\1", cell)
    text = re.sub(r"\[([^\]]+)\]\([^)]+\)", r"\1", text)
    text = re.sub(r"\[(E\d+)\]", r"\1", text)
    text = re.sub(r"[*_>#]", "", text)
    return re.sub(r"\s+", " ", text).strip().lower()


def slugify(text: str) -> str:
    text = re.sub(r"`([^`]+)`", r"\1", text)
    text = re.sub(r"<[^>]+>", "", text)
    text = re.sub(r"[^\w一-鿿-]+", "-", text).strip("-").lower()
    return text or "section"


class Renderer:
    def __init__(self, lines: list[str]):
        self.lines = lines
        self.i = 0
        self.out: list[str] = []
        self.headings: list[tuple[int, str, str]] = []
        self.counts = {"ok": 0, "partial": 0, "missing": 0, "na": 0, "warn": 0}
        self.title = "一致性矩阵"

    def render(self) -> str:
        while self.i < len(self.lines):
            line = self.lines[self.i]
            if not line.strip():
                self.i += 1
                continue
            if line.startswith("```"):
                self.code_block()
            elif re.match(r"^#{1,3} ", line):
                self.heading()
            elif line.lstrip().startswith("|"):
                self.table()
            elif re.match(r"^\s*- ", line):
                self.checklist()
            elif line.startswith(">"):
                self.blockquote()
            elif line.strip() == "---":
                self.out.append("<hr>")
                self.i += 1
            else:
                self.paragraph()
        return "\n".join(self.out)

    def heading(self) -> None:
        line = self.lines[self.i]
        level = len(line) - len(line.lstrip("#"))
        text = line[level:].strip()
        sid = slugify(text)
        if level == 1 and self.title == "一致性矩阵":
            self.title = text
        self.headings.append((level, text, sid))
        if level > 1:
            self.out.append('<h%d id="%s">%s</h%d>' % (level, sid, inline(text), level))
        else:
            self.out.append('<h1 id="%s">%s</h1>' % (sid, inline(text)))
        self.i += 1

    def paragraph(self) -> None:
        parts: list[str] = []
        while self.i < len(self.lines):
            line = self.lines[self.i]
            if not line.strip() or line.lstrip().startswith("|") or re.match(r"^#{1,3} ", line):
                break
            if line.startswith("```") or re.match(r"^\s*- ", line) or line.startswith(">"):
                break
            parts.append(line.strip())
            self.i += 1
        if parts:
            cls = ' class="lead"' if parts[0].startswith("本文从") else ""
            self.out.append("<p%s>%s</p>" % (cls, inline(" ".join(parts))))

    def code_block(self) -> None:
        self.i += 1
        lang = ""
        if self.lines[self.i - 1].strip() != "```":
            lang = self.lines[self.i - 1].strip()[3:].strip()
        code: list[str] = []
        while self.i < len(self.lines) and not self.lines[self.i].startswith("```"):
            code.append(self.lines[self.i])
            self.i += 1
        if self.i < len(self.lines):
            self.i += 1
        cls = ' class="language-%s"' % lang if lang else ""
        self.out.append("<pre><code%s>%s</code></pre>" % (cls, esc("\n".join(code))))

    def checklist(self) -> None:
        items: list[str] = []
        while self.i < len(self.lines) and re.match(r"^\s*- ", self.lines[self.i]):
            item = re.sub(r"^\s*- ", "", self.lines[self.i]).strip()
            done = ""
            if item.startswith("[x] "):
                done, item = " done", item[4:]
            elif item.startswith("[ ] "):
                item = item[4:]
            items.append('<li class="%s">%s</li>' % (done.strip(), inline(item)))
            self.i += 1
        self.out.append('<ul class="checklist">%s</ul>' % "".join(items))

    def blockquote(self) -> None:
        parts: list[str] = []
        while self.i < len(self.lines) and self.lines[self.i].startswith(">"):
            parts.append(self.lines[self.i].lstrip(">").strip())
            self.i += 1
        self.out.append("<blockquote>%s</blockquote>" % inline(" ".join(parts)))

    def table(self) -> None:
        header = split_row(self.lines[self.i])
        self.i += 1
        if self.i < len(self.lines) and re.match(r"^\|[\s:|-]+\|?$", self.lines[self.i]):
            self.i += 1
        rows: list[list[str]] = []
        while self.i < len(self.lines) and self.lines[self.i].lstrip().startswith("|"):
            rows.append(split_row(self.lines[self.i]))
            self.i += 1
        status_idx = next((i for i, h in enumerate(header) if "状态" in h), None)
        evidence_idx = next((i for i, h in enumerate(header) if "证据" in h), None)
        first_is_ev = bool(rows) and re.match(r"^E\d+$", rows[0][0] if rows[0] else "")
        self.out.append('<div class="table-wrap"><table>')
        self.out.append("<thead><tr>%s</tr></thead>" % "".join("<th>%s</th>" % inline(h) for h in header))
        self.out.append("<tbody>")
        for row in rows:
            if len(row) < len(header):
                row += [""] * (len(header) - len(row))
            attrs: list[str] = []
            if first_is_ev and re.match(r"^E\d+$", row[0]):
                attrs.append('id="%s"' % row[0])
                attrs.append('class="evidence-row"')
            level = None
            if status_idx is not None and status_idx < len(row):
                for icon, cls, _ in ICONS:
                    if row[status_idx].startswith(icon):
                        level = cls
                        break
                if level:
                    attrs.append('data-status="%s"' % level)
                    self.counts[level] += 1
            attrs.append('data-search="%s"' % html.escape(plain(" ".join(row)), quote=True))
            cells: list[str] = []
            for idx, cell in enumerate(row):
                if idx == status_idx:
                    cells.append("<td>%s</td>" % badge(cell))
                elif evidence_idx is not None and idx == evidence_idx:
                    cells.append("<td>%s</td>" % inline(cell))
                else:
                    cells.append("<td>%s</td>" % inline(cell))
            self.out.append("<tr %s>%s</tr>" % (" ".join(attrs), "".join(cells)))
        self.out.append("</tbody></table></div>")


def build() -> str:
    lines = SRC.read_text(encoding="utf-8").splitlines()
    renderer = Renderer(lines)
    body = renderer.render()
    toc = "".join(
        '<a href="#%s">%s %s</a>' % (sid, "&nbsp;&nbsp;" * (level - 2), inline(text))
        for level, text, sid in renderer.headings
        if level in (2, 3)
    )
    total = sum(renderer.counts.values())
    stats = [
        ("ok", "✅", "一致"),
        ("partial", "🟡", "部分"),
        ("missing", "❌", "缺失"),
        ("na", "➖", "不适用"),
        ("warn", "⚠️", "同名不同义"),
    ]
    dashboard = "".join(
        '<div class="stat %s"><span class="n">%d</span><span class="l">%s %s</span></div>'
        % (cls, renderer.counts[cls], icon, label)
        for cls, icon, label in stats
    )
    dashboard += '<div class="stat"><span class="n">%d</span><span class="l">矩阵行合计</span></div>' % total
    source_hash = hashlib.sha256(SRC.read_bytes()).hexdigest()[:12]
    evidence_anchor = next((sid for level, text, sid in renderer.headings if "证据索引" in text), "evidence")
    checklist_anchor = next((sid for level, text, sid in renderer.headings if "清单" in text), "checklist")
    out = (
        "<!doctype html>\n"
        '<html lang="zh-CN">\n<head>\n'
        '<meta charset="utf-8">\n'
        '<meta name="viewport" content="width=device-width, initial-scale=1">\n'
        '<meta name="color-scheme" content="light dark">\n'
        "<title>%s · golang-anything</title>\n"
        "<style>%s</style>\n</head>\n<body>\n"
        '<header class="top"><div class="inner">'
        '<span class="brand">golang-anything · 一致性矩阵</span>'
        '<span class="meta">证据追踪 · 静态结构 / 功能契约 / 行为等价</span>'
        '<span class="spacer"></span>'
        '<nav><a href="https://github.com/shark2202/golang-anything">GitHub</a>'
        '<a href="CONSISTENCY.md">Markdown</a>'
        '<a href="#evidence">证据索引</a>'
        '<a href="#checklist">清单</a></nav>'
        "</div></header>\n<main>\n"
        "<h1>%s</h1>\n"
        '<p class="lead">从 <code>CONSISTENCY.md</code> 生成。每一行带证据编号 <span class="ev">E#</span>，'
        "点击可跳到证据索引；支持按状态过滤和全文搜索。源文件 SHA-256：<code>%s</code>。</p>\n"
        '<div class="dashboard">%s</div>\n'
        '<div class="toc">%s</div>\n'
        '<div class="filters">'
        '<input id="search" type="search" placeholder="搜索矩阵（函数、文件、命令、证据编号）…" aria-label="搜索">'
        '<button data-filter="all" class="active">全部</button>'
        '<button data-filter="ok">✅ 一致</button>'
        '<button data-filter="partial">🟡 部分</button>'
        '<button data-filter="missing">❌ 缺失</button>'
        '<button data-filter="na">➖ 不适用</button>'
        '<button data-filter="warn">⚠️ 同名不同义</button>'
        "</div>\n"
        "%s\n"
        "</main>\n"
        '<footer>由 <code>scripts/consistency_html.py</code> 生成 · 源文件 <code>CONSISTENCY.md</code> · '
        '<a href="https://github.com/shark2202/golang-anything">shark2202/golang-anything</a> · 源 SHA-256 <code>%s</code></footer>\n'
        "<script>%s</script>\n</body>\n</html>\n"
    ) % (
        esc(renderer.title),
        CSS,
        inline(renderer.title),
        source_hash,
        dashboard,
        toc,
        body,
        source_hash,
        JS,
    )
    return (
        out.replace('href="#evidence"', 'href="#%s"' % evidence_anchor)
        .replace('href="#checklist"', 'href="#%s"' % checklist_anchor)
    )


def main() -> int:
    if not SRC.exists():
        print("missing %s" % SRC, file=sys.stderr)
        return 1
    out = build()
    if "--check" in sys.argv:
        if not OUT.exists() or OUT.read_text(encoding="utf-8") != out:
            print("consistency.html 与 CONSISTENCY.md 不一致；运行 python3 scripts/consistency_html.py", file=sys.stderr)
            return 1
        print("consistency.html 已同步")
        return 0
    OUT.write_text(out, encoding="utf-8")
    print("wrote %s (%d bytes)" % (OUT, len(out.encode("utf-8"))))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
