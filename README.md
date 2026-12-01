# VitalsGPUx

A terminal dashboard for NVIDIA GPUs, built for a Quadro P2000 on Unraid. It is in the style of nvitop and amdtop.

It polls `nvidia-smi -q -x` and needs no cgo or NVML bindings, so it builds as a single static binary.

![VitalsGPUx on Unraid with two idle Quadro P2000 cards, in °F with LED-style bars](docs/screenshot.png)

**GPU panel:** P-state, temperature (with slowdown threshold), fan, power draw/limit, PCIe gen and lanes (current/max), PCIe RX/TX, NVENC sessions/fps, and active throttle reasons. It also has meters for GPU, VRAM, memory bandwidth, ENC, DEC, power, temp, fan, and graphics/memory/video clocks.

**History:** braille graphs for GPU util, VRAM, encoder, decoder, power, and temp.

**Processes:** GPU memory per process. On Linux, each process also gets its full command line, CPU %, RSS, and **Docker container name** (resolved from the cgroup), so you can see which of Plex, Jellyfin, or Tdarr is transcoding.

**Host:** CPU %, memory, swap, and load average (Linux only).

**Multiple GPUs:** each card gets its own panel. Press `tab` to choose which card's history is graphed.

**Display options:** each meter row has its own colour, and bars shade from light to dark across their width. You can switch between smooth and LED-segment bars, and between °C and °F.

## Requirements

**To run**

- **An NVIDIA GPU.** AMD and Intel GPUs are not supported, because VitalsGPUx reads everything from `nvidia-smi`.
- **The NVIDIA driver, including `nvidia-smi`.** On Unraid, install the **Nvidia Driver** plugin from Community Applications. On other Linux systems and on Windows, the standard NVIDIA driver includes `nvidia-smi`. If it isn't on your `PATH`, pass `-smi /path/to/nvidia-smi`.
  - Pascal cards (such as the Quadro P2000) are last supported by the **580** driver series. Don't upgrade to 590 or later.
- **A binary built for your OS and CPU.** `dist/vitalsgpux-linux-amd64` is for 64-bit Intel/AMD Linux only. For other systems, see [Build](#build).
- **A terminal** with UTF-8, at least 256 colours, and a font that includes Braille characters (used by the history graphs). Windows Terminal, iTerm2, kitty, and most modern terminals work.

**Not required:** the CUDA toolkit, the Go runtime, or any shared libraries. The CUDA version in the header is what the driver supports; VitalsGPUx doesn't use CUDA itself.

**Optional**

- **Linux `/proc`,** for the host CPU/memory panel and for each GPU process's command line, CPU %, and RSS. On Windows these are hidden or left blank.
- **The `docker` CLI,** to show container names in the process list. Without it, VitalsGPUx shows a short container ID.
- **Root, or membership in the `docker` group,** so VitalsGPUx can read every process and run `docker ps`. On Unraid, you're already root.
- **Persistence mode** (`nvidia-smi -pm 1`), if each sample is slow. The `sample` time is shown in the footer.
- **Running on the host.** If you run VitalsGPUx inside a container, the container needs NVIDIA GPU access and `--pid=host` for the process details to work.

Some fields show `n/a` on cards that don't report them. For example, many GeForce cards don't report fan speed, and datacenter cards have no NVENC.

**To build from source:** Go (see the version in `go.mod`).

## Build

```sh
# Unraid (static linux/amd64 binary)
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/vitalsgpux-linux-amd64 .
```

On Windows PowerShell, run `./build.ps1`.

To build for other systems, change `GOOS`/`GOARCH`. For example, `GOOS=linux GOARCH=arm64` builds for ARM Linux, and `GOOS=windows GOARCH=amd64` builds a Windows `.exe`.

## Install on Unraid

```sh
scp dist/vitalsgpux-linux-amd64 root@tower:/boot/extra/vitalsgpux   # /boot survives reboots
ssh root@tower
cp /boot/extra/vitalsgpux /usr/local/bin/vitalsgpux && chmod +x /usr/local/bin/vitalsgpux
vitalsgpux
```

See [Requirements](#requirements). In short, install the **Nvidia Driver** plugin, and if each sample is slow, enable persistence mode with `nvidia-smi -pm 1`.

Unraid rebuilds `/usr/local/bin` at every boot. To reinstall VitalsGPUx automatically, add this line to `/boot/config/go`:

```sh
cp /boot/extra/vitalsgpux /usr/local/bin/vitalsgpux && chmod +x /usr/local/bin/vitalsgpux
```

To upgrade, copy the new binary to `/boot/extra/vitalsgpux` and run the `cp` line again.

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
vitalsgpux -mock              # simulated P2000 (UI testing without the card)
vitalsgpux -dump              # print one parsed sample as JSON (-1 = unavailable)
vitalsgpux -file dump.xml     # replay a saved `nvidia-smi -q -x` output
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
