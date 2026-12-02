# VitalsGPUx

> **Disclaimer**: Portions (or all) of this codebase were AI-generated ("vibe-coded" with Claude) for rapid prototyping. It is provided "as is" without warranty of any kind. Please review the code and test thoroughly in a safe environment before relying on it.

> **Developer Disclaimer**: It works on my machine, hasn't been rigorously audited, and may contain creative edge cases. Review before running in production!


A terminal dashboard for NVIDIA and Intel GPUs, built for a Quadro P2000 and an Arc Pro B50 on Unraid. It is in the style of nvitop and amdtop.

NVIDIA cards are read with `nvidia-smi -q -x`. Intel cards (Battlemage and newer, on the Linux `xe` driver) are read straight from the kernel. It needs no cgo or vendor libraries, so it builds as a single static binary.

![VitalsGPUx on Unraid with two idle Quadro P2000 cards, in °F with LED-style bars](docs/screenshot.png)

**GPU panel:** P-state, temperature (with slowdown threshold), fan, power draw/limit, PCIe gen and lanes (current/max), PCIe RX/TX, NVENC sessions/fps, and active throttle reasons. It also has meters for GPU, VRAM, memory bandwidth, ENC, DEC, power, temp, fan, and graphics/memory/video clocks.

**History:** braille graphs for GPU util, VRAM, encoder, decoder, power, and temp.

**Processes:** GPU memory per process. On Linux, each process also gets its full command line, CPU %, RSS, and **Docker container name** (resolved from the cgroup), so you can see which of Plex, Jellyfin, or Tdarr is transcoding.

**Host:** CPU %, memory, swap, and load average (Linux only).

**Intel GPUs:** Arc cards on the `xe` driver (such as the Arc Pro B50) get their own panel. It shows GT state, temperature (GPU and VRAM), fan RPM, power draw/cap, PCIe gen and lanes, and throttle reasons. Meters cover 3D/compute, VRAM, the video engines (encode/decode), video enhancement (scaling/tone mapping), copy, power, temperature, and graphics and media clocks. The process list adds each process's GPU % and VRAM. Intel doesn't report PCIe RX/TX, memory clock or encoder sessions, so those aren't shown.

**Multiple GPUs:** each card gets its own panel, and NVIDIA and Intel cards can be mixed. Press `tab` to choose which card's history is graphed.

**Display options:** each meter row has its own colour, and bars shade from light to dark across their width. You can switch between smooth and LED-segment bars, and between °C and °F.

## Download

