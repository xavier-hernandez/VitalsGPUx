package main

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Intel GPUs driven by the Linux xe kernel driver (Battlemage, Lunar Lake and
// newer). Everything comes from the kernel: sysfs for clocks, power, temps and
// PCIe; DRM fdinfo for per-process engine usage and VRAM.

// Known PCI device IDs; anything else shows as "Intel GPU (0xNNNN)".
var intelNames = map[string]string{
	"0xe202": "Intel Arc B-series (BMG-G21)",
	"0xe20b": "Intel Arc B580",
	"0xe20c": "Intel Arc B570",
	"0xe211": "Intel Arc Pro B60",
	"0xe212": "Intel Arc Pro B50",
}

// xe engine classes reported in fdinfo.
var xeEngines = []string{"rcs", "ccs", "bcs", "vcs", "vecs"}

type xeCard struct {
	dev     string // resolved sysfs PCI device dir
	bus     string // 0000:12:00.0
	name    string
	render  string // /dev/dri/renderD128
	linkDev string // sysfs dir that reports the real PCIe slot link
	gt      string // tile0/gt0 (render/compute GT)
	mediaGT string // tile0/gt1 (media GT), if present
	hwmon   string

	prevEnergy   float64 // µJ
	prevEnergyAt time.Time
}

type xeClientKey struct{ pdev, id string }

type xeClientPrev struct {
	cycles, total map[string]uint64
}

type intelSource struct {
	cards  []*xeCard
	prev   map[xeClientKey]xeClientPrev
	kernel string
	self   int
}

// newIntelSource returns nil when there are no xe GPUs.
func newIntelSource() *intelSource {
	cards := findXeCards("/sys/class/drm")
	if len(cards) == 0 {
		return nil
	}
	return &intelSource{
		cards:  cards,
		prev:   map[xeClientKey]xeClientPrev{},
		kernel: readTrim("/proc/sys/kernel/osrelease"),
		self:   os.Getpid(),
	}
}

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readFloat(path string) float64 {
	return num(readTrim(path))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func findXeCards(drm string) []*xeCard {
	matches, _ := filepath.Glob(filepath.Join(drm, "card[0-9]*"))
	var cards []*xeCard
	for _, c := range matches {
		if strings.Contains(filepath.Base(c), "-") { // connectors like card0-DP-1
			continue
		}
		drv, err := filepath.EvalSymlinks(filepath.Join(c, "device", "driver"))
		if err != nil || filepath.Base(drv) != "xe" {
			continue
		}
		dev, err := filepath.EvalSymlinks(filepath.Join(c, "device"))
		if err != nil {
			continue
		}
		id := readTrim(filepath.Join(dev, "device"))
		name, ok := intelNames[id]
		if !ok {
			name = fmt.Sprintf("Intel GPU (%s)", id)
		}
		card := &xeCard{dev: dev, bus: filepath.Base(dev), name: name, linkDev: pcieLinkDev(dev)}
		if r, _ := filepath.Glob(filepath.Join(dev, "drm", "renderD*")); len(r) > 0 {
			card.render = "/dev/dri/" + filepath.Base(r[0])
		}
		card.gt = filepath.Join(dev, "tile0", "gt0")
		if g1 := filepath.Join(dev, "tile0", "gt1"); exists(filepath.Join(g1, "freq0")) {
			card.mediaGT = g1
		}
		if h, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*")); len(h) > 0 {
			card.hwmon = h[0]
		}
		cards = append(cards, card)
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].bus < cards[j].bus })
	return cards
}

// pcieLinkDev finds where the real slot link is reported. Discrete Arc cards
// sit behind an Intel PCIe switch inside the card, and the GPU function itself
// reports the internal link. Walk up through Intel bridges, stopping below the
// root port (whose parent is the host bridge and has no vendor file).
func pcieLinkDev(dev string) string {
	cur := dev
	for {
		parent := filepath.Dir(cur)
		grand := filepath.Dir(parent)
		if !exists(filepath.Join(parent, "vendor")) || !exists(filepath.Join(grand, "vendor")) {
			return cur
		}
		if readTrim(filepath.Join(parent, "vendor")) != "0x8086" ||
			!strings.HasPrefix(readTrim(filepath.Join(parent, "class")), "0x0604") {
			return cur
		}
		cur = parent
	}
}

// pcieGen converts a link speed like "16.0 GT/s PCIe" to a generation number.
func pcieGen(speed string) float64 {
	switch gt := num(speed); {
	case math.IsNaN(gt):
		return math.NaN()
	case gt >= 64:
		return 6
	case gt >= 32:
		return 5
	case gt >= 16:
		return 4
	case gt >= 8:
		return 3
	case gt >= 5:
		return 2
	default:
		return 1
	}
}

