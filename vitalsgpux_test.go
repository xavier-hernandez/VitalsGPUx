package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Older-driver layout (pre-535): power_readings + clocks_throttle_reasons.
const oldDriverXML = `<?xml version="1.0" ?>
<!DOCTYPE nvidia_smi_log SYSTEM "nvsmi_device_v11.dtd">
<nvidia_smi_log>
	<driver_version>525.89.02</driver_version>
	<cuda_version>12.0</cuda_version>
	<gpu id="00000000:01:00.0">
		<product_name>Quadro P2000</product_name>
		<pci>
			<pci_bus_id>00000000:01:00.0</pci_bus_id>
			<pci_gpu_link_info>
				<pcie_gen><max_link_gen>3</max_link_gen><current_link_gen>1</current_link_gen></pcie_gen>
				<link_widths><max_link_width>16x</max_link_width><current_link_width>1x</current_link_width></link_widths>
			</pci_gpu_link_info>
			<tx_util>0 KB/s</tx_util>
			<rx_util>0 KB/s</rx_util>
		</pci>
		<fan_speed>44 %</fan_speed>
		<performance_state>P8</performance_state>
		<clocks_throttle_reasons>
			<clocks_throttle_reason_gpu_idle>Active</clocks_throttle_reason_gpu_idle>
			<clocks_throttle_reason_sw_power_cap>Not Active</clocks_throttle_reason_sw_power_cap>
		</clocks_throttle_reasons>
		<fb_memory_usage><total>5120 MiB</total><used>4 MiB</used></fb_memory_usage>
		<utilization><gpu_util>0 %</gpu_util><memory_util>0 %</memory_util><encoder_util>0 %</encoder_util><decoder_util>0 %</decoder_util></utilization>
		<encoder_stats><session_count>0</session_count><average_fps>0</average_fps></encoder_stats>
		<temperature><gpu_temp>35 C</gpu_temp><gpu_temp_slow_threshold>99 C</gpu_temp_slow_threshold></temperature>
		<power_readings><power_state>P8</power_state><power_draw>5.12 W</power_draw><power_limit>75.00 W</power_limit></power_readings>
		<clocks><graphics_clock>139 MHz</graphics_clock><mem_clock>405 MHz</mem_clock><video_clock>544 MHz</video_clock></clocks>
		<max_clocks><graphics_clock>1721 MHz</graphics_clock><mem_clock>3504 MHz</mem_clock><video_clock>1708 MHz</video_clock></max_clocks>
		<processes>
			<process_info><pid>21842</pid><type>C</type><process_name>/usr/lib/plexmediaserver/Plex Transcoder</process_name><used_memory>182 MiB</used_memory></process_info>
		</processes>
	</gpu>
</nvidia_smi_log>`

func TestParseOldDriver(t *testing.T) {
	s, err := parseSMI([]byte(oldDriverXML))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.GPUs) != 1 {
		t.Fatalf("want 1 gpu, got %d", len(s.GPUs))
	}
	g := s.GPUs[0]
	checks := map[string][2]float64{
		"power":   {g.PowerDraw, 5.12},
		"limit":   {g.PowerLimit, 75},
		"fan":     {g.FanPct, 44},
		"gen":     {g.PCIeGen, 1},
		"genmax":  {g.PCIeGenMax, 3},
		"width":   {g.PCIeWidth, 1},
		"widmax":  {g.PCIeWidMax, 16},
		"memtot":  {g.MemTotalMiB, 5120},
		"clk":     {g.ClkGfx, 139},
		"clkmax":  {g.ClkMemMax, 3504},
		"temp":    {g.Temp, 35},
		"tslow":   {g.TempSlow, 99},
		"procmem": {g.Procs[0].UsedMiB, 182},
	}
	for k, v := range checks {
		if v[0] != v[1] {
			t.Errorf("%s: got %v want %v", k, v[0], v[1])
		}
	}
	if g.Name != "Quadro P2000" || g.PState != "P8" || s.Driver != "525.89.02" {
		t.Errorf("strings: %q %q %q", g.Name, g.PState, s.Driver)
	}
	if len(g.Throttle) != 1 || g.Throttle[0] != "gpu_idle" {
		t.Errorf("throttle: %v", g.Throttle)
	}
}

func TestNum(t *testing.T) {
	for in, want := range map[string]float64{"44 %": 44, "5.12 W": 5.12, "16x": 16, " 3 ": 3} {
		if got := num(in); got != want {
			t.Errorf("num(%q)=%v want %v", in, got, want)
		}
	}
	for _, in := range []string{"N/A", "[N/A]", "Requested functionality has been deprecated", ""} {
		if !math.IsNaN(num(in)) {
			t.Errorf("num(%q) should be NaN", in)
		}
	}
}

// TestRender renders the mock dashboard at a few sizes and checks that every
// line has exactly the terminal width. Set VITALSGPUX_SHOW=1 to print the frames.
func TestRender(t *testing.T) {
	for _, sz := range [][2]int{{150, 50}, {100, 42}, {70, 30}} {
		m := newModel(newMockSource(), 0)
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		for i := 0; i < 40; i++ {
			m.Update(m.collect()())
		}
		frame := m.View()
		lines := strings.Split(frame, "\n")
		if len(lines) != sz[1] {
			t.Errorf("%dx%d: got %d lines", sz[0], sz[1], len(lines))
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > sz[0] {
				t.Errorf("%dx%d: line %d is %d wide", sz[0], sz[1], i, w)
			}
		}
		if os.Getenv("VITALSGPUX_SHOW") != "" {
			fmt.Printf("---- %dx%d ----\n%s\n", sz[0], sz[1], ansi.Strip(frame))
		}
	}
}
