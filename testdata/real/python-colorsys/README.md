# CPython colorsys

官方 Python 案例：CPython 3.13 的 `Lib/colorsys.py`（PSF-2.0）。

- 单元：`src/colorsys_pkg/colorsys.py`
- Go 端口：`port.go`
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
