# 容器验证

## Linux（macOS Docker 可用）

```sh
# 默认用仓库父目录作为 rust-anything 参考检出；也可显式指定干净的 5.1.0 副本：
RUST_ANYTHING_ROOT=/path/to/rust-anything-e38671a ./scripts/docker-verify.sh
```

镜像包含 Go、Python、Node、JDK、Ruby、GCC；运行：

- `verify_acceptance.py`（A1–A11）
- `verify_substitutability.py`（SUB*）

注意：

- 宿主源码以只读方式挂载到 `/src`，容器内生成文件会写回宿主工作树。
- Docker Desktop/Colima 需开启足够内存；官方 JDK 测试需要 JDK。
- `scripts/docker-verify.sh` 用 `--privileged` 启动：bwrap 的 user/pid/ipc namespace
  在默认容器权限下会被拒绝，A3 的 `--sandbox` 测试会红；GitHub 的 Linux CI 是裸机，不受影响。
- Node ffi-napi/JNA 依赖若容器内缺少，会按检查器规则跳过；CI 仍以 macOS/Windows 原生为准。

## Windows

macOS 上的 Docker Desktop 不能运行 Windows 容器。可选：

1. 使用 `windows-latest` GitHub Actions（推荐，已有 `windows` job）。
2. 使用 Windows VM（Parallels/UTM/QEMU）跑 `scripts/verify_acceptance.py`。
3. Wine 只能覆盖部分 .exe，不覆盖 c-shared DLL 的 MSVC/Windows 运行时，不能替代原生 Windows。

不要把交叉编译 `GOOS=windows` 当成 Windows 运行时证据。
