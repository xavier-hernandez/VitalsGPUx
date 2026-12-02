package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// One Dark-ish palette.
var (
	cFg      = lipgloss.Color("#abb2bf")
	cDim     = lipgloss.Color("#5c6370")
	cGrid    = lipgloss.Color("#3e4451")
	cBorder  = lipgloss.Color("#4b5263")
	cTrack   = lipgloss.Color("#303030") // dark gray bar background
	cBlue    = lipgloss.Color("#61afef")
	cGreen   = lipgloss.Color("#98c379")
	cYellow  = lipgloss.Color("#e5c07b")
	cRed     = lipgloss.Color("#e06c75")
	cCyan    = lipgloss.Color("#56b6c2")
	cMagenta = lipgloss.Color("#c678dd")
	cOrange  = lipgloss.Color("#d19a66")
)

// Per-metric colours: each meter row (and its history graph) gets its own hue,
// ordered so neighbouring rows contrast strongly.
var (
	mGPU   = lipgloss.Color("#5fafff") // blue
	mVRAM  = lipgloss.Color("#d787ff") // purple
	mMemBW = lipgloss.Color("#ff87af") // pink
	mEnc   = lipgloss.Color("#5fd7d7") // cyan
	mDec   = lipgloss.Color("#ffd75f") // yellow
	mPower = lipgloss.Color("#ff875f") // orange
	mTemp  = lipgloss.Color("#ff5f5f") // red
	mFan   = lipgloss.Color("#bcbcbc") // silver
	mGClk  = lipgloss.Color("#87d75f") // green
	mMClk  = lipgloss.Color("#00d7af") // teal
	mVClk  = lipgloss.Color("#afafff") // lavender
)

var intervals = []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}

const historyLen = 1024

func fg(c lipgloss.Color, s string) string { return lipgloss.NewStyle().Foreground(c).Render(s) }
func bold(c lipgloss.Color, s string) string {
	return lipgloss.NewStyle().Foreground(c).Bold(true).Render(s)
}

func levelColor(pct float64) lipgloss.Color {
	switch {
	case pct >= 80:
		return cRed
	case pct >= 50:
		return cYellow
	default:
		return cGreen
	}
}

func heatRow(f float64) lipgloss.Color { return levelColor(f * 100) }
func solid(c lipgloss.Color) func(float64) lipgloss.Color {
	return func(float64) lipgloss.Color { return c }
}

// ---- messages ----

type sampleMsg struct {
	snap   *Snapshot
	host   hostStats
	hostOK bool
	err    error
	took   time.Duration
}

type tickMsg struct{}

type gpuHist struct{ util, vram, enc, dec, pwr, temp *ring }

func newGPUHist() *gpuHist {
	return &gpuHist{newRing(historyLen), newRing(historyLen), newRing(historyLen), newRing(historyLen), newRing(historyLen), newRing(historyLen)}
}

// ---- model ----

type model struct {
	src    Source
	hostS  *hostSampler
	procS  *procSampler
	ivIdx  int
	snap   *Snapshot
	err    error
	took   time.Duration
	host   hostStats
	hostOK bool
	hist   map[string]*gpuHist
	sel    int
	paused bool
	graphs bool
	w, h   int
}

func newModel(src Source, interval time.Duration) *model {
	idx := 0
	for i, iv := range intervals { // closest preset at or below the requested interval
		if iv <= interval {
			idx = i
		}
	}
	return &model{src: src, hostS: newHostSampler(), procS: newProcSampler(), ivIdx: idx,
		hist: map[string]*gpuHist{}, graphs: true}
}

func (m *model) interval() time.Duration { return intervals[m.ivIdx] }

func (m *model) Init() tea.Cmd { return m.collect() }

func (m *model) collect() tea.Cmd {
	src, hs, ps := m.src, m.hostS, m.procS
	return func() tea.Msg {
		start := time.Now()
		snap, err := src.Sample()
		h, ok := hs.Sample()
		if snap != nil {
			var all []*Proc
			for gi := range snap.GPUs {
				for pi := range snap.GPUs[gi].Procs {
					all = append(all, &snap.GPUs[gi].Procs[pi])
				}
			}
			ps.Enrich(all)
		}
		return sampleMsg{snap: snap, host: h, hostOK: ok, err: err, took: time.Since(start)}
	}
}

