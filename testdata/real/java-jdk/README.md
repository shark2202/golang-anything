# JDK 21 facade

官方 Java 案例：rust-anything 的 `java-jdk-rs` 所使用的 JDK 行为门面
`original/Jdk.java`（Apache-2.0 / MIT，随 rust-anything 仓库分发）。

- 单元：`src/main/java/com/example/jdk/Jdk.java`
- Go 端口：`port.go`
- 依赖：`port-go.mod` / `port-go.sum` 固定 `golang.org/x/text v0.22.0`。Java 的
  `toUpperCase(Locale.ROOT)` 是完整 Unicode 大小写映射（`ß` -> `SS`、`ﬄ` -> `FFL`），
  Go 的 `strings.ToUpper` 只做逐字符简单映射；`cases.Upper(language.Und)` 才是等价实现。

复现：

```sh
golang-anything bridge testdata/real/java-jdk src/main/java/com/example/jdk/Jdk.java --out /tmp/jdk
cp testdata/real/java-jdk/port.go /tmp/jdk/port.go
cp testdata/real/java-jdk/port-go.mod /tmp/jdk/go.mod
cp testdata/real/java-jdk/port-go.sum /tmp/jdk/go.sum
golang-anything record /tmp/jdk --count 120
golang-anything diff /tmp/jdk
golang-anything gate /tmp/jdk
```
