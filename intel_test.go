package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Real fdinfo from an Arc Pro B50 on Unraid (kernel 6.18), with usage added
// to the vcs counter and a VRAM size to exercise the unit parsing.
const b50Fdinfo = `pos:    0
flags:  02100000
mnt_id: 22
ino:    414
drm-driver:     xe
drm-client-id:  11076
drm-pdev:       0000:12:00.0
drm-total-system:       0
drm-total-gtt:  0
drm-total-vram0:        512 MiB
drm-shared-vram0:       0
drm-resident-vram0:     512 MiB
drm-total-stolen:       0
drm-cycles-rcs: 0
drm-total-cycles-rcs:   1445261114137
drm-cycles-vcs: 5000
drm-total-cycles-vcs:   1445261114137
drm-engine-capacity-vcs:        2
drm-cycles-vecs:        0
drm-total-cycles-vecs:  1445261114137
drm-engine-capacity-vecs:       2
drm-cycles-bcs: 0
drm-total-cycles-bcs:   1445261114137
drm-cycles-ccs: 0
drm-total-cycles-ccs:   1445261114137
`

func TestParseXeFdinfo(t *testing.T) {
	cl, ok := parseXeFdinfo(b50Fdinfo)
	if !ok {
		t.Fatal("not recognised as an xe client")
	}
	if cl.id != "11076" || cl.pdev != "0000:12:00.0" {
		t.Errorf("id/pdev: %q %q", cl.id, cl.pdev)
	}
	if cl.vram != 512<<20 {
		t.Errorf("vram: %d", cl.vram)
	}
	if cl.cycles["vcs"] != 5000 || cl.total["vcs"] != 1445261114137 || cl.capacity["vcs"] != 2 {
		t.Errorf("vcs: %v %v %v", cl.cycles["vcs"], cl.total["vcs"], cl.capacity["vcs"])
	}
	if _, ok := parseXeFdinfo("drm-driver: amdgpu\ndrm-client-id: 3\n"); ok {
		t.Error("amdgpu client accepted as xe")
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]uint64{"0": 0, "4096": 4096, "512 KiB": 512 << 10, "3 MiB": 3 << 20, "2 GiB": 2 << 30} {
		if got := parseSize(in); got != want {
			t.Errorf("parseSize(%q)=%d want %d", in, got, want)
		}
	}
}