func (m *model) tick() tea.Cmd {
	return tea.Tick(m.interval(), func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case "+", "=":
			if m.ivIdx < len(intervals)-1 {
				m.ivIdx++
			}
		case "-", "_":
			if m.ivIdx > 0 {
				m.ivIdx--
			}
		case "p", " ":
			m.paused = !m.paused
		case "g":
			m.graphs = !m.graphs
		case "b":
			segmented = !segmented
		case "f":
			fahrenheit = !fahrenheit
		case "tab":
			if m.snap != nil && len(m.snap.GPUs) > 0 {
				m.sel = (m.sel + 1) % len(m.snap.GPUs)
			}
		}
	case sampleMsg:
		m.err, m.took = msg.err, msg.took
		if msg.hostOK {
			m.host, m.hostOK = msg.host, true
		}
		if msg.snap != nil {
			m.snap = msg.snap
			for _, g := range msg.snap.GPUs {
				h := m.hist[g.BusID]
				if h == nil {
					h = newGPUHist()
					m.hist[g.BusID] = h
				}
				h.util.push(g.UtilGPU / 100)
				h.vram.push(g.MemPct() / 100)
				h.enc.push(either(g.UtilEnc, g.UtilVideo) / 100) // NVENC, or Intel video engines
				h.dec.push(either(g.UtilDec, g.UtilVEnh) / 100)  // NVDEC, or Intel video enhancement
				h.pwr.push(g.PowerPct() / 100)
				h.temp.push(g.Temp / 100)
			}
			if m.sel >= len(msg.snap.GPUs) {
				m.sel = 0
			}
		}
		return m, m.tick()
	case tickMsg:
		if m.paused {
			return m, m.tick()
		}
		return m, m.collect()
	}
	return m, nil
}

// ---- formatting helpers ----

func isNaN(v float64) bool { return math.IsNaN(v) }

// either returns a unless it is NaN, else b.
func either(a, b float64) float64 {
	if isNaN(a) {
		return b
	}
	return a
}

// tempScale is the temperature that fills the TEMP bar: the slowdown
// threshold when the card reports one, else 100°C.
func tempScale(g GPU) float64 {
	if g.TempSlow > 0 {
		return g.TempSlow
	}
	return 100
}

// fahrenheit switches temperature display units (values are stored in °C).
var fahrenheit = false

func tempStr(c float64) string {
	if isNaN(c) {
		return "n/a"
	}
	if fahrenheit {
		return fmt.Sprintf("%.0f°F", c*9/5+32)
	}
	return fmt.Sprintf("%.0f°C", c)
}

func pctStr(v float64) string {
	if isNaN(v) {
		return "n/a"
	}
	return fmt.Sprintf("%.0f%%", v)
}

func fmtMiB(v float64) string {
	switch {
	case isNaN(v):
		return "n/a"
	case v >= 1024:
		return fmt.Sprintf("%.1fG", v/1024)
	default:
		return fmt.Sprintf("%.0fM", v)
	}
}

func fmtBytes(b uint64) string {
	f := float64(b)
	switch {
	case f >= 1<<30:
		return fmt.Sprintf("%.1fG", f/(1<<30))
	case f >= 1<<20:
		return fmt.Sprintf("%.0fM", f/(1<<20))
	default:
		return fmt.Sprintf("%.0fK", f/(1<<10))
	}
}

func fmtRate(kb float64) string {
	switch {
	case isNaN(kb):
		return "n/a"
	case kb >= 1<<20:
		return fmt.Sprintf("%.2f GB/s", kb/(1<<20))
	case kb >= 1<<10:
		return fmt.Sprintf("%.1f MB/s", kb/(1<<10))
	default:
		return fmt.Sprintf("%.0f KB/s", kb)
	}
}

func numStr(v float64, format string) string {
	if isNaN(v) {
		return "n/a"
	}
	return fmt.Sprintf(format, v)
}

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

func fitRight(s string, w int) string {
	if lipgloss.Width(s) >= w {
		return fit(s, w)
	}
	return strings.Repeat(" ", w-lipgloss.Width(s)) + s
}

// box draws a rounded panel with the title embedded in the top border.
func box(title string, lines []string, w int) []string {
	if w < 8 {
		w = 8
	}
	iw := w - 4
	b := lipgloss.NewStyle().Foreground(cBorder)
	if lipgloss.Width(title) > w-6 {
		title = ansi.Truncate(title, w-6, "…")
	}
	tw := lipgloss.Width(title)
	out := []string{b.Render("╭─ ") + title + b.Render(" "+strings.Repeat("─", w-5-tw)+"╮")}
	for _, l := range lines {
		out = append(out, b.Render("│ ")+fit(l, iw)+b.Render(" │"))
	}
	return append(out, b.Render("╰"+strings.Repeat("─", w-2)+"╯"))
}

