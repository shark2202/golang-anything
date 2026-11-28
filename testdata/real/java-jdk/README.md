# JDK 21 facade

官方 Java 案例：rust-anything 的 `java-jdk-rs` 所使用的 JDK 行为门面
`original/Jdk.java`（Apache-2.0 / MIT，随 rust-anything 仓库分发）。

- 单元：`src/main/java/com/example/jdk/Jdk.java`
- Go 端口：`port.go`

复现：

```sh
golang-anything bridge testdata/real/java-jdk src/main/java/com/example/jdk/Jdk.java --out /tmp/jdk
cp testdata/real/java-jdk/port.go /tmp/jdk/port.go
golang-anything record /tmp/jdk --count 120
golang-anything diff /tmp/jdk
golang-anything gate /tmp/jdk
```
