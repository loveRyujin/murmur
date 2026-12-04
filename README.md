# Murmur

> *The quiet pulse of your machine — resting unobtrusively at the edge of your screen.*

**Murmur**（低语 / 脉音）是一款对标 macOS `exelban/stats` 的轻量级系统状态监控工具，基于 **Go 1.27** 与 **[Viva (`vivaui/viva` v0.6.10)](https://github.com/vivaui/viva)** 原生 GPU 渲染引擎（Windows Direct3D 11 / DirectComposition，macOS Metal）构建。MVP 已完成全链路实现，支持 **macOS 本机开发预览** 与 **Windows `CGO_ENABLED=0` 纯用户态单文件交叉编译**（零 UAC 弹窗、零内核驱动、零 WebView 运行时）。

## MVP 核心特性

- **任务栏动态单图标（4 种 32×32 纯像素微缩模式）**：支持「双柱微缩图 (`StyleBars`)」、「SDF 抗锯齿同心圆环 (`StyleRing`)」、「4×7 像素点阵双行负载 (`StyleTextLoad`)」与「5 字符栅格双行实时网速 (`StyleTextNet`)」一键切换；像素签名与悬停 Tooltip 独立脏检测，稳态无变化时跳过重绘与系统托盘 IPC；支持左键呼出锚定详情浮窗及右键原生菜单。
- **锚定托盘详情浮窗（`app.WindowPanel`）**：340×480 深色毛玻璃弹窗，自动锚定状态栏图标且不抢占全屏焦点；包含主机运行时长顶栏、CPU 60 秒面积曲线与多核迷你负载条、内存/Swap 进度条、活跃网卡实时速率与内网 IP、主分区容量与磁盘读写吞吐；浮窗关闭时 0 唤醒、0 GPU 提交。
- **无边框毛玻璃桌面组件（`app.WindowFrameless`）**：提供 CPU、内存、网络、磁盘 4 张可独立开关的常驻卡片（默认开启 CPU + 内存），支持 Windows 11 Mica / Acrylic 材质、隐藏任务栏与 `Alt+Tab`（`WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE`）、未锁定时拖拽防抖保存坐标、一键锁定鼠标穿透（`WS_EX_LAYERED | WS_EX_TRANSPARENT`）及兼容 Win11 24H2 的顶层置底与 Shell Owner 关联。
- **偏好设置、单实例与用户态自启**：原生设置窗口支持采样周期（250 ms–10 s）、托盘样式、挂件开关/位置重置、鼠标穿透及开机自启（Windows 写入纯用户态 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`）；配合 `singleinstance` 单实例锁与基于 `os.Root` 的原子 JSON 配置持久化。

## 架构总览

Murmur 严格遵守 Viva 主线程渲染纪律与 1 Hz 热路径零分配原则：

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
- [`internal/collector`](internal/collector) — CPU/内存/网络/磁盘探针（`gopsutil/v4` + Windows 原生 `kernel32!GetTickCount64`）、值类型 `Snapshot`、`SnapshotMailbox` 与 `RingBuffer`。
- [`internal/tray`](internal/tray) — 4×7 像素点阵字模、32×32 四模像素画笔与 Viva `StatusItem` 控制器。
- [`internal/ui/theme`](internal/ui/theme) — 负载分级色板、深色毛玻璃主题与零分配格式化工具。
- [`internal/ui/panel`](internal/ui/panel) — 锚定托盘详情浮窗（`WindowPanel`）。
- [`internal/ui/widget`](internal/ui/widget) — 4 张无边框毛玻璃桌面组件及管理器。
- [`internal/ui/settings`](internal/ui/settings) — 原生偏好设置窗口。
- [`internal/platform`](internal/platform) — 按 Build Tags 隔离的 Win32 窗口补丁、HKCU 自启及 macOS 预览适配。

## 构建、开发与验证

前置依赖：**Go 1.27+**（当前锁定 `go 1.27.3`）。

```bash
# macOS 本机运行预览
make dev-mac

# 使用 Viva dev 模式启动
make dev

# 交叉编译 Windows 单文件 GUI 程序 (build/murmur.exe)
make release-win

# 或通过 Viva CLI 构建并嵌入 Windows PE 版本资源（遵循 viva.toml）
go tool viva build --target windows --arch amd64

# 输出 Windows 二进制体积与主要包构成报告
make size-report

# 完整质量门禁（vet / fix / viva vet / test -race / test-purego / macOS & Windows 构建）
make check

# 本机与 Windows 目标静态检查（golangci-lint + viva vet）
make lint
make lint-win

# 全仓微基准与端到端 1 Hz 热路径压测
make bench

# 清理构建产物
make clean
```

## 性能与体积实测（MVP 验收基线）

### 1. Windows 单文件二进制体积（`windows/amd64`, `CGO_ENABLED=0`）

构建参数：`-trimpath -ldflags="-s -w -buildid= -H=windowsgui"`（不使用 UPX 等易触发 Windows Defender 误报的外部加壳工具）。

| 构建项 | 体积 | 说明 |
| :--- | :--- | :--- |
| 优化前基线 (`murmur.exe`) | `8,024,576 B` (`7.65 MiB`) | 含 `gopsutil/v4/host` 传递引入的 `process` / `regexp` |
| 优化后发布版 (`murmur.exe`) | **`7,817,728 B` (`7.46 MiB`)** | Windows 改用原生 `kernel32!GetTickCount64`，净减 `206,848 B` (`-2.58%`) |
| `go tool viva build` 版本 | `7,818,752 B` (`7.46 MiB`) | 附加 `1,024 B` Windows PE 版本资源（`viva.toml`） |

按未 strip `go tool nm -size` 落盘段（`T`/`R`/`D`）统计的体积构成：

| 构成部分 | 大小 | 占比 |
| :--- | :--- | :--- |
| Go 1.27 运行时、`pclntab` 与类型/函数元数据 | `4.26 MiB` | `57.4%` |
| Viva `v0.6.10` 纯 Go D3D11 / DirectComposition / 文本与 UI 栈 | `1.53 MiB` | `20.6%` |
| Go 标准库与 `gopsutil/v4` / `x/sys` / `go-winio` | `1.44 MiB` | `19.4%` |
| **Murmur 应用代码（`murmur/*`）** | **`194.3 KiB`** | **`2.6%`** |

> 说明：早期 `< 5 MB` 预估未计入 Go 1.27 运行时（含 `pclntab`/类型表 `4.26 MiB`）与纯 Go GPU 渲染栈（`1.53 MiB`）的固有基线；当前 `7.46 MiB` 为零外部依赖、零 WebView、无加壳条件下的真实单文件体积。

### 2. 热路径零分配与长时堆稳定性

测试环境：`Apple M5 Pro`（`darwin/arm64`），`go1.27.3`，全部 1 Hz 稳态路径通过 `testing.AllocsPerRun == 0` 门禁验证：

| 基准项 | 耗时 | 堆分配 |
| :--- | :--- | :--- |
| `BenchmarkPipeline1HzTick/TrayOnlyClosed`（端到端 1 Hz 闭环，仅托盘） | `126.4 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPipeline1HzTick/DefaultTwoWidgets`（默认 2 个桌面挂件） | `192.2 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPipeline1HzTick/AllSurfacesOpen`（浮窗 + 4 个挂件全开） | `418.5 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkSnapshotMailbox_PublishAndConsume` | `20.4 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkRingBuffer_Push` | `4.0 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPainter_RenderCacheHit/*`（托盘签名命中短路） | `23–32 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPainter_RenderPNGDirty/*`（托盘 32×32 重绘 + PNG 编码） | `13–38 µs/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkPanelApplySteadyState` / `BenchmarkPanelWarmPaint` | `128 ns/op` / `38.3 µs/op` | **`0 B/op`, `0 allocs/op`** |
| `BenchmarkManagerApply/AllFourOpenRollingTick` | `174.2 ns/op` | **`0 B/op`, `0 allocs/op`** |
| `TestPipelineSustainedHeapStability`（600 模拟 1 Hz 周期 = 10 分钟） | 稳态 & 持续变化负载 | **双 GC 后净存活堆增长 `~0 B`** |