// ---- view ----

func (m *model) View() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	W := m.w
	lines := []string{m.header(W)}
	if m.snap == nil {
		msg := fg(cDim, "waiting for nvidia-smi…")
		if m.err != nil {
			msg = fg(cRed, m.err.Error())
		}
		lines = append(lines, box(bold(cBlue, "GPU"), []string{msg}, W)...)
		return strings.Join(clip(lines, m.h-1), "\n") + "\n" + m.footer(W)
	}
	if m.err != nil {
		lines = append(lines, fg(cRed, " ! "+m.err.Error()+" (showing last good sample)"))
	}
	if m.hostOK {
		lines = append(lines, m.hostBox(W)...)
	}
	for _, g := range m.snap.GPUs {
		lines = append(lines, m.gpuBox(g, W)...)
	}

	remaining := m.h - 1 - len(lines)
	if m.graphs && len(m.snap.GPUs) > 0 {
		lines = append(lines, m.graphBox(W, remaining-5)...)
	}
	remaining = m.h - 1 - len(lines)
	if remaining >= 4 {
		lines = append(lines, m.procBox(W, remaining)...)
	}
	lines = clip(lines, m.h-1)
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n") + "\n" + m.footer(W)
}

func clip(lines []string, n int) []string {
	if n < 0 {
		n = 0
	}
	if len(lines) > n {
		return lines[:n]
	}
	return lines
}

func (m *model) header(W int) string {
	left := bold(cBlue, "VitalsGPUx") + fg(cDim, " "+version)
	if m.hostS.hostname != "" {
		left += "  " + fg(cFg, m.hostS.hostname)
	}
	if m.snap != nil {
		left += fg(cDim, fmt.Sprintf("  %d device(s)", len(m.snap.GPUs)))
		if m.snap.Driver != "" {
			left += fg(cDim, "  nvidia ") + fg(cFg, m.snap.Driver)
		}
		if m.snap.CUDA != "" {
			left += fg(cDim, "  CUDA ") + fg(cFg, m.snap.CUDA)
		}
		if m.snap.XeKernel != "" {
			left += fg(cDim, "  xe ") + fg(cFg, m.snap.XeKernel)
		}
	}
	right := time.Now().Format("2006-01-02 15:04:05")
	if m.paused {
		right = bold(cYellow, "PAUSED") + "  " + right
	}
	return fit(left, W-lipgloss.Width(right)-1) + " " + right
}

func (m *model) footer(W int) string {
	k := func(key, desc string) string { return bold(cBlue, key) + " " + fg(cDim, desc) + "  " }
	left := " " + k("q", "quit") + k("+/-", "interval") + k("p", "pause") + k("g", "graphs") + k("b", "bar style") + k("f", "°C/°F")
	if m.snap != nil && len(m.snap.GPUs) > 1 {
		left += k("tab", "gpu")
	}
	right := fg(cDim, "every ") + fg(cFg, m.interval().String()) + fg(cDim, fmt.Sprintf("  sample %dms ", m.took.Milliseconds()))
	return fit(left, W-lipgloss.Width(right)) + right
}

func (m *model) hostBox(W int) []string {
	h := m.host
	iw := W - 4
	memPct := 0.0
	if h.MemTotal > 0 {
		memPct = float64(h.MemUsed) / float64(h.MemTotal) * 100
	}
	cpuTxt := fitRight(pctStr(h.CPU), 5)
	memTxt := fitRight(fmtBytes(h.MemUsed)+"/"+fmtBytes(h.MemTotal), 12)
	load := fg(cDim, "load ") + fmt.Sprintf("%.2f %.2f %.2f", h.Load[0], h.Load[1], h.Load[2])
	swap := ""
	if h.SwapTotal > 0 {
		swap = fg(cDim, "  swp ") + fmtBytes(h.SwapUsed)
	}
	fixed := 4 + 1 + 5 + 6 + 1 + 12 + 2 + lipgloss.Width(load) + lipgloss.Width(swap)
	bw := (iw - fixed) / 2
	if bw < 4 {
		bw = 4
	}
	line := fg(cDim, "CPU ") + bar(h.CPU/100, bw, levelColor(h.CPU)) + " " + fg(levelColor(h.CPU), cpuTxt) +
		fg(cDim, "  MEM ") + bar(memPct/100, bw, mVRAM) + " " + memTxt + swap + "  " + load
	title := bold(cBlue, "HOST") + fg(cDim, fmt.Sprintf(" %d threads", h.Cores))
	return box(title, []string{line}, W)
}

