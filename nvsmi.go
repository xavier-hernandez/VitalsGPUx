package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Snapshot is one sample of every GPU on the system.
type Snapshot struct {
	Time     time.Time
	Driver   string // NVIDIA driver version
	CUDA     string
	XeKernel string // kernel version, when Intel xe GPUs are present
	GPUs     []GPU
}

const (
	vendorNVIDIA = "nvidia"
	vendorIntel  = "intel"
)

// GPU holds the metrics we display. Unknown numeric values are NaN.
type GPU struct {
	Index       int
	Vendor      string
	Name        string
	BusID       string
	PState      string // NVIDIA P-state, or GT idle state on Intel
	Temp        float64
	TempSlow    float64 // slowdown threshold, used to scale the temp bar
	MemTemp     float64 // VRAM temperature
	FanPct      float64
	FanRPM      float64
	PowerDraw   float64
	PowerLimit  float64
	UtilGPU     float64
	UtilMem     float64 // memory controller (bandwidth) utilisation
	UtilEnc     float64 // NVIDIA NVENC
	UtilDec     float64 // NVIDIA NVDEC
	UtilVideo   float64 // Intel video engines (decode + encode)
	UtilVEnh    float64 // Intel video enhancement engines (scaling, tone mapping)
	UtilCopy    float64 // Intel copy/blitter engine
	MemUsedMiB  float64
	MemTotalMiB float64
	ClkGfx      float64
	ClkGfxMax   float64
	ClkMem      float64
	ClkMemMax   float64
	ClkVideo    float64
	ClkVideoMax float64
	PCIeGen     float64
	PCIeGenMax  float64
	PCIeWidth   float64
	PCIeWidMax  float64
	RxKBs       float64
	TxKBs       float64
	Throttle    []string // active clock event / throttle reasons
	EncSessions float64
	EncFPS      float64
	Procs       []Proc
}

// Proc is a process using the GPU, optionally enriched from /proc.
type Proc struct {
	PID       int
	Type      string
	Name      string
	UsedMiB   float64
	GPUUtil   float64 // percent of the busiest engine (Intel only)
	Cmd       string
	CPU       float64
	RSS       uint64
	Container string
}

// nanGPU returns a GPU whose numeric fields are all NaN (unknown).
func nanGPU() GPU {
	var g GPU
	v := reflect.ValueOf(&g).Elem()
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).Kind() == reflect.Float64 {
			v.Field(i).SetFloat(math.NaN())
		}
	}
	return g
}

func (g GPU) MemPct() float64 {
	if g.MemTotalMiB > 0 {
		return g.MemUsedMiB / g.MemTotalMiB * 100
	}
	return math.NaN()
}

func (g GPU) PowerPct() float64 {
	if g.PowerLimit > 0 {
		return g.PowerDraw / g.PowerLimit * 100
	}
	return math.NaN()
}

// Source produces snapshots.
type Source interface {
	Sample() (*Snapshot, error)
}

type smiSource struct{ path string }

func (s smiSource) Sample() (*Snapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, s.path, "-q", "-x").Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("%s: %v: %s", s.path, err, strings.TrimSpace(string(ee.Stderr)))
		}
		if len(out) > 0 { // nvidia-smi prints errors to stdout
			return nil, fmt.Errorf("%s: %v: %s", s.path, err, strings.TrimSpace(string(out)))
		}
		return nil, fmt.Errorf("%s: %v", s.path, err)
	}
	return parseSMI(out)
}

// fileSource replays a saved `nvidia-smi -q -x` dump (useful for testing).
type fileSource struct{ path string }

func (f fileSource) Sample() (*Snapshot, error) {
	b, err := os.ReadFile(f.path)
	if err != nil {
		return nil, err
	}
	return parseSMI(b)
}

// ---- XML schema (only the parts we use) ----

type xmlLog struct {
	Driver string   `xml:"driver_version"`
	CUDA   string   `xml:"cuda_version"`
	GPUs   []xmlGPU `xml:"gpu"`
}

type xmlAny struct {
	XMLName xml.Name
	Value   string `xml:",chardata"`
}

type xmlGroup struct {
	Items []xmlAny `xml:",any"`
}

type xmlPower struct {
	Draw     string `xml:"power_draw"`
	Instant  string `xml:"instant_power_draw"`
	Average  string `xml:"average_power_draw"`
	Limit    string `xml:"power_limit"`
	CurLimit string `xml:"current_power_limit"`
	EnfLimit string `xml:"enforced_power_limit"`
}

type xmlClocks struct {
	Graphics string `xml:"graphics_clock"`
	Mem      string `xml:"mem_clock"`
	Video    string `xml:"video_clock"`
}