// hwmonLabels maps label text ("card", "pkg", "vram") to the sensor file prefix
// ("energy1", "temp2", ...).
func hwmonLabels(dir string) map[string]string {
	out := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*_label"))
	for _, f := range files {
		prefix := strings.TrimSuffix(filepath.Base(f), "_label")
		kind := strings.TrimRight(prefix, "0123456789")
		out[kind+":"+strings.ToLower(readTrim(f))] = prefix
	}
	return out
}

func (s *intelSource) Sample() (*Snapshot, error) {
	now := time.Now()
	clients := scanXeClients(s.self)
	next := map[xeClientKey]xeClientPrev{}
	snap := &Snapshot{Time: now, XeKernel: s.kernel}
	for _, c := range s.cards {
		g := c.sample(now)
		engine := map[string]float64{}
		procs := map[int]*Proc{}
		var order []int
		for _, cl := range clients {
			if cl.pdev != c.bus {
				continue
			}
			key := xeClientKey{cl.pdev, cl.id}
			next[key] = xeClientPrev{cl.cycles, cl.total}
			pr := procs[cl.pid]
			if pr == nil {
				pr = &Proc{PID: cl.pid, Type: "-", Name: cl.comm, CPU: math.NaN(), GPUUtil: 0}
				procs[cl.pid] = pr
				order = append(order, cl.pid)
			}
			pr.UsedMiB += float64(cl.vram) / (1 << 20)
			prev, ok := s.prev[key]
			if !ok {
				continue
			}
			best, bestEng := 0.0, ""
			for _, e := range xeEngines {
				dt := float64(cl.total[e]) - float64(prev.total[e])
				dc := float64(cl.cycles[e]) - float64(prev.cycles[e])
				if dt <= 0 || dc < 0 {
					continue
				}
				capacity := cl.capacity[e]
				if capacity <= 0 {
					capacity = 1
				}
				u := dc / dt / capacity
				engine[e] += u
				if u > best {
					best, bestEng = u, e
				}
			}
			if best*100 > pr.GPUUtil {
				pr.GPUUtil = math.Min(100, best*100)
				pr.Type = map[string]string{"rcs": "G", "ccs": "C", "bcs": "B", "vcs": "V", "vecs": "V"}[bestEng]
			}
		}
		pct := func(e string) float64 { return math.Min(100, engine[e]*100) }
		g.UtilGPU = math.Max(pct("rcs"), pct("ccs"))
		g.UtilCopy = pct("bcs")
		g.UtilVideo = pct("vcs")
		g.UtilVEnh = pct("vecs")
		if math.IsNaN(g.MemUsedMiB) && len(procs) > 0 { // no ioctl access: sum what clients report
			g.MemUsedMiB = 0
			for _, p := range procs {
				g.MemUsedMiB += p.UsedMiB
			}
		}
		for _, pid := range order {
			g.Procs = append(g.Procs, *procs[pid])
		}
		snap.GPUs = append(snap.GPUs, g)
	}
	s.prev = next
	return snap, nil
}

func (c *xeCard) sample(now time.Time) GPU {
	g := nanGPU()
	g.Vendor, g.Name, g.BusID = vendorIntel, c.name, c.bus

	freq := filepath.Join(c.gt, "freq0")
	g.ClkGfx = readFloat(filepath.Join(freq, "act_freq"))
	g.ClkGfxMax = readFloat(filepath.Join(freq, "rp0_freq"))
	if c.mediaGT != "" {
		g.ClkVideo = readFloat(filepath.Join(c.mediaGT, "freq0", "act_freq"))
		g.ClkVideoMax = readFloat(filepath.Join(c.mediaGT, "freq0", "rp0_freq"))
	}
	switch st := readTrim(filepath.Join(c.gt, "gtidle", "idle_status")); {
	case strings.Contains(st, "c6"):
		g.PState = "C6 idle"
	case strings.Contains(st, "c0"):
		g.PState = "C0 active"
	}
	reasons, _ := filepath.Glob(filepath.Join(freq, "throttle", "reason_*"))
	g.Throttle = []string{}
	for _, r := range reasons {
		if readTrim(r) == "1" {
			n := strings.TrimPrefix(filepath.Base(r), "reason_")
			if strings.HasPrefix(n, "pl") {
				n = "power_" + n
			}
			g.Throttle = append(g.Throttle, n)
		}
	}

	g.PCIeGen = pcieGen(readTrim(filepath.Join(c.linkDev, "current_link_speed")))
	g.PCIeGenMax = pcieGen(readTrim(filepath.Join(c.linkDev, "max_link_speed")))
	g.PCIeWidth = readFloat(filepath.Join(c.linkDev, "current_link_width"))
	g.PCIeWidMax = readFloat(filepath.Join(c.linkDev, "max_link_width"))

	if c.hwmon != "" {
		h := hwmonLabels(c.hwmon)
		pick := func(kind string, labels ...string) string {
			for _, l := range labels {
				if p, ok := h[kind+":"+l]; ok {
					return filepath.Join(c.hwmon, p)
				}
			}
			return ""
		}
		if p := pick("temp", "pkg", "gt", "card"); p != "" {
			g.Temp = readFloat(p+"_input") / 1000
			if crit := readFloat(p + "_crit"); crit > 0 {
				g.TempSlow = crit / 1000
			}
		}
		if p := pick("temp", "vram", "mctrl"); p != "" {
			g.MemTemp = readFloat(p+"_input") / 1000
		}
		if p := pick("power", "card", "pkg"); p != "" {
			if v := readFloat(p + "_cap"); v > 0 {
				g.PowerLimit = v / 1e6
			}
		}
		if p := pick("energy", "card", "pkg"); p != "" {
			e := readFloat(p + "_input")
			if !math.IsNaN(e) && !c.prevEnergyAt.IsZero() && e >= c.prevEnergy {
				if dt := now.Sub(c.prevEnergyAt).Seconds(); dt > 0 {
					g.PowerDraw = (e - c.prevEnergy) / 1e6 / dt
				}
			}
			c.prevEnergy, c.prevEnergyAt = e, now
		}
		g.FanRPM = readFloat(filepath.Join(c.hwmon, "fan1_input"))
	}

	if c.render != "" {
		if total, used, ok := xeVRAM(c.render); ok && total > 0 {
			g.MemTotalMiB = float64(total) / (1 << 20)
			g.MemUsedMiB = float64(used) / (1 << 20)
		}
	}
	return g
}