func pstateColor(p string) lipgloss.Color {
	switch p {
	case "P0", "P1", "P2":
		return cGreen
	case "P3", "P4", "P5":
		return cYellow
	default:
		return cDim
	}
}

func throttleStr(r []string) string {
	if len(r) == 0 {
		return fg(cGreen, "none")
	}
	parts := make([]string, len(r))
	for i, s := range r {
		c := cYellow
		switch {
		case strings.Contains(s, "thermal"), strings.HasPrefix(s, "hw_"), s == "prochot", strings.HasPrefix(s, "vr_"):
			c = cRed
		case s == "gpu_idle", strings.Contains(s, "clocks_setting"):
			c = cDim
		}
		parts[i] = fg(c, s)
	}
	return strings.Join(parts, fg(cDim, ", "))
}

func (m *model) gpuBox(g GPU, W int) []string {
	iw := W - 4
	kv := func(k, v string) string { return fg(cDim, fmt.Sprintf("%-9s", k)) + v }
	mx := func(cur, max float64, f string) string {
		s := fg(cFg, numStr(cur, f))
		if !isNaN(max) {
			s += fg(cDim, " (max "+numStr(max, f)+")")
		}
		return s
	}
	intel := g.Vendor == vendorIntel
	tf := g.Temp / tempScale(g)

	temp := fg(levelColor(tf*100), tempStr(g.Temp))
	if !isNaN(g.MemTemp) {
		temp += fg(cDim, "  vram ") + fg(cFg, tempStr(g.MemTemp))
	}
	if !isNaN(g.TempSlow) {
		temp += fg(cDim, "  slowdown "+tempStr(g.TempSlow))
	}
	fan := fg(cFg, pctStr(g.FanPct))
	if isNaN(g.FanPct) && !isNaN(g.FanRPM) {
		fan = fg(cFg, numStr(g.FanRPM, "%.0f RPM"))
	}
	state := g.PState
	if state == "" {
		state = "n/a"
	}
	stateColor := pstateColor(g.PState)
	if intel && strings.HasPrefix(g.PState, "C0") {
		stateColor = cGreen
	}
	left := []string{
		kv("State", bold(stateColor, state)),
		kv("Bus", fg(cFg, g.BusID)),
		kv("Temp", temp),
		kv("Fan", fan),
		kv("Power", fg(cFg, numStr(g.PowerDraw, "%.1f W"))+fg(cDim, " / "+numStr(g.PowerLimit, "%.0f W"))),
		kv("PCIe", "Gen "+mx(g.PCIeGen, g.PCIeGenMax, "%.0f")),
		kv("Lanes", mx(g.PCIeWidth, g.PCIeWidMax, "x%.0f")),
	}
	if intel {
		media := fg(cDim, "idle")
		if g.UtilVideo > 0 || g.UtilVEnh > 0 {
			media = fg(cCyan, fmt.Sprintf("video %.0f%%  enhance %.0f%%", g.UtilVideo, g.UtilVEnh))
		}
		left = append(left, kv("Media", media))
	} else {
		nvenc := fg(cDim, "idle")
		if g.EncSessions > 0 {
			nvenc = fg(cCyan, fmt.Sprintf("%.0f session(s)  %.0f fps", g.EncSessions, g.EncFPS))
		}
		left = append(left,
			kv("PCIe RX", fg(cFg, fmtRate(g.RxKBs))),
			kv("PCIe TX", fg(cFg, fmtRate(g.TxKBs))),
			kv("NVENC", nvenc))
	}
	left = append(left, kv("Throttle", throttleStr(g.Throttle)))

	const lw, sw = 6, 17
	meter := func(label string, frac float64, c lipgloss.Color, suffix string, w int) string {
		bw := w - lw - 1 - sw
		return fg(c, fmt.Sprintf("%-*s", lw, label)) + bar(frac, bw, c) + " " + fit(suffix, sw)
	}
	pc := func(v float64) string { return fg(levelColor(v), fitRight(pctStr(v), 4)) }
	clk := func(cur, max float64) (float64, string) {
		f := math.NaN()
		if max > 0 {
			f = cur / max
		}
		return f, fitRight(numStr(cur, "%.0f"), 4) + fg(cDim, " / "+numStr(max, "%.0f")+" MHz")
	}
	right := func(w int) []string {
		gf, gs := clk(g.ClkGfx, g.ClkGfxMax)
		mf, ms := clk(g.ClkMem, g.ClkMemMax)
		vf, vs := clk(g.ClkVideo, g.ClkVideoMax)
		vram := meter("VRAM", g.MemPct()/100, mVRAM, pc(g.MemPct())+fg(cDim, "  "+fmtMiB(g.MemUsedMiB)+"/"+fmtMiB(g.MemTotalMiB)), w)
		power := meter("POWER", g.PowerPct()/100, mPower, pc(g.PowerPct())+fg(cDim, "  "+numStr(g.PowerDraw, "%.1fW")), w)
		tempM := meter("TEMP", tf, mTemp, fg(levelColor(tf*100), fitRight(tempStr(g.Temp), 5)), w)
		if intel {
			// The fan has no known maximum on Intel, so its bar stays empty and
			// the RPM is shown as text.
			return []string{
				meter("GPU", g.UtilGPU/100, mGPU, pc(g.UtilGPU)+fg(cDim, "  3D/compute"), w),
				vram,
				meter("VIDEO", g.UtilVideo/100, mEnc, pc(g.UtilVideo)+fg(cDim, "  enc/dec"), w),
				meter("VENH", g.UtilVEnh/100, mDec, pc(g.UtilVEnh)+fg(cDim, "  scale/tone"), w),
				meter("COPY", g.UtilCopy/100, mMemBW, pc(g.UtilCopy), w),
				power,
				tempM,
				meter("FAN", math.NaN(), mFan, fitRight(numStr(g.FanRPM, "%.0f"), 4)+fg(cDim, " RPM"), w),
				meter("GCLK", gf, mGClk, gs, w),
				meter("MEDIA", vf, mVClk, vs, w),
			}
		}
		return []string{
			meter("GPU", g.UtilGPU/100, mGPU, pc(g.UtilGPU), w),
			vram,
			meter("MEMBW", g.UtilMem/100, mMemBW, pc(g.UtilMem), w),
			meter("ENC", g.UtilEnc/100, mEnc, pc(g.UtilEnc), w),
			meter("DEC", g.UtilDec/100, mDec, pc(g.UtilDec), w),
			power,
			tempM,
			meter("FAN", g.FanPct/100, mFan, pc(g.FanPct), w),
			meter("GCLK", gf, mGClk, gs, w),
			meter("MCLK", mf, mMClk, ms, w),
			meter("VCLK", vf, mVClk, vs, w),
		}
	}

	var body []string
	const leftW = 38
	if iw >= 80 {
		rw := iw - leftW - 3
		r := right(rw)
		sep := fg(cGrid, " │ ")
		for i := 0; i < max(len(r), len(left)); i++ {
			l, rr := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(r) {
				rr = r[i]
			}
			body = append(body, fit(l, leftW)+sep+rr)
		}
	} else {
		body = append(right(iw), left...)
	}
	title := bold(cBlue, fmt.Sprintf("GPU%d", g.Index)) + " " + bold(cFg, g.Name)
	return box(title, body, W)
}