Download a binary for your system from the [latest release](https://github.com/xavier-hernandez/VitalsGPUx/releases/latest):

| System | File |
|---|---|
| Unraid, or 64-bit Intel/AMD Linux | [`vitalsgpux-linux-amd64`](https://github.com/xavier-hernandez/VitalsGPUx/releases/latest/download/vitalsgpux-linux-amd64) |
| 64-bit ARM Linux (e.g. Ampere Altra or Grace servers) | [`vitalsgpux-linux-arm64`](https://github.com/xavier-hernandez/VitalsGPUx/releases/latest/download/vitalsgpux-linux-arm64) |
| Windows (NVIDIA only) | [`vitalsgpux-windows-amd64.exe`](https://github.com/xavier-hernandez/VitalsGPUx/releases/latest/download/vitalsgpux-windows-amd64.exe) |

Each release also has a `checksums.txt` file. To verify a download, run `sha256sum -c checksums.txt --ignore-missing`.

If you have Go, you can install it with `go install` instead:

```sh
go install github.com/xavier-hernandez/VitalsGPUx@latest   # installs as "VitalsGPUx" in ~/go/bin
```

## Requirements

**To run**

- **An NVIDIA GPU, an Intel GPU on the `xe` driver, or both.** AMD GPUs are not supported.
- **For NVIDIA: the NVIDIA driver, including `nvidia-smi`.** On Unraid, install the **Nvidia Driver** plugin from Community Applications. On other Linux systems and on Windows, the standard NVIDIA driver includes `nvidia-smi`. If it isn't on your `PATH`, pass `-smi /path/to/nvidia-smi`.
  - Pascal cards (such as the Quadro P2000) are last supported by the **580** driver series. Don't upgrade to 590 or later.
- **For Intel: Linux with the `xe` kernel driver.** Battlemage cards (Arc B580/B570, Arc Pro B50/B60) need kernel 6.12 or later. Newer kernels report more: fan speed, VRAM temperature and per-process engine use are all present on kernel 6.18. Nothing extra needs installing, not even `intel_gpu_top`. Check that the card uses `xe` with `basename $(readlink /sys/class/drm/card0/device/driver)`, picking the card number that matches.
  - Alchemist cards (Arc A-series) use the older `i915` driver by default and aren't supported.
  - Monitoring keeps the card awake, so it won't drop into its deepest idle power state while VitalsGPUx is running. The same is true of `intel_gpu_top`.
- **A binary for your OS and CPU.** See [Download](#download), or [Build](#build) one yourself.
- **A terminal** with UTF-8, at least 256 colours, and a font that includes Braille characters (used by the history graphs). Windows Terminal, iTerm2, kitty, and most modern terminals work.

**Not required:** the CUDA toolkit, the Go runtime, or any shared libraries. The CUDA version in the header is what the driver supports; VitalsGPUx doesn't use CUDA itself.

**Optional**

- **Linux `/proc`,** for the host CPU/memory panel and for each GPU process's command line, CPU %, and RSS. On Windows these are hidden or left blank.
- **The `docker` CLI,** to show container names in the process list. Without it, VitalsGPUx shows a short container ID.
- **Root, or membership in the `docker` group,** so VitalsGPUx can read every process and run `docker ps`. On Unraid, you're already root. For Intel cards, root is also needed to see total VRAM usage and other users' GPU processes.
- **Persistence mode** (`nvidia-smi -pm 1`), if each NVIDIA sample is slow. The `sample` time is shown in the footer.
- **Running on the host.** If you run VitalsGPUx inside a container, it needs `--pid=host` for the process details to work, plus NVIDIA GPU access (for NVIDIA) or `/dev/dri` and the host's `/sys` (for Intel).

Some fields show `n/a` on cards that don't report them. For example, many GeForce cards don't report fan speed, datacenter cards have no NVENC, and Intel cards don't report PCIe RX/TX.

**To build from source:** Go (see the version in `go.mod`).

## Build

```sh
# Unraid (static linux/amd64 binary)
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=dev" -o dist/vitalsgpux-linux-amd64 .
```

On Windows PowerShell, run `./build.ps1`.

To build for other systems, change `GOOS`/`GOARCH`. For example, `GOOS=linux GOARCH=arm64` builds for ARM Linux, and `GOOS=windows GOARCH=amd64` builds a Windows `.exe`.

### Releasing

Pushing a version tag starts the [release workflow](.github/workflows/release.yml):

```sh
git tag v0.1.0
git push origin v0.1.0
```

The workflow runs the tests, builds the three binaries with the tag stamped in (`vitalsgpux -version`), and publishes a GitHub Release with the binaries and `checksums.txt` attached. If `docs/release-notes/<tag>.md` exists, it becomes the release notes. Otherwise GitHub generates notes from the commits.

## Install on Unraid

Run these on the Unraid server:

```sh
wget -O /boot/extra/vitalsgpux https://github.com/xavier-hernandez/VitalsGPUx/releases/latest/download/vitalsgpux-linux-amd64   # /boot survives reboots
cp /boot/extra/vitalsgpux /usr/local/bin/vitalsgpux && chmod +x /usr/local/bin/vitalsgpux
vitalsgpux
```

If you built it yourself, copy it over instead: `scp dist/vitalsgpux-linux-amd64 root@tower:/boot/extra/vitalsgpux`.

See [Requirements](#requirements). In short, install the **Nvidia Driver** plugin, and if each sample is slow, enable persistence mode with `nvidia-smi -pm 1`.

Unraid rebuilds `/usr/local/bin` at every boot. To reinstall VitalsGPUx automatically, add this line to `/boot/config/go`:

```sh
cp /boot/extra/vitalsgpux /usr/local/bin/vitalsgpux && chmod +x /usr/local/bin/vitalsgpux
```

To upgrade, run the `wget` and `cp` lines again. Check which version you have with `vitalsgpux -version`.

## Uninstall

```sh
rm -f /usr/local/bin/vitalsgpux /boot/extra/vitalsgpux
```

Also remove the `cp` line from `/boot/config/go` if you added it.

Versions before the rename were called `gputop`. If you installed one, remove it too:

```sh
rm -f /usr/local/bin/gputop /boot/extra/gputop
```

## Usage

```
vitalsgpux                    # run with defaults (refresh every 1s, °C)
vitalsgpux -i 2s              # refresh interval: 250ms, 500ms, 1s, 2s, 5s, 10s
vitalsgpux -f                 # start with temperatures in °F
vitalsgpux -color truecolor   # colour depth: auto (256, or truecolor if COLORTERM says so), truecolor, 256, 16
vitalsgpux -smi /path/to/nvidia-smi
vitalsgpux -vendor intel      # only show some GPUs: all (default), nvidia, intel
vitalsgpux -mock              # simulated P2000 and Arc Pro B50 (UI testing without the cards)
vitalsgpux -dump              # print one parsed sample as JSON (-1 = unavailable)
vitalsgpux -file dump.xml     # replay a saved `nvidia-smi -q -x` output
vitalsgpux -version           # print the version
```

| Key | Action |
|---|---|
| `q` / `Esc` | quit |
| `+` / `-` | slower / faster refresh |
| `p` / space | pause |
| `g` | show / hide history graphs |
| `b` | switch bars between smooth and LED segments |
| `f` | switch °C / °F |
| `tab` | choose which GPU's history is graphed |

If colours look wrong over SSH (for example, teal bar backgrounds), your terminal is probably reporting only 16 colours. Try `-color 256` or `-color truecolor`.

## Test

```sh
go test ./...
VITALSGPUX_SHOW=1 go test -run TestRender -v   # print rendered frames
```

## License

MIT. See [LICENSE](LICENSE).
