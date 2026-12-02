package main

import (
	"math"
	"math/rand"
	"time"
)

// mockSource simulates a Quadro P2000 doing bursts of transcoding, for UI work
// on machines without the card.
type mockSource struct {
	start time.Time
	rng   *rand.Rand
}

func newMockSource() *mockSource {
	return &mockSource{start: time.Now(), rng: rand.New(rand.NewSource(1))}
}

func (m *mockSource) Sample() (*Snapshot, error) {
	t := time.Since(m.start).Seconds()
	busy := math.Max(0, math.Sin(t/12+0.3)) // transcode bursts
	j := func(a float64) float64 { return (m.rng.Float64() - 0.5) * a }
	clamp := func(v float64) float64 { return math.Max(0, math.Min(100, v)) }

	g := nanGPU()
	g.Vendor, g.Name, g.BusID = vendorNVIDIA, "Quadro P2000", "00000000:01:00.0"
	g.TempSlow, g.PowerLimit, g.MemTotalMiB = 99, 75, 5120
	g.ClkGfxMax, g.ClkMemMax, g.ClkVideoMax = 1721, 3504, 1708
	g.PCIeGenMax, g.PCIeWidMax, g.PCIeWidth = 3, 16, 16
	g.UtilGPU, g.UtilEnc, g.UtilDec, g.UtilMem, g.RxKBs, g.TxKBs = 0, 0, 0, 0, 0, 0
	g.EncFPS, g.EncSessions, g.MemUsedMiB = 0, 0, 0
	if busy > 0.05 {
		g.PState = "P0"
		g.PCIeGen = 3
		g.UtilGPU = clamp(20*busy + j(8))
		g.UtilEnc = clamp(70*busy + j(10))
		g.UtilDec = clamp(45*busy + j(10))
		g.UtilMem = clamp(15*busy + j(4))
		g.ClkGfx, g.ClkMem, g.ClkVideo = 1480+j(60), 3504, 1430+j(40)
		g.PowerDraw = 18 + 30*busy + j(3)
		g.RxKBs, g.TxKBs = 40000*busy+j(5000), 9000*busy+j(1000)
		g.EncSessions, g.EncFPS = 2, 60*busy+j(5)
		g.Procs = []Proc{
			{PID: 21842, Type: "C", Name: "/usr/lib/plexmediaserver/Plex Transcoder", UsedMiB: 182, CPU: 35 + j(10), RSS: 310 << 20, Container: "plex"},
			{PID: 30411, Type: "C", Name: "/usr/lib/jellyfin-ffmpeg/ffmpeg", UsedMiB: 151, CPU: 22 + j(8), RSS: 220 << 20, Container: "jellyfin"},
		}
	} else {
		g.PState = "P8"
		g.PCIeGen = 1
		g.PCIeWidth = 1
		g.ClkGfx, g.ClkMem, g.ClkVideo = 139, 405, 544
		g.PowerDraw = 5 + j(0.4)
		g.Throttle = []string{"gpu_idle"}
	}
	g.Temp = 34 + 22*busy + j(1)
	g.FanPct = 44 + 10*busy
	for _, p := range g.Procs {
		g.MemUsedMiB += p.UsedMiB
	}
	g.MemUsedMiB += 4
	for i := range g.Procs {
		g.Procs[i].GPUUtil = math.NaN()
	}

	// Arc Pro B50 doing AV1 encodes in the opposite phase to the P2000.
	ib := math.Max(0, math.Sin(t/9+2))
	b := nanGPU()
	b.Index, b.Vendor, b.Name, b.BusID = 1, vendorIntel, "Intel Arc Pro B50", "0000:12:00.0"
	b.PowerLimit, b.MemTotalMiB = 70, 16304
	b.ClkGfxMax, b.ClkVideoMax = 2600, 2000
	b.PCIeGen, b.PCIeGenMax, b.PCIeWidth, b.PCIeWidMax = 4, 5, 8, 8
	b.UtilVideo = clamp(85*ib + j(8))
	b.UtilVEnh = clamp(40*ib + j(6))
	b.UtilGPU = clamp(12*ib + j(3))
	b.UtilCopy = clamp(5*ib + j(2))
	b.PowerDraw = 9 + 35*ib + j(1)
	b.Temp, b.MemTemp = 38+20*ib+j(1), 42+16*ib+j(1)
	b.FanRPM = 1100 + 900*ib
	b.MemUsedMiB = 210
	b.Throttle = []string{}
	if ib > 0.05 {
		b.PState = "C0 active"
		b.ClkGfx, b.ClkVideo = 1900+j(100), 1950+j(40)
		b.Procs = []Proc{{PID: 44120, Type: "V", Name: "ffmpeg", Cmd: "/usr/lib/jellyfin-ffmpeg/ffmpeg -hwaccel qsv -i input.mkv -c:v av1_qsv out.mkv",
			UsedMiB: 410, GPUUtil: b.UtilVideo, CPU: 18 + j(4), RSS: 260 << 20, Container: "tdarr"}}
		b.MemUsedMiB += 410
	} else {
		b.PState = "C6 idle"
		b.ClkGfx, b.ClkVideo = 0, 0
	}
	return &Snapshot{Time: time.Now(), Driver: "550.127.05", CUDA: "12.4", XeKernel: "6.18.38-Unraid", GPUs: []GPU{g, b}}, nil
}