func (m *model) graphBox(W, avail int) []string {
	if m.sel >= len(m.snap.GPUs) {
		return nil
	}
	g := m.snap.GPUs[m.sel]
	h := m.hist[g.BusID]
	if h == nil {
		return nil
	}
	iw := W - 4
	cols := 2
	if iw >= 120 {
		cols = 3
	}
	rows := 6 / cols
	gh := (avail-2)/rows - 1
	if gh > 8 {
		gh = 8
	}
	if gh < 1 {
		return nil
	}
	type spec struct {
		name  string
		r     *ring
		color func(float64) lipgloss.Color
		cur   string
		peak  func(float64) string // formats a normalised (0..1) peak
	}
	pctPeak := func(v float64) string { return numStr(v*100, "%.0f%%") }
	specs := []spec{
		{"GPU util", h.util, solid(mGPU), pctStr(g.UtilGPU), pctPeak},
		{"VRAM", h.vram, solid(mVRAM), fmtMiB(g.MemUsedMiB) + " " + pctStr(g.MemPct()), pctPeak},
		{"Encoder", h.enc, solid(mEnc), pctStr(g.UtilEnc), pctPeak},
		{"Decoder", h.dec, solid(mDec), pctStr(g.UtilDec), pctPeak},
	}
	if g.Vendor == vendorIntel {
		specs[2] = spec{"Video", h.enc, solid(mEnc), pctStr(g.UtilVideo), pctPeak}
		specs[3] = spec{"Video enhance", h.dec, solid(mDec), pctStr(g.UtilVEnh), pctPeak}
	}
	specs = append(specs, []spec{
		{"Power", h.pwr, solid(mPower), numStr(g.PowerDraw, "%.1f W"),
			func(v float64) string { return numStr(v*g.PowerLimit, "%.1f W") }},
		{"Temp", h.temp, solid(mTemp), tempStr(g.Temp),
			func(v float64) string { return tempStr(v * 100) }},
	}...)
	gap := 3
	gw := (iw - gap*(cols-1)) / cols
	var body []string
	for r := 0; r < rows; r++ {
		blocks := make([][]string, cols)
		for c := 0; c < cols; c++ {
			s := specs[r*cols+c]
			vals := s.r.values()
			peak := math.NaN()
			for _, v := range vals[max(0, len(vals)-2*gw):] {
				if !isNaN(v) && (isNaN(peak) || v > peak) {
					peak = v
				}
			}
			label := bold(s.color(1), s.name)
			info := fg(cFg, s.cur) + fg(cDim, "  peak "+s.peak(peak))
			head := fit(label, gw-lipgloss.Width(info)) + info
			blocks[c] = append([]string{fit(head, gw)}, brailleGraph(vals, gw, gh, s.color)...)
		}
		for i := 0; i < gh+1; i++ {
			parts := make([]string, cols)
			for c := range blocks {
				parts[c] = fit(blocks[c][i], gw)
			}
			body = append(body, strings.Join(parts, strings.Repeat(" ", gap)))
		}
	}
	span := time.Duration(2*gw) * m.interval()
	title := bold(cBlue, "HISTORY") + fg(cDim, fmt.Sprintf(" GPU%d  last %s", g.Index, span.Round(time.Second)))
	return box(title, body, W)
}