// ---- DRM fdinfo ----

type xeClient struct {
	pid      int
	comm     string
	pdev, id string
	vram     uint64 // bytes
	cycles   map[string]uint64
	total    map[string]uint64
	capacity map[string]float64
}

// scanXeClients finds every open xe DRM client on the system. Only file
// descriptors that point at /dev/dri are read, which keeps this cheap.
func scanXeClients(self int) []xeClient {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	seen := map[xeClientKey]bool{}
	var out []xeClient
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		fdDir := fmt.Sprintf("/proc/%d/fd", pid)
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		comm := ""
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(target, "/dev/dri/") {
				continue
			}
			b, err := os.ReadFile(fmt.Sprintf("/proc/%d/fdinfo/%s", pid, fd.Name()))
			if err != nil {
				continue
			}
			cl, ok := parseXeFdinfo(string(b))
			if !ok || seen[xeClientKey{cl.pdev, cl.id}] {
				continue
			}
			seen[xeClientKey{cl.pdev, cl.id}] = true
			if comm == "" {
				comm = readTrim(fmt.Sprintf("/proc/%d/comm", pid))
			}
			cl.pid, cl.comm = pid, comm
			out = append(out, cl)
		}
	}
	return out
}

// parseXeFdinfo parses one /proc/<pid>/fdinfo/<fd> file. ok is false unless it
// is an xe client.
func parseXeFdinfo(text string) (cl xeClient, ok bool) {
	cl = xeClient{cycles: map[string]uint64{}, total: map[string]uint64{}, capacity: map[string]float64{}}
	driver := ""
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, found := strings.Cut(sc.Text(), ":")
		if !found {
			continue
		}
		v = strings.TrimSpace(v)
		switch {
		case k == "drm-driver":
			driver = v
		case k == "drm-client-id":
			cl.id = v
		case k == "drm-pdev":
			cl.pdev = v
		case strings.HasPrefix(k, "drm-total-vram"):
			cl.vram += parseSize(v)
		case strings.HasPrefix(k, "drm-total-cycles-"):
			cl.total[strings.TrimPrefix(k, "drm-total-cycles-")], _ = strconv.ParseUint(v, 10, 64)
		case strings.HasPrefix(k, "drm-cycles-"):
			cl.cycles[strings.TrimPrefix(k, "drm-cycles-")], _ = strconv.ParseUint(v, 10, 64)
		case strings.HasPrefix(k, "drm-engine-capacity-"):
			cl.capacity[strings.TrimPrefix(k, "drm-engine-capacity-")], _ = strconv.ParseFloat(v, 64)
		}
	}
	return cl, driver == "xe" && cl.id != ""
}

// parseSize parses DRM fdinfo memory values such as "0", "512 KiB", "3 MiB".
func parseSize(v string) uint64 {
	f := strings.Fields(v)
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseUint(f[0], 10, 64)
	if len(f) > 1 {
		switch f[1] {
		case "KiB":
			n <<= 10
		case "MiB":
			n <<= 20
		case "GiB":
			n <<= 30
		}
	}
	return n
}