func TestPCIeGen(t *testing.T) {
	for in, want := range map[string]float64{"2.5 GT/s PCIe": 1, "8.0 GT/s PCIe": 3, "16.0 GT/s PCIe": 4, "32.0 GT/s PCIe": 5} {
		if got := pcieGen(in); got != want {
			t.Errorf("pcieGen(%q)=%v want %v", in, got, want)
		}
	}
	if !math.IsNaN(pcieGen("Unknown")) {
		t.Error("pcieGen(Unknown) should be NaN")
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeB50 builds a sysfs-like tree: root port → card's internal switch
// (upstream + downstream port) → GPU, matching how a discrete Arc card appears.
// Folder names use "_" for ":" so the test also runs on Windows.
func fakeB50(t *testing.T) (gpu, usp string) {
	root := t.TempDir()
	rp := filepath.Join(root, "pci0000_00", "0000_00_01.1")
	usp = filepath.Join(rp, "0000_10_00.0")
	dsp := filepath.Join(usp, "0000_11_01.0")
	gpu = filepath.Join(dsp, "0000_12_00.0")
	write(t, filepath.Join(rp, "vendor"), "0x1022") // AMD root port
	write(t, filepath.Join(rp, "class"), "0x060400")
	for _, d := range []string{usp, dsp} {
		write(t, filepath.Join(d, "vendor"), "0x8086")
		write(t, filepath.Join(d, "class"), "0x060400")
	}
	// The real slot link is on the switch's upstream port...
	write(t, filepath.Join(usp, "current_link_speed"), "16.0 GT/s PCIe")
	write(t, filepath.Join(usp, "max_link_speed"), "32.0 GT/s PCIe")
	write(t, filepath.Join(usp, "current_link_width"), "8")
	write(t, filepath.Join(usp, "max_link_width"), "8")
	// ...while the GPU function reports the internal link.
	write(t, filepath.Join(gpu, "vendor"), "0x8086")
	write(t, filepath.Join(gpu, "class"), "0x030000")
	write(t, filepath.Join(gpu, "current_link_speed"), "2.5 GT/s PCIe")
	write(t, filepath.Join(gpu, "current_link_width"), "1")

	freq := filepath.Join(gpu, "tile0", "gt0", "freq0")
	write(t, filepath.Join(freq, "act_freq"), "1850")
	write(t, filepath.Join(freq, "rp0_freq"), "2600")
	write(t, filepath.Join(freq, "throttle", "status"), "1")
	write(t, filepath.Join(freq, "throttle", "reason_pl1"), "1")
	write(t, filepath.Join(freq, "throttle", "reason_thermal"), "0")
	write(t, filepath.Join(gpu, "tile0", "gt0", "gtidle", "idle_status"), "gt-c0")
	media := filepath.Join(gpu, "tile0", "gt1", "freq0")
	write(t, filepath.Join(media, "act_freq"), "1950")
	write(t, filepath.Join(media, "rp0_freq"), "2000")

	h := filepath.Join(gpu, "hwmon", "hwmon2")
	for f, v := range map[string]string{
		"energy1_input": "1000000", "energy1_label": "card",
		"energy2_input": "900000", "energy2_label": "pkg",
		"power1_cap": "70000000", "power1_label": "card",
		"temp2_input": "45000", "temp2_label": "pkg",
		"temp3_input": "52000", "temp3_label": "vram",
		"fan1_input": "1234",
	} {
		write(t, filepath.Join(h, f), v)
	}
	return gpu, usp
}

func TestPCIeLinkDev(t *testing.T) {
	gpu, usp := fakeB50(t)
	if got := pcieLinkDev(gpu); got != usp {
		t.Errorf("pcieLinkDev = %s, want the switch upstream port %s", got, usp)
	}
}

func TestXeCardSample(t *testing.T) {
	gpu, _ := fakeB50(t)
	h := filepath.Join(gpu, "hwmon", "hwmon2")
	c := &xeCard{dev: gpu, bus: "0000:12:00.0", name: "Intel Arc Pro B50", linkDev: pcieLinkDev(gpu),
		gt: filepath.Join(gpu, "tile0", "gt0"), mediaGT: filepath.Join(gpu, "tile0", "gt1"), hwmon: h}

	t0 := time.Now()
	g := c.sample(t0)
	if !math.IsNaN(g.PowerDraw) {
		t.Errorf("first sample should have no power draw yet, got %v", g.PowerDraw)
	}
	// 30 J more energy over 1 s = 30 W.
	write(t, filepath.Join(h, "energy1_input"), "31000000")
	g = c.sample(t0.Add(time.Second))

	checks := map[string][2]float64{
		"power":    {g.PowerDraw, 30},
		"limit":    {g.PowerLimit, 70},
		"temp":     {g.Temp, 45},
		"vramtemp": {g.MemTemp, 52},
		"fan":      {g.FanRPM, 1234},
		"clk":      {g.ClkGfx, 1850},
		"clkmax":   {g.ClkGfxMax, 2600},
		"media":    {g.ClkVideo, 1950},
		"gen":      {g.PCIeGen, 4},
		"genmax":   {g.PCIeGenMax, 5},
		"width":    {g.PCIeWidth, 8},
	}
	for k, v := range checks {
		if math.Abs(v[0]-v[1]) > 1e-6 {
			t.Errorf("%s: got %v want %v", k, v[0], v[1])
		}
	}
	if g.PState != "C0 active" || g.Vendor != vendorIntel {
		t.Errorf("state/vendor: %q %q", g.PState, g.Vendor)
	}
	if len(g.Throttle) != 1 || g.Throttle[0] != "power_pl1" {
		t.Errorf("throttle: %v", g.Throttle)
	}
	if !isNaN(g.FanPct) || !isNaN(g.RxKBs) {
		t.Error("fields Intel doesn't report should be NaN")
	}
}
