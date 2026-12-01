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

	g := GPU{
		Name: "Quadro P2000", BusID: "00000000:01:00.0",
		TempSlow: 99, PowerLimit: 75, MemTotalMiB: 5120,
		ClkGfxMax: 1721, ClkMemMax: 3504, ClkVideoMax: 1708,
		PCIeGenMax: 3, PCIeWidMax: 16, PCIeWidth: 16,
		EncFPS: 0, EncSessions: 0,
	}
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
	return &Snapshot{Time: time.Now(), Driver: "550.127.05", CUDA: "12.4", GPUs: []GPU{g}}, nil
}
