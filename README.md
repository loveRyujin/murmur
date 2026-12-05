<div align="center">

<img src="assets/icon.png" width="80" alt="Murmur icon">

# Murmur

[![CI](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml)

简体中文 | [English](README.en.md)

</div>

Murmur 是一款轻量级系统监控工具，在任务栏图标、详情浮窗和桌面挂件中显示 CPU、内存、网络与磁盘状态。Windows 官方版为单文件程序，无需管理员权限即可运行。macOS 提供适用于 Apple Silicon 的预览版。

## 下载与安装

前往 [GitHub Releases](https://github.com/loveRyujin/murmur/releases) 下载发布包。

### Windows (`amd64` / `arm64`)

下载独立可执行文件 `murmur-windows-amd64.exe` 或 `murmur-windows-arm64.exe`。你也可以下载对应的 `murmur-windows-amd64.zip` 或 `murmur-windows-arm64.zip`，压缩包内同时包含 `LICENSE` 和 `README.md`。

直接运行可执行文件，无需安装程序、管理员权限弹窗或额外运行时。

### macOS (`arm64` 预览版，macOS 13+)

下载并解压 `murmur-macos-arm64-preview.zip`。

该预览版没有代码签名。如果 Gatekeeper 拦截首次启动，请在系统设置 > 隐私与安全性中允许运行，或用 `xattr` 清除隔离属性：

```bash
xattr -dr com.apple.quarantine Murmur.app
```

### 校验下载

使用发布页中的 `SHA256SUMS.txt` 校验文件哈希值。

## 图标样式

应用图标用于可执行文件与应用包：

<img src="assets/icon.png" width="64" alt="Murmur 应用图标">

任务栏支持四种 32x32 实时图标样式：

| 双柱 | 同心环 | 负载数字 | 实时网速 |
| :---: | :---: | :---: | :---: |
| <img src="assets/tray-bars.png" width="64" alt="双柱样式"> | <img src="assets/tray-ring.png" width="64" alt="同心环样式"> | <img src="assets/tray-load.png" width="64" alt="负载数字样式"> | <img src="assets/tray-net.png" width="64" alt="实时网速样式"> |
| 左右双柱显示 CPU 与内存占用 | 外环显示 CPU，内环显示内存 | 双行像素数字显示 CPU 与内存百分比 | 双行显示实时上传与下载网速 |

负载配色按使用率阈值切换：低于 70% 为正常色，70% 至 84% 为橙色警告，85% 及以上为红色严重。

## 开发者须知

安装 Go 1.27 及以上版本（`go.mod` 当前指定 `1.27.3`）。

| 命令 | 说明 |
| :--- | :--- |
| `make dev-mac` | 在 macOS 本机运行预览 |
| `make build-win` | 交叉编译 Windows `amd64` 目标 |
| `make release-win` | 构建 Windows 单文件发布版 |
| `make check` | 运行 vet、`go fix`、测试与双端构建 |
| `make lint` | 运行静态检查与 `golangci-lint` |

工作流与工程规范见 [AGENTS.md](AGENTS.md)。

## 许可证

Murmur 使用 [MIT 许可证](LICENSE)。
