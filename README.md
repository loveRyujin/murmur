<div align="center">

<img src="assets/icon.png" width="80" alt="Murmur icon">

# Murmur

[![CI](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml)

简体中文 | [English](README.en.md)

</div>

Murmur 是一款轻量级系统监控工具。任务栏图标显示 CPU、内存或网速。详情浮窗显示 CPU、GPU、内存、网络、磁盘和电池（如有）。单个桌面挂件支持紧凑竖卡和超薄横条两种形态，可在 **偏好设置** 中通过总开关控制显示、自由勾选 CPU、GPU（含显存占比）、内存、网络和磁盘指标，并支持鼠标穿透锁定。

GPU 视图显示显卡核心数、分引擎负载、专用显存占比（或统一内存活跃占用），并在 Windows 上提供按需采样的显存占用进程排行。

Murmur 支持在详情浮窗、桌面挂件和 **偏好设置** 中切换自动（跟随系统）、深色和浅色主题，支持简体中文与英文实时切换，以及 `B/s` 或 `bps` 网速单位。你可以在多 GPU 与多磁盘分区中选择监控目标，也可以手动锁定网卡。Windows 官方版为单文件程序，无需管理员权限或内核驱动。macOS 预览版支持 Apple Silicon。

## 下载与安装

在 [GitHub Releases](https://github.com/loveRyujin/murmur/releases) 获取发布包与 `SHA256SUMS.txt`。

### Windows (`amd64` / `arm64`)

下载独立可执行文件 `murmur-windows-amd64.exe` 或 `murmur-windows-arm64.exe`。你也可以下载 `murmur-windows-amd64.zip` 或 `murmur-windows-arm64.zip`，每个压缩包内包含 `murmur.exe`、`LICENSE` 和 `README.md`。

直接运行可执行文件，无需安装程序、管理员权限弹窗或额外运行时。

Windows 构建版没有代码签名。如果 Microsoft Defender SmartScreen 拦截首次启动，请点击 **更多信息**，再点击 **仍要运行**。

### macOS (`arm64` 预览版，macOS 13+)

下载并解压 `murmur-macos-arm64-preview.zip`。

该预览版没有代码签名。如果 Gatekeeper 拦截首次启动，请在 **系统设置 > 隐私与安全性** 中允许运行，或用 `xattr` 清除隔离属性：

```bash
xattr -dr com.apple.quarantine Murmur.app
```

在包含 `Murmur.app` 的目录中运行该命令，或改为传入 `Murmur.app` 的完整路径。

### 校验下载

将下载文件的哈希值与 `SHA256SUMS.txt` 进行比对。

## 图标样式

右键点击任务栏图标，或在 **偏好设置** 中切换样式。

| 双柱 | 同心环 | 负载数字 | 实时网速 |
| :---: | :---: | :---: | :---: |
| <img src="assets/tray-bars.png" width="64" alt="双柱样式"> | <img src="assets/tray-ring.png" width="64" alt="同心环样式"> | <img src="assets/tray-load.png" width="64" alt="负载数字样式"> | <img src="assets/tray-net.png" width="64" alt="实时网速样式"> |
| 左右双柱显示 CPU 与内存占用 | 外环显示 CPU，内环显示内存 | 双行像素数字显示 CPU 与内存百分比 | 双行显示实时上传与下载网速 |

在 5 字符的 **实时网速** 图标中，`B/s` 使用大写 `K/M/G`，`bps` 使用小写 `k/m/g`。

任务栏负载配色按四舍五入后的百分比切换：

- 低于 70%：正常色
- 70% 至 84%（四舍五入）：橙色警告
- 85% 及以上（四舍五入）：红色严重

## 开发者须知

安装 Go 1.27 及以上版本（`go.mod` 当前指定 `1.27.3`）。

| 命令 | 说明 |
| :--- | :--- |
| `make run` | 在本机运行 Murmur |
| `make build` | 构建当前平台的全部包 |
| `make build-win` | 构建 Windows `amd64` 目标（`CGO_ENABLED=0`） |
| `make release-win` | 构建 Windows 单文件发布版 |
| `make check` | 运行 vet、`go fix`、`viva vet`、测试以及当前平台和 Windows 构建 |
| `make lint` | 运行静态检查与 `golangci-lint` |

在 Windows 上，GNU `make` 支持 `cmd.exe` 或 POSIX Shell（如 Git Bash、MSYS2；不支持 `SHELL=pwsh.exe`），其中 `make size-report` 需要 POSIX Shell。若本机已安装 `gcc`，可通过 `make test CGO_ENABLED=1 TEST_FLAGS="-race -v"` 运行竞态检测。

如果没有安装 GNU `make`，可以直接运行 Go 命令，例如 `CGO_ENABLED=0 go test ./...` 和 `go tool viva build --target windows --arch amd64 -o build/murmur.exe`。

工作流与工程规范见 [AGENTS.md](AGENTS.md)。

## 许可证

Murmur 使用 [MIT 许可证](LICENSE)。
