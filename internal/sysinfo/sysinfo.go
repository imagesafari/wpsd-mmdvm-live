// Package sysinfo reads host facts from /proc and /sys. It never runs a program.
package sysinfo

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Static facts that do not change while the service runs.
type Static struct {
	Hostname string `json:"hostname"`
	Model    string `json:"model"`
	Kernel   string `json:"kernel"`
	OS       string `json:"os"`
	WPSD     string `json:"wpsd"` // dashboard git commit, short
}

// Live facts, sampled periodically.
type Live struct {
	TempC     float64 `json:"tempC"`
	Load1     float64 `json:"load1"`
	MemUsedMB int     `json:"memUsedMB"`
	MemTotMB  int     `json:"memTotalMB"`
	CPUPct    float64 `json:"cpuPct"`
	UptimeS   int64   `json:"uptimeS"`
}

// Root lets tests point at a fake /proc and /sys tree.
var Root = "/"

func read(p string) string {
	b, err := os.ReadFile(filepath.Join(Root, p))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

// ReadStatic collects Static. dashboardGit is WPSD's dashboard .git directory.
func ReadStatic(dashboardGit string) Static {
	s := Static{
		Hostname: read("proc/sys/kernel/hostname"),
		Model:    read("proc/device-tree/model"),
		Kernel:   read("proc/sys/kernel/osrelease"),
	}
	for _, l := range strings.Split(read("etc/os-release"), "\n") {
		if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
			s.OS = strings.Trim(v, `"`)
		}
	}
	s.WPSD = gitHead(dashboardGit)
	return s
}

// gitHead resolves HEAD without running git: HEAD → ref file or packed-refs.
func gitHead(dir string) string {
	if dir == "" {
		return ""
	}
	head := read(filepath.Join(dir, "HEAD"))
	ref, ok := strings.CutPrefix(head, "ref: ")
	if !ok {
		return short(head)
	}
	if h := read(filepath.Join(dir, ref)); h != "" {
		return short(h)
	}
	for _, l := range strings.Split(read(filepath.Join(dir, "packed-refs")), "\n") {
		if h, r, ok := strings.Cut(l, " "); ok && r == ref {
			return short(h)
		}
	}
	return ""
}

func short(h string) string {
	if len(h) > 10 {
		return h[:10]
	}
	return h
}

// Sampler computes CPU percent between successive samples.
type Sampler struct{ lastBusy, lastTotal uint64 }

// Sample reads the live facts.
func (s *Sampler) Sample() Live {
	var l Live
	if v, err := strconv.ParseFloat(read("sys/class/thermal/thermal_zone0/temp"), 64); err == nil {
		l.TempC = v / 1000
	}
	if f := strings.Fields(read("proc/loadavg")); len(f) > 0 {
		l.Load1, _ = strconv.ParseFloat(f[0], 64)
	}
	if f := strings.Fields(read("proc/uptime")); len(f) > 0 {
		v, _ := strconv.ParseFloat(f[0], 64)
		l.UptimeS = int64(v)
	}
	var tot, avail int
	for _, line := range strings.Split(read("proc/meminfo"), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.Atoi(f[1])
		switch f[0] {
		case "MemTotal:":
			tot = v
		case "MemAvailable:":
			avail = v
		}
	}
	l.MemTotMB, l.MemUsedMB = tot/1024, (tot-avail)/1024
	for _, line := range strings.Split(read("proc/stat"), "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var total, idle uint64
		for i, x := range f[1:] {
			v, _ := strconv.ParseUint(x, 10, 64)
			total += v
			if i == 3 || i == 4 { // idle, iowait
				idle += v
			}
		}
		busy := total - idle
		if s.lastTotal > 0 && total > s.lastTotal {
			l.CPUPct = 100 * float64(busy-s.lastBusy) / float64(total-s.lastTotal)
		}
		s.lastBusy, s.lastTotal = busy, total
		break
	}
	return l
}
