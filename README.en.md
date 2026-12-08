<div align="center">

<img src="assets/icon.png" width="80" alt="Murmur icon">

# Murmur

[![CI](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml)

[简体中文](README.md) | English

</div>

Murmur is a lightweight system monitor. The taskbar icon shows CPU, memory, or network speed. The detail panel shows CPU, GPU, memory, network, disk, and battery (when present). A single desktop widget shows selected CPU, GPU (with VRAM percentage), memory, network, and disk metrics in Compact Card or Slim Bar layout. Use **Preferences** to show or hide the widget, switch layouts, pick visible metrics, or lock it for click-through.

GPU views show core count, engine load, dedicated VRAM percentage (or active unified memory), and on-demand top VRAM processes on Windows.

Murmur supports System, Dark, and Light themes across the detail panel, desktop widget, and **Preferences**. You can switch between Simplified Chinese and English live and choose `B/s` or `bps` rate units. You can also select from multiple GPUs and disk volumes, or lock a network adapter manually. The official Windows release is a single file that runs without administrator rights or kernel drivers. A preview build runs on Apple Silicon Macs.

## Download and install

Get release packages and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/loveRyujin/murmur/releases).

### Windows (`amd64` / `arm64`)

Download `murmur-windows-amd64.exe` or `murmur-windows-arm64.exe` as a standalone file. You can also download `murmur-windows-amd64.zip` or `murmur-windows-arm64.zip`, which each contain `murmur.exe`, `LICENSE`, and `README.md`.

Run the executable directly without an installer, administrator prompt, or extra runtime.

Windows builds have no code signature. If Microsoft Defender SmartScreen blocks first launch, select **More info** and then **Run anyway**.

### macOS (`arm64` preview, macOS 13+)

Download and unzip `murmur-macos-arm64-preview.zip`.

This preview build has no code signature. If Gatekeeper blocks first launch, allow Murmur in **System Settings > Privacy & Security**, or clear its quarantine flag:

```bash
xattr -dr com.apple.quarantine Murmur.app
```

Run this command in the folder that contains `Murmur.app`, or pass the full path to `Murmur.app`.

### Checksum

Compare your file hash against `SHA256SUMS.txt`.

## Icon styles

Right-click the taskbar icon or open **Preferences** to switch styles.

| Dual Bars | Concentric Rings | CPU / Memory % | Network Speed |
| :---: | :---: | :---: | :---: |
| <img src="assets/tray-bars.png" width="64" alt="Dual Bars style"> | <img src="assets/tray-ring.png" width="64" alt="Concentric Rings style"> | <img src="assets/tray-load.png" width="64" alt="CPU / Memory % style"> | <img src="assets/tray-net.png" width="64" alt="Network Speed style"> |
| Vertical CPU and memory bars | Outer CPU ring and inner memory ring | Two-line CPU and memory percentages | Two-line upload and download rates |

In the 5-character **Network Speed** icon, `B/s` uses uppercase `K/M/G` and `bps` uses lowercase `k/m/g`.

Taskbar load colors use rounded percentages:

- Below 70%: normal color
- 70% to 84% (rounded): orange warning
- 85% or higher (rounded): red critical

## Developer guide

Install Go 1.27 or later (`go.mod` specifies `1.27.3`).

| Command | Action |
| :--- | :--- |
| `make run` | Run Murmur on the current platform |
| `make build` | Build all packages for the current platform |
| `make build-win` | Build for Windows `amd64` (`CGO_ENABLED=0`) |
| `make release-win` | Build the single-file Windows release binary |
| `make check` | Run vet, `go fix`, `viva vet`, tests, and host and Windows builds |
| `make lint` | Run static checks and `golangci-lint` |

On Windows, GNU `make` supports `cmd.exe` or a POSIX shell such as Git Bash or MSYS2 (not `SHELL=pwsh.exe`). The `make size-report` target requires a POSIX shell on Windows. With `gcc` installed, run `make test CGO_ENABLED=1 TEST_FLAGS="-race -v"` for race detection.

Without GNU `make`, run Go commands directly, such as `CGO_ENABLED=0 go test ./...` and `go tool viva build --target windows --arch amd64 -o build/murmur.exe`.

Read [AGENTS.md](AGENTS.md) for workflow rules and engineering standards.

## License

Murmur uses the [MIT License](LICENSE).
