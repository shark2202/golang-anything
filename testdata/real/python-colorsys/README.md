# CPython colorsys

官方 Python 案例：CPython 3.13 的 `Lib/colorsys.py`（PSF-2.0）。

- 单元：`src/colorsys_pkg/colorsys.py`
- Go 端口：`port.go`
- 浮点：`h = 2.0+rc-bc` 必须按 `(2.0+rc)-bc` 结合；写成 `2.0+(rc-bc)` 会在新输入上
  产生 1 ULP 差异（`fuzz --seed 1` 抓到过 7 条）。`fuzz` 是官方用例之外的固定回归。
- 说明：原函数没有类型注解，golang-anything 从函数体推断数值参数为
  `float64`；返回值保持 `any`（Python 元组跨语言为列表）。

复现：

```sh
golang-anything bridge testdata/real/python-colorsys src/colorsys_pkg/colorsys.py --out /tmp/colorsys
cp testdata/real/python-colorsys/port.go /tmp/colorsys/port.go
golang-anything record /tmp/colorsys --count 120
golang-anything diff /tmp/colorsys
golang-anything gate /tmp/colorsys
```