func (m *model) procBox(W, height int) []string {
	type row struct {
		gpu int
		p   Proc
	}
	var rows []row
	for _, g := range m.snap.GPUs {
		for _, p := range g.Procs {
			rows = append(rows, row{g.Index, p})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].p.UsedMiB > rows[j].p.UsedMiB })

	iw := W - 4
	hdr := fmt.Sprintf("%-3s %7s %-4s %-14s %8s %5s %6s %7s  %s", "GPU", "PID", "TYPE", "CONTAINER", "GPU-MEM", "%GPU", "%CPU", "RSS", "COMMAND")
	body := []string{bold(cBlue, fit(hdr, iw))}
	maxRows := height - 3
	if len(rows) == 0 {
		body = append(body, fg(cDim, "no processes are using the GPU"))
	}
	for i, r := range rows {
		if i >= maxRows {
			break
		}
		if i == maxRows-1 && len(rows) > maxRows {
			body = append(body, fg(cDim, fmt.Sprintf("… %d more", len(rows)-i)))
			break
		}
		p := r.p
		cmd := p.Cmd
		if cmd == "" {
			cmd = p.Name
		}
		cont := p.Container
		if cont == "" {
			cont = "-"
		}
		rss := "-"
		if p.RSS > 0 {
			rss = fmtBytes(p.RSS)
		}
		gpuPct := "-" // NVIDIA doesn't report per-process utilisation in nvidia-smi -q
		if !isNaN(p.GPUUtil) {
			gpuPct = fg(levelColor(p.GPUUtil), fmt.Sprintf("%.0f", p.GPUUtil))
		}
		line := fmt.Sprintf("%-3d %7d %-4s ", r.gpu, p.PID, p.Type) +
			fg(cCyan, fit(cont, 14)) + " " +
			fg(cMagenta, fitRight(fmtMiB(p.UsedMiB), 8)) + " " +
			fitRight(gpuPct, 5) + " " +
			fitRight(numStr(p.CPU, "%.1f"), 6) + " " +
			fitRight(rss, 7) + "  " + fg(cFg, cmd)
		body = append(body, line)
	}
	for len(body) < height-2 {
		body = append(body, "")
	}
	title := bold(cBlue, "PROCESSES") + fg(cDim, fmt.Sprintf(" %d", len(rows)))
	return box(title, body, W)
}
