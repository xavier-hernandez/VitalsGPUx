package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---- host CPU / memory (Linux /proc; silently unavailable elsewhere) ----

type hostStats struct {
	CPU       float64 // percent, NaN on first sample
	Cores     int
	MemUsed   uint64
	MemTotal  uint64
	SwapUsed  uint64
	SwapTotal uint64
	Load      [3]float64
	Hostname  string
}

type hostSampler struct {
	prevIdle, prevTotal uint64
	have                bool
	hostname            string
}

func newHostSampler() *hostSampler {
	h, _ := os.Hostname()
	return &hostSampler{hostname: h}
}

func (h *hostSampler) Sample() (hostStats, bool) {
	st := hostStats{CPU: math.NaN(), Hostname: h.hostname}
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return st, false
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "cpu ") {
			f := strings.Fields(line)[1:]
			var total, idle uint64
			for i, v := range f {
				n, _ := strconv.ParseUint(v, 10, 64)
				if i >= 8 { // guest time is already counted in user/nice
					break
				}
				total += n
				if i == 3 || i == 4 { // idle + iowait
					idle += n
				}
			}
			if h.have && total > h.prevTotal {
				st.CPU = 100 * (1 - float64(idle-h.prevIdle)/float64(total-h.prevTotal))
			}
			h.prevIdle, h.prevTotal, h.have = idle, total, true
		} else if strings.HasPrefix(line, "cpu") {
			st.Cores++
		}
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		m := map[string]uint64{}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				n, _ := strconv.ParseUint(f[1], 10, 64)
				m[strings.TrimSuffix(f[0], ":")] = n * 1024
			}
		}
		st.MemTotal = m["MemTotal"]
		if st.MemTotal >= m["MemAvailable"] {
			st.MemUsed = st.MemTotal - m["MemAvailable"]
		}
		st.SwapTotal = m["SwapTotal"]
		if st.SwapTotal >= m["SwapFree"] {
			st.SwapUsed = st.SwapTotal - m["SwapFree"]
		}
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		for i := 0; i < 3 && i < len(f); i++ {
			st.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	return st, true
}

// ---- per-process enrichment: cmdline, CPU%, RSS, docker container ----

type procTimes struct {
	ticks uint64
	at    time.Time
}

type procSampler struct {
	prev       map[int]procTimes
	docker     string
	names      map[string]string // short container id -> name
	lastDocker time.Time
}

var containerRe = regexp.MustCompile(`[0-9a-f]{64}`)

func newProcSampler() *procSampler {
	p := &procSampler{prev: map[int]procTimes{}, names: map[string]string{}}
	p.docker, _ = exec.LookPath("docker")
	return p
}

func (p *procSampler) Enrich(list []*Proc) {
	now := time.Now()
	next := map[int]procTimes{}
	unknown := false
	page := uint64(os.Getpagesize())
	for _, pr := range list {
		if pr.PID <= 0 {
			continue
		}
		base := fmt.Sprintf("/proc/%d/", pr.PID)
		if b, err := os.ReadFile(base + "cmdline"); err == nil {
			if cmd := strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " ")); cmd != "" {
				pr.Cmd = cmd
			}
		}
		if b, err := os.ReadFile(base + "stat"); err == nil {
			s := string(b)
			if i := strings.LastIndexByte(s, ')'); i > 0 {
				f := strings.Fields(s[i+1:]) // f[0] is field 3 (state)
				if len(f) > 21 {
					ut, _ := strconv.ParseUint(f[11], 10, 64)
					stime, _ := strconv.ParseUint(f[12], 10, 64)
					rss, _ := strconv.ParseUint(f[21], 10, 64)
					ticks := ut + stime
					if pv, ok := p.prev[pr.PID]; ok && ticks >= pv.ticks {
						if dt := now.Sub(pv.at).Seconds(); dt > 0 {
							pr.CPU = float64(ticks-pv.ticks) / 100 / dt * 100 // CLK_TCK = 100
						}
					}
					next[pr.PID] = procTimes{ticks, now}
					pr.RSS = rss * page
				}
			}
		}
		if b, err := os.ReadFile(base + "cgroup"); err == nil {
			if id := containerRe.FindString(string(b)); id != "" {
				pr.Container = id[:12]
				if _, ok := p.names[pr.Container]; !ok {
					unknown = true
				}
			}
		}
	}
	p.prev = next
	if p.docker != "" && (unknown && now.Sub(p.lastDocker) > 5*time.Second || now.Sub(p.lastDocker) > 60*time.Second) {
		p.refreshDocker(now)
	}
	for _, pr := range list {
		if name, ok := p.names[pr.Container]; ok {
			pr.Container = name
		}
	}
}

func (p *procSampler) refreshDocker(now time.Time) {
	p.lastDocker = now
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, p.docker, "ps", "--format", "{{.ID}} {{.Names}}").Output()
	if err != nil {
		return
	}
	names := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 && len(f[0]) >= 12 {
			names[f[0][:12]] = f[1]
		}
	}
	p.names = names
}
