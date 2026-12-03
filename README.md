# Murmur

> *The quiet pulse of your machine — resting unobtrusively at the edge of your screen.*

**Murmur**（低语 / 脉音）是一款对标 macOS `exelban/stats` 的 Windows 轻量级系统状态监控工具，基于 **Go** 与 **[Viva (`vivaui/viva`)](https://github.com/vivaui/viva)** 原生 GPU 渲染引擎构建。

## 核心特性规划

- **任务栏动态单图标（4 种微缩视图）**：支持「双柱微缩图」、「SDF 抗锯齿同心圆环」、「双行负载百分比（CPU/MEM）」与「双行实时网速（`↑上传 / ↓下载`）」一键切换，左键呼出原生锚定详情浮窗。
- **无边框毛玻璃桌面组件**：支持 Windows 11 Mica / Acrylic 原生材质、隐藏任务栏图标、一键锁定鼠标穿透及兼容 Win11 24H2 的桌面底层驻留。
- **静默如初的资源纪律**：无 WebView 运行时开销，图表热重绘 **0 堆内存分配（Zero-Allocation）**，常驻内存 `< 30 MB`，静止开销趋近 `0%`，MVP 纯用户态运行零驱动报毒。
