// VitalsGPUx: a small terminal dashboard for NVIDIA and Intel GPUs (built for a
// Quadro P2000 and an Arc Pro B50 on Unraid). NVIDIA cards are read with
// `nvidia-smi -q -x`; Intel cards are read from the xe kernel driver's sysfs and
// fdinfo files. No cgo or vendor libraries, so it builds as a single static binary.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"reflect"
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
	mock := flag.Bool("mock", false, "use simulated GPUs (a Quadro P2000 and an Arc Pro B50)")
	vendor := flag.String("vendor", "all", "which GPUs to show: all, nvidia, intel")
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
	deltas := false // whether a sample needs a previous one (Intel power and utilisation)
	switch {
	case *mock:
		src = newMockSource()
	case *file != "":
		src = fileSource{*file}
	default:
		ms := &multiSource{}
		wantNV := *vendor == "all" || *vendor == "nvidia"
		wantIntel := *vendor == "all" || *vendor == "intel"
		if wantIntel {
			ms.intel = newIntelSource()
		}
		if wantNV {
			// With -vendor all, skip NVIDIA quietly when nvidia-smi isn't installed.
			if _, err := exec.LookPath(*smi); err == nil || *vendor == "nvidia" || ms.intel == nil {
				ms.nv = smiSource{*smi}
			}
		}
		if ms.nv == nil && ms.intel == nil {
			fmt.Fprintf(os.Stderr, "no supported GPUs found (vendor %q)\n", *vendor)
			os.Exit(1)
		}
		deltas = ms.intel != nil
		src = ms
	}

	if *dump {
		if deltas {
			src.Sample()
			time.Sleep(time.Second)
		}
		snap, err := src.Sample()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		// Fill in command line, RSS and container, as the dashboard does.
		// (CPU % needs two samples, so it stays -1 here.)
		var procs []*Proc
		for gi := range snap.GPUs {
			for pi := range snap.GPUs[gi].Procs {
				procs = append(procs, &snap.GPUs[gi].Procs[pi])
			}
		}
		newProcSampler().Enrich(procs)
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
		g.Procs = append([]Proc(nil), g.Procs...)
		nanToMinusOne(reflect.ValueOf(&g).Elem())
		for j := range g.Procs {
			nanToMinusOne(reflect.ValueOf(&g.Procs[j]).Elem())
		}
		c.GPUs[i] = g
	}
	return &c
}

func nanToMinusOne(v reflect.Value) {
	for i := 0; i < v.NumField(); i++ {
		if f := v.Field(i); f.Kind() == reflect.Float64 && math.IsNaN(f.Float()) {
			f.SetFloat(-1)
		}
	}
}
