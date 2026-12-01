package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ring is a fixed-size history buffer.
type ring struct {
	buf  []float64
	next int
	full bool
}

func newRing(n int) *ring { return &ring{buf: make([]float64, n)} }

func (r *ring) push(v float64) {
	r.buf[r.next] = v
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
}

// values returns the history oldest-first.
func (r *ring) values() []float64 {
	if !r.full {
		return append([]float64(nil), r.buf[:r.next]...)
	}
	return append(append([]float64(nil), r.buf[r.next:]...), r.buf[:r.next]...)
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

var partials = []string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}

// segmented switches bars between a smooth fill and LED-style cells.
var segmented = false

func hexRGB(c lipgloss.Color) (r, g, b float64) {
	var ri, gi, bi int
	fmt.Sscanf(strings.TrimPrefix(string(c), "#"), "%02x%02x%02x", &ri, &gi, &bi)
	return float64(ri), float64(gi), float64(bi)
}

func mix(a, b, t float64) float64 { return a + (b-a)*t }

// shade returns base lightened (t=0) through base (t=0.5) to darkened (t=1).
func shade(base lipgloss.Color, t float64) lipgloss.Color {
	r, g, b := hexRGB(base)
	if t < 0.5 {
		k := 0.45 * (1 - 2*t) // toward white
		r, g, b = mix(r, 255, k), mix(g, 255, k), mix(b, 255, k)
	} else {
		k := 0.55 * (2*t - 1) // toward black
		r, g, b = mix(r, 0, k), mix(g, 0, k), mix(b, 0, k)
	}
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", int(r+0.5), int(g+0.5), int(b+0.5)))
}

// gradient caches the per-cell colours for a (colour, width) pair.
var gradCache = map[string][]lipgloss.Color{}

func gradient(c lipgloss.Color, w int) []lipgloss.Color {
	key := fmt.Sprintf("%s/%d", c, w)
	if g, ok := gradCache[key]; ok {
		return g
	}
	g := make([]lipgloss.Color, w)
	for i := range g {
		t := 0.0
		if w > 1 {
			t = float64(i) / float64(w-1)
		}
		g[i] = shade(c, t)
	}
	gradCache[key] = g
	return g
}

// bar renders a horizontal meter whose fill runs light → dark from left to
// right. Smooth mode has 1/8-cell resolution on a dark track; segmented mode
// draws LED-style cells.
func bar(frac float64, w int, c lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	track := lipgloss.NewStyle().Background(cTrack)
	if segmented {
		track = lipgloss.NewStyle().Foreground(cTrack)
	}
	if math.IsNaN(frac) {
		if segmented {
			return track.Render(strings.Repeat("▉", w))
		}
		return track.Render(strings.Repeat(" ", w))
	}
	grad := gradient(c, w)
	var out strings.Builder
	used := 0
	if segmented {
		used = int(math.Round(clamp01(frac) * float64(w)))
		if used == 0 && frac > 0.005 {
			used = 1
		}
		for i := 0; i < used; i++ {
			out.WriteString(lipgloss.NewStyle().Foreground(grad[i]).Render("▉"))
		}
		if w-used > 0 {
			out.WriteString(track.Render(strings.Repeat("▉", w-used)))
		}
		return out.String()
	}
	e := int(math.Round(clamp01(frac) * float64(w*8)))
	full, rem := e/8, e%8
	for i := 0; i < full; i++ {
		out.WriteString(track.Foreground(grad[i]).Render("█"))
	}
	used = full
	if rem > 0 && full < w {
		out.WriteString(track.Foreground(grad[full]).Render(partials[rem]))
		used++
	}
	if w-used > 0 {
		out.WriteString(track.Render(strings.Repeat(" ", w-used)))
	}
	return out.String()
}

// brailleGraph renders a filled area chart (2 samples per cell, 4 dot rows per
// line), newest sample on the right. vals are 0..1 (NaN = no data).
// rowColor picks a colour for a line given its height fraction (1 = top).
func brailleGraph(vals []float64, w, h int, rowColor func(float64) lipgloss.Color) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	n := 2 * w
	if len(vals) > n {
		vals = vals[len(vals)-n:]
	}
	levels := make([]int, n)
	for i := range levels {
		levels[i] = -1
	}
	off := n - len(vals)
	for i, v := range vals {
		if math.IsNaN(v) {
			continue
		}
		l := int(math.Round(clamp01(v) * float64(4*h)))
		if l == 0 && v > 0.005 {
			l = 1
		}
		levels[off+i] = l
	}
	left := [4]rune{0x40, 0x04, 0x02, 0x01}  // bottom→top: dots 7,3,2,1
	right := [4]rune{0x80, 0x20, 0x10, 0x08} // dots 8,6,5,4
	dim := lipgloss.NewStyle().Foreground(cGrid)
	rows := make([]string, h)
	for r := 0; r < h; r++ {
		base := (h - 1 - r) * 4
		st := lipgloss.NewStyle().Foreground(rowColor(float64(h-r) / float64(h)))
		var out, run strings.Builder
		runDim := false
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if runDim {
				out.WriteString(dim.Render(run.String()))
			} else {
				out.WriteString(st.Render(run.String()))
			}
			run.Reset()
		}
		for c := 0; c < w; c++ {
			var bits rune
			for k := 0; k < 4; k++ {
				if levels[2*c] > base+k {
					bits |= left[k]
				}
				if levels[2*c+1] > base+k {
					bits |= right[k]
				}
			}
			ch, isDim := rune(0x2800+bits), false
			if bits == 0 {
				ch, isDim = ' ', true
				if r == h-1 {
					ch = '⣀' // baseline
				}
			}
			if isDim != runDim {
				flush()
				runDim = isDim
			}
			run.WriteRune(ch)
		}
		flush()
		rows[r] = out.String()
	}
	return rows
}
