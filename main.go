// VitalsGPUx: a small terminal dashboard for NVIDIA GPUs (built for a Quadro P2000
// on Unraid). It polls `nvidia-smi -q -x`, so it needs no cgo or NVML bindings
// and builds as a single static binary.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// version is set at build time: -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	interval := flag.Duration("i", time.Second, "refresh interval (250ms, 500ms, 1s, 2s, 5s, 10s)")
	smi := flag.String("smi", "nvidia-smi", "path to nvidia-smi")
	file := flag.String("file", "", "read a saved `nvidia-smi -q -x` dump instead of running nvidia-smi")
	mock := flag.Bool("mock", false, "use simulated Quadro P2000 data")
	dump := flag.Bool("dump", false, "print one parsed sample as JSON and exit")
	color := flag.String("color", "auto", "colour mode: auto, truecolor, 256, 16")
	flag.BoolVar(&fahrenheit, "f", false, "show temperatures in °F")
	flag.Parse()
	if *showVersion {
		fmt.Println("vitalsgpux", version)
		return
	}
	setColorProfile(*color)

	var src Source
	switch {
	case *mock:
		src = newMockSource()
	case *file != "":
		src = fileSource{*file}
	default:
		src = smiSource{*smi}
	}

	if *dump {
		snap, err := src.Sample()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(jsonSafe(snap)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	p := tea.NewProgram(newModel(src, *interval), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// setColorProfile picks the terminal colour depth. Over SSH, TERM is often a
// plain "xterm", which makes auto-detection fall back to 16 colours and turns
// the dark grays teal. Default to 256 colours, or truecolor if advertised.
func setColorProfile(mode string) {
	p := termenv.ANSI256
	switch mode {
	case "truecolor", "24bit":
		p = termenv.TrueColor
	case "16":
		p = termenv.ANSI
	case "256":
	default:
		if ct := strings.ToLower(os.Getenv("COLORTERM")); ct == "truecolor" || ct == "24bit" {
			p = termenv.TrueColor
		}
	}
	lipgloss.SetColorProfile(p)
}

// jsonSafe replaces NaN (unknown) values with -1, since JSON has no NaN.
func jsonSafe(s *Snapshot) *Snapshot {
	c := *s
	c.GPUs = make([]GPU, len(s.GPUs))
	for i, g := range s.GPUs {
		for _, f := range []*float64{&g.Temp, &g.TempSlow, &g.FanPct, &g.PowerDraw, &g.PowerLimit, &g.UtilGPU,
			&g.UtilMem, &g.UtilEnc, &g.UtilDec, &g.MemUsedMiB, &g.MemTotalMiB, &g.ClkGfx, &g.ClkGfxMax,
			&g.ClkMem, &g.ClkMemMax, &g.ClkVideo, &g.ClkVideoMax, &g.PCIeGen, &g.PCIeGenMax, &g.PCIeWidth,
			&g.PCIeWidMax, &g.RxKBs, &g.TxKBs, &g.EncSessions, &g.EncFPS} {
			if math.IsNaN(*f) {
				*f = -1
			}
		}
		procs := make([]Proc, len(g.Procs))
		for j, p := range g.Procs {
			if math.IsNaN(p.UsedMiB) {
				p.UsedMiB = -1
			}
			if math.IsNaN(p.CPU) {
				p.CPU = -1
			}
			procs[j] = p
		}
		g.Procs = procs
		c.GPUs[i] = g
	}
	return &c
}
