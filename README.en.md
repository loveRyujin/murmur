<div align="center">

<img src="assets/icon.png" width="80" alt="Murmur icon">

# Murmur

[![CI](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/loveRyujin/murmur/actions/workflows/ci.yml)

[简体中文](README.md) | English

</div>

Murmur is a lightweight system monitor that shows CPU, memory, network, and disk status in the taskbar icon, detail panel, and desktop widgets. Official Windows releases ship as a single file that runs without administrator rights. A preview build also runs on Apple Silicon Macs.

## Download and install

Download release packages from the [GitHub Releases](https://github.com/loveRyujin/murmur/releases) page.

### Windows (`amd64` / `arm64`)

Download `murmur-windows-amd64.exe` or `murmur-windows-arm64.exe` as a standalone file. You can also download `murmur-windows-amd64.zip` or `murmur-windows-arm64.zip`, which include `LICENSE` and `README.md`.

Run the executable directly without an installer, administrator prompt, or extra runtime.

### macOS (`arm64` preview, macOS 13+)

Download and unzip `murmur-macos-arm64-preview.zip`.

This preview build has no code signature. If Gatekeeper blocks first launch, allow Murmur in System Settings > Privacy & Security, or clear its quarantine flag:

```bash
xattr -dr com.apple.quarantine Murmur.app
```

### Download check

Compare your file hash against `SHA256SUMS.txt` from the release page.

## Icon styles

Murmur uses this icon for the executable and app bundle:

<img src="assets/icon.png" width="64" alt="Murmur app icon">

The taskbar icon supports four live 32x32 styles:

| Bars | Ring | Load | Network |
| :---: | :---: | :---: | :---: |
| <img src="assets/tray-bars.png" width="64" alt="Bars style"> | <img src="assets/tray-ring.png" width="64" alt="Ring style"> | <img src="assets/tray-load.png" width="64" alt="Load style"> | <img src="assets/tray-net.png" width="64" alt="Network style"> |
| Vertical CPU and memory bars | Outer CPU ring and inner memory ring | Two-line CPU and memory percentages | Two-line upload and download rates |

Load indicators use normal colors below 70%, orange warning at 70% to 84%, and red critical at 85% or higher.

## Developer guide

Install Go 1.27 or later (`go.mod` specifies `1.27.3`).

| Command | Action |
| :--- | :--- |
| `make dev-mac` | Run the macOS preview locally |
| `make build-win` | Cross-compile for Windows `amd64` |
| `make release-win` | Build the single-file Windows release binary |
| `make check` | Run vet, `go fix`, tests, and macOS and Windows builds |
| `make lint` | Run static checks and `golangci-lint` |

Read [AGENTS.md](AGENTS.md) for workflow rules and engineering standards.

## License

Murmur uses the [MIT License](LICENSE).