type xmlGPU struct {
	ID   string `xml:"id,attr"`
	Name string `xml:"product_name"`
	PCI  struct {
		BusID string `xml:"pci_bus_id"`
		Link  struct {
			Gen struct {
				Max string `xml:"max_link_gen"`
				Cur string `xml:"current_link_gen"`
			} `xml:"pcie_gen"`
			Width struct {
				Max string `xml:"max_link_width"`
				Cur string `xml:"current_link_width"`
			} `xml:"link_widths"`
		} `xml:"pci_gpu_link_info"`
		Tx string `xml:"tx_util"`
		Rx string `xml:"rx_util"`
	} `xml:"pci"`
	Fan            string    `xml:"fan_speed"`
	PState         string    `xml:"performance_state"`
	EventReasons   *xmlGroup `xml:"clocks_event_reasons"`    // driver >= 535
	ThrottleReason *xmlGroup `xml:"clocks_throttle_reasons"` // older drivers
	FB             struct {
		Total string `xml:"total"`
		Used  string `xml:"used"`
	} `xml:"fb_memory_usage"`
	Util struct {
		GPU string `xml:"gpu_util"`
		Mem string `xml:"memory_util"`
		Enc string `xml:"encoder_util"`
		Dec string `xml:"decoder_util"`
	} `xml:"utilization"`
	Enc struct {
		Sessions string `xml:"session_count"`
		FPS      string `xml:"average_fps"`
	} `xml:"encoder_stats"`
	Temp struct {
		GPU  string `xml:"gpu_temp"`
		Slow string `xml:"gpu_temp_slow_threshold"`
		Max  string `xml:"gpu_temp_max_threshold"`
		Mem  string `xml:"memory_temp"`
	} `xml:"temperature"`
	PowerNew  *xmlPower `xml:"gpu_power_readings"` // driver >= 535
	PowerOld  *xmlPower `xml:"power_readings"`     // older drivers
	Clocks    xmlClocks `xml:"clocks"`
	MaxClocks xmlClocks `xml:"max_clocks"`
	Processes struct {
		List []struct {
			PID  string `xml:"pid"`
			Type string `xml:"type"`
			Name string `xml:"process_name"`
			Used string `xml:"used_memory"`
		} `xml:"process_info"`
	} `xml:"processes"`
}

// num parses the leading number of strings like "44 %", "5.12 W", "16x".
// Returns NaN for "N/A", "[N/A]", "Requested functionality has been deprecated", etc.
func num(s string) float64 {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && (s[end] == '.' || s[end] == '-' || (s[end] >= '0' && s[end] <= '9')) {
		end++
	}
	if end == 0 {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(s[:end], 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

func firstNum(vals ...string) float64 {
	for _, v := range vals {
		if f := num(v); !math.IsNaN(f) {
			return f
		}
	}
	return math.NaN()
}

func parseSMI(data []byte) (*Snapshot, error) {
	var lg xmlLog
	if err := xml.Unmarshal(data, &lg); err != nil {
		return nil, fmt.Errorf("parse nvidia-smi xml: %w", err)
	}
	snap := &Snapshot{Time: time.Now(), Driver: lg.Driver, CUDA: lg.CUDA}
	for i, x := range lg.GPUs {
		g := GPU{
			Index:       i,
			Name:        strings.TrimSpace(x.Name),
			BusID:       strings.TrimSpace(x.PCI.BusID),
			PState:      strings.TrimSpace(x.PState),
			Temp:        num(x.Temp.GPU),
			TempSlow:    firstNum(x.Temp.Slow, x.Temp.Max),
			FanPct:      num(x.Fan),
			UtilGPU:     num(x.Util.GPU),
			UtilMem:     num(x.Util.Mem),
			UtilEnc:     num(x.Util.Enc),
			UtilDec:     num(x.Util.Dec),
			MemUsedMiB:  num(x.FB.Used),
			MemTotalMiB: num(x.FB.Total),
			ClkGfx:      num(x.Clocks.Graphics),
			ClkGfxMax:   num(x.MaxClocks.Graphics),
			ClkMem:      num(x.Clocks.Mem),
			ClkMemMax:   num(x.MaxClocks.Mem),
			ClkVideo:    num(x.Clocks.Video),
			ClkVideoMax: num(x.MaxClocks.Video),
			PCIeGen:     num(x.PCI.Link.Gen.Cur),
			PCIeGenMax:  num(x.PCI.Link.Gen.Max),
			PCIeWidth:   num(x.PCI.Link.Width.Cur),
			PCIeWidMax:  num(x.PCI.Link.Width.Max),
			RxKBs:       num(x.PCI.Rx),
			TxKBs:       num(x.PCI.Tx),
			EncSessions: num(x.Enc.Sessions),
			EncFPS:      num(x.Enc.FPS),
			PowerDraw:   math.NaN(),
			PowerLimit:  math.NaN(),
		}
		nan := math.NaN()
		g.Vendor = vendorNVIDIA
		g.MemTemp = num(x.Temp.Mem)
		g.FanRPM, g.UtilVideo, g.UtilVEnh, g.UtilCopy = nan, nan, nan, nan
		if g.BusID == "" {
			g.BusID = x.ID
		}
		for _, p := range []*xmlPower{x.PowerNew, x.PowerOld} {
			if p == nil {
				continue
			}
			if math.IsNaN(g.PowerDraw) {
				g.PowerDraw = firstNum(p.Instant, p.Draw, p.Average)
			}
			if math.IsNaN(g.PowerLimit) {
				g.PowerLimit = firstNum(p.CurLimit, p.EnfLimit, p.Limit)
			}
		}
		for _, grp := range []*xmlGroup{x.EventReasons, x.ThrottleReason} {
			if grp == nil {
				continue
			}
			for _, it := range grp.Items {
				if strings.TrimSpace(it.Value) != "Active" {
					continue
				}
				n := it.XMLName.Local
				n = strings.TrimPrefix(n, "clocks_event_reason_")
				n = strings.TrimPrefix(n, "clocks_throttle_reason_")
				g.Throttle = append(g.Throttle, n)
			}
		}
		for _, p := range x.Processes.List {
			pid, _ := strconv.Atoi(strings.TrimSpace(p.PID))
			g.Procs = append(g.Procs, Proc{
				PID:     pid,
				Type:    strings.TrimSpace(p.Type),
				Name:    strings.TrimSpace(p.Name),
				UsedMiB: num(p.Used),
				CPU:     math.NaN(),
				GPUUtil: math.NaN(),
			})
		}
		snap.GPUs = append(snap.GPUs, g)
	}
	return snap, nil
}
