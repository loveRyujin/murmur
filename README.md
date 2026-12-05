# Murmur

[![CI](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml)

> *The quiet pulse of your machine — resting unobtrusively at the edge of your screen.*

**Murmur**（低语 / 脉音）是一款对标 macOS `exelban/stats` 的轻量级系统状态监控工具，基于 **Go 1.27** 与 **[Viva (`vivaui/viva` v0.6.10)](https://github.com/vivaui/viva)** 原生 GPU 渲染引擎（Windows Direct3D 11 / DirectComposition，macOS Metal）构建。MVP 已完成全链路实现，支持 **macOS 本机开发预览** 与 **Windows `CGO_ENABLED=0` 纯用户态单文件交叉编译**（零 UAC 弹窗、零内核驱动、零 WebView 运行时）。

## MVP 核心特性

- **任务栏动态单图标（4 种 32×32 纯像素微缩模式）**：支持「双柱微缩图 (`StyleBars`)」、「SDF 抗锯齿同心圆环 (`StyleRing`)」、「4×7 像素点阵双行负载 (`StyleTextLoad`)」与「5 字符栅格双行实时网速 (`StyleTextNet`)」一键切换；像素签名与悬停 Tooltip 独立脏检测，稳态无变化时跳过重绘与系统托盘 IPC；支持左键呼出锚定详情浮窗及右键原生菜单。
- **锚定托盘详情浮窗（`app.WindowPanel`）**：深色毛玻璃弹窗（Windows 11 Acrylic 材质），自动锚定状态栏图标且不抢占全屏焦点；包含主机运行时长顶栏、CPU 60 秒面积曲线与多核迷你负载条、内存/Swap 进度条、活跃网卡实时速率与内网 IP、主分区容量与磁盘读写吞吐；浮窗关闭时 0 唤醒、0 GPU 提交。
- **无边框透明磨砂桌面组件（`app.WindowFrameless`）**：提供 CPU、内存、网络、磁盘 4 张可独立开关的常驻卡片（默认开启 CPU + 内存），基于 DirectComposition / Metal 每像素透明合成渲染 R20 圆角半透明磨砂卡片（Windows 高对比度或关闭透明效果时自动切换纯色填充并保留圆角），支持隐藏任务栏与 `Alt+Tab`（`WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE`）、未锁定时拖拽防抖保存坐标、一键锁定鼠标穿透（`WS_EX_LAYERED | WS_EX_TRANSPARENT`）及兼容 Win11 24H2 的顶层置底与 Shell Owner 关联。
- **偏好设置、单实例与用户态自启**：原生设置窗口支持采样周期（250 ms–10 s）、托盘样式、挂件开关/位置重置、鼠标穿透及开机自启（Windows 写入纯用户态 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`）；配合 `singleinstance` 单实例锁与基于 `os.Root` 的原子 JSON 配置持久化。

## 架构总览

Murmur 严格遵守 Viva 主线程渲染纪律与 1 Hz UI 热路径零分配原则：

```text
后台 1 Hz Sampler (internal/collector)
  └─ SnapshotMailbox.Publish (0 alloc)
       └─ Hidden Keeper Invalidator.Invalidate() -> OnWake (主线程, 0 alloc)
            └─ MetricsStore.Ingest (60 点固定容量 RingBuffer, 0 alloc)
                 ├─ tray.Controller.Update   (脏签名短路, 0 alloc)
                 ├─ panel.Panel.Apply        (仅浮窗打开时更新, 0 alloc)
                 └─ widget.Manager.Apply     (仅已开启卡片更新, 0 alloc)
```

### 目录结构

- [`cmd/murmur`](cmd/murmur) — 精简入口、单实例锁、OS 主线程绑定与优雅退出。
- [`internal/app`](internal/app) — `Coordinator` 生命周期编排、`MetricsStore` 主线程历史缓冲与异步合并 `ConfigSaver`。
- [`internal/model`](internal/model) — 跨模块零依赖枚举契约（`TrayStyle`、`WidgetID`）。
- [`internal/config`](internal/config) — 默认配置、范围校验与 `os.Root` 原子 JSON 读写。
- [`internal/collector`](internal/collector) — CPU/内存/网络/磁盘探针（`gopsutil/v4`，Windows Uptime 委托 `internal/platform.HostUptime`）、值类型 `Snapshot`、`SnapshotMailbox` 与 `RingBuffer`。
- [`internal/tray`](internal/tray) — 4×7 像素点阵字模、32×32 四模像素画笔与 Viva `StatusItem` 控制器。
- [`internal/ui/theme`](internal/ui/theme) — 负载分级色板、深色毛玻璃主题与零分配格式化工具。
- [`internal/ui/panel`](internal/ui/panel) — 锚定托盘详情浮窗（`WindowPanel`）。
- [`internal/ui/widget`](internal/ui/widget) — 4 张无边框毛玻璃桌面组件及管理器。
- [`internal/ui/settings`](internal/ui/settings) — 原生偏好设置窗口。
- [`internal/platform`](internal/platform) — 按 Build Tags 隔离的 Win32 窗口补丁、原生 `kernel32!GetTickCount64` Uptime、HKCU 自启及 macOS 预览适配。
- [`assets/icon.png`](assets/icon.png) — 512×512 极简深色遥测柱状应用图标（由 `viva.toml` 在发布构建时自动生成多分辨率 Windows `.ico` 并嵌入 `.rsrc`）。

## 构建、开发与验证

前置依赖：**Go 1.27+**（当前锁定 `go 1.27.3`）。

```bash
# macOS 本机运行预览
make dev-mac

# 使用 Viva dev 模式启动
make dev

# 官方 Windows 单文件发布构建（遵循 viva.toml，嵌入多分辨率图标与 PE 版本信息）
make release-win

# 快速校验 Windows 纯 Go 交叉编译（CGO_ENABLED=0 go build ./...）
make build-win

# 输出 Windows 发布包体积与主要包构成报告
make size-report

# 完整质量门禁（vet / fix / viva vet / test -race / test-purego / test-allocs / 双端构建）
make check

# 单独运行无 -race 干扰的零分配与长时堆稳定门禁
make test-allocs

# 本机与 Windows 目标静态检查（golangci-lint + viva vet）
make lint
make lint-win

# 全仓微基准与端到端 1 Hz 热路径压测
make bench

# 清理构建产物
make clean
```

### CI 与自动化发布

- **持续集成（[`.github/workflows/ci.yml`](.github/workflows/ci.yml)）**：在每次 `main` 推送、PR 及手动触发（`workflow_dispatch`）时并行运行：
  - `verify-macos`：`gofmt`、`go mod tidy -diff`、`go vet`、`go fix -diff`、`go tool viva vet`、`go test -race -shuffle=on`（排除分配门禁）、纯 Go `CGO_ENABLED=0` 测试、无 `-race` 零分配与堆稳定门禁、`golangci-lint`、Darwin `govulncheck` 与主机编译。
  - `verify-windows`：原生 Windows Runner 执行真实 Win32 `CGO_ENABLED=0` 测试（含零分配与堆稳定门禁）、静态检查与 lint、Windows `amd64`/`arm64` 双架构 `go vet` 与依赖纯净校验（禁止引入 `gopsutil/v4/process` 与 `regexp`），并上传 `murmur-windows-amd64.exe` 预览构建产物供实机验证。
  - `security`：使用 `govulncheck` 扫描 Windows `amd64`/`arm64` 目标代码路径的已知漏洞。
- **多端发布（[`.github/workflows/release.yml`](.github/workflows/release.yml)）**：推送 `v*.*.*` 标签或手动触发 `workflow_dispatch`（指定已有标签）时校验标签提交位于 `origin/main` 历史且与 [`viva.toml`](viva.toml) `[app] version` 一致，固定提交 SHA 通过 Windows 与 macOS 门禁测试后自动构建并可重入发布 GitHub Release（含二进制模式 `SHA256SUMS.txt`；标签含 `-` 时自动标记为 Pre-release）：
  - **Windows 官方版（`amd64` / `arm64`）**：`CGO_ENABLED=0` 纯用户态单文件 `.exe` 及附带 `LICENSE`/`README.md` 的 `.zip`。
  - **macOS 预览版（Apple Silicon `arm64`，未签名）**：`murmur-macos-arm64-preview.zip`。
- **依赖自动更新（[`.github/dependabot.yml`](.github/dependabot.yml)）**：每周自动检查 Go 模块（合并 minor/patch 更新）与 GitHub Actions 版本。

## 资源预算与实测数据（MVP 验收基线）

### 1. 架构资源红线与验证状态

| 维度 | 架构目标预算 | 当前验证状态 |
| :--- | :--- | :--- |
| **常驻物理内存（RSS）** | 托盘单图标 + 2 个常驻桌面挂件 `< 30 MB` | Go 侧 600 周期（模拟 10 分钟）持续变化负载经 `runtime/metrics` 验证净存活堆增长 **`~0 B`**；**Windows 11 24H2 实机 RSS 与 DWM 显存/工作集验收待物理 Windows 主机实测** |
| **空闲后台 CPU** | 1 Hz 采样下静止平均 CPU 趋近 `0%`（`< 0.2%`） | UI 管线稳态单帧耗时 `< 0.5 µs` 且浮窗关闭时 0 重绘、托盘像素未变时 0 IPC；**Windows 11 24H2 实机空闲 CPU 采样待物理 Windows 主机实测** |
| **安全与权限边界** | 纯用户态、零 UAC 弹窗、零内核驱动、零 WebView | 已验证全链路 `CGO_ENABLED=0` 纯 Go 用户态 API（`HKCU` 自启 + 顶层 `HWND_BOTTOM` 置底 + `viva.toml` `scope = "user"`） |

### 2. Windows 单文件二进制体积（`windows/amd64`, `CGO_ENABLED=0`）

不使用 UPX 等易触发 Windows Defender 误报的外部加壳工具。

| 构建项 | 体积 | 说明 |
| :--- | :--- | :--- |
| 优化前基线（裸 `go build` strip） | `8,024,576 B` (`7.65 MiB`) | 含 `gopsutil/v4/host` 传递引入的 `process` / `regexp` |
| 优化后裸 `go build` strip（`-trimpath -ldflags="-s -w -buildid= -H=windowsgui"`） | `7,817,728 B` (`7.46 MiB`) | Windows 改用 `internal/platform.HostUptime`（`kernel32!GetTickCount64`），净减 `206,848 B`（`-2.58%`） |
| **官方发布版 `make release-win`（`go tool viva build --target windows --arch amd64`）** | **`7,862,784 B` (`7.50 MiB`)** | 含 `45,056 B` `.rsrc`（14 档 16–256px Windows `.ico` 图标 + PE 版本元数据） |

按未 strip `go tool nm -size`（`-trimpath -ldflags="-buildid= -H=windowsgui"`）落盘段（`T`/`R`/`D`）统计的体积构成：

| 构成部分 | 大小 | 占比 |
| :--- | :--- | :--- |
| Go 1.27 运行时、`pclntab` 与类型/函数元数据 | `4.26 MiB` | `57.4%` |
| Viva `v0.6.10` 纯 Go D3D11 / DirectComposition / 文本与 UI 栈 | `1.53 MiB` | `20.6%` |
| Go 标准库与 `gopsutil/v4` / `x/sys` / `go-winio` | `1.44 MiB` | `19.4%` |
| **Murmur 应用代码（`murmur/*`）** | **`194.3 KiB`** | **`2.6%`** |

> 说明：早期 `< 5 MB` 预估未计入 Go 1.27 运行时（含 `pclntab`/类型表 `4.26 MiB`）与纯 Go GPU 渲染栈（`1.53 MiB`）的固有基线；当前 `7.50 MiB` 为零外部依赖、零 WebView、无加壳且自带多分辨率图标与版本资源的真实单文件发布体积。

### 3. 1 Hz UI 数据流零分配与长时堆稳定性

测试环境：`Apple M5 Pro`（`darwin/arm64`），`go1.27.3`（下方 `ns/op` 为单次运行参考值；`0 allocs/op` 由无 `-race` 的 `make test-allocs` 强制门禁校验）。

> 说明：`BenchmarkPipeline1HzTick` 与 `TestPipeline1HzZeroAllocs` 覆盖 **UI 数据流闭环（不含 OS 探针系统调用）在稳态缓存文本帧下的 0 分配表现**；当展示文本实际变化时，`theme.StringIfChanged` 与托盘 Tooltip 缓存会按需分配短生命周期 Go 字符串，并由 `TestPipelineSustainedHeapStability` 验证在 600 个持续变化周期后经 GC 回收且净存活堆增长趋近 `0 B`。

| 基准 / 门禁项 | 单次参考耗时 | 堆分配 / 稳定性 |
| :--- | :--- | :--- |
| `BenchmarkPipeline1HzTick/TrayOnlyClosed`（仅托盘，浮窗与挂件全关） | `~126 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPipeline1HzTick/DefaultTwoWidgets`（默认 CPU + 内存 2 挂件） | `~192 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPipeline1HzTick/AllSurfacesOpen`（浮窗 + 4 挂件全开） | `~419 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkSnapshotMailbox_PublishAndConsume` | `~20 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkRingBuffer_Push` | `~4 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPainter_RenderCacheHit/*`（托盘签名命中短路） | `~23–32 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPainter_RenderPNGDirty/*`（托盘 32×32 重绘 + PNG 编码） | `~13–38 µs/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPanelApplySteadyState` / `BenchmarkPanelWarmPaint` | `~137 ns/op` / `~39.5 µs/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkManagerApply/AllFourOpenRollingTick` | `~183 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `TestPipelineSustainedHeapStability`（600 模拟 1 Hz 周期 = 10 分钟，覆盖三模式稳态与持续变化负载） | `runtime/metrics` 双 GC 采样 | **稳态 0 次托盘 IPC；持续变化负载净存活堆增长 `~0 B`** |

## 许可证

本项目基于 [MIT License](LICENSE) 开源。
