package sysinfo

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// MountInfo describes filesystem storage usage.
type MountInfo struct {
	Mount   string  `json:"mount"`
	UsedGB  float64 `json:"usedGB"`
	TotalGB float64 `json:"totalGB"`
	FreeGB  float64 `json:"freeGB"`
	UsedPct float64 `json:"usedPct"`
	Status  string  `json:"status"`
}

// Snapshot holds live host OS, CPU, RAM, swap, storage, and diagnostics telemetry.
type Snapshot struct {
	Hostname   string      `json:"hostname"`
	Distro     string      `json:"distro"`
	Kernel     string      `json:"kernel"`
	Arch       string      `json:"arch"`
	CPUs       int         `json:"cpus"`
	Uptime     string      `json:"uptime"`
	Load1      float64     `json:"load1"`
	Load5      float64     `json:"load5"`
	Load15     float64     `json:"load15"`
	MemTotalGB float64     `json:"memTotalGB"`
	MemUsedGB  float64     `json:"memUsedGB"`
	MemAvailGB float64     `json:"memAvailGB"`
	MemCacheGB float64     `json:"memCacheGB"`
	MemPct     float64     `json:"memPct"`
	SwapTotalGB float64    `json:"swapTotalGB"`
	SwapUsedGB float64     `json:"swapUsedGB"`
	SwapPct    float64     `json:"swapPct"`
	Mounts     []MountInfo `json:"mounts"`
	RootPct    float64     `json:"rootPct"`
	RootUsedGB float64     `json:"rootUsedGB"`
	RootTotGB  float64     `json:"rootTotGB"`
}

// Collect reads live host telemetry from Linux /proc and statfs (safe fallbacks on other OSes).
func Collect() Snapshot {
	snap := Snapshot{
		Arch:   runtime.GOARCH,
		CPUs:   runtime.NumCPU(),
		Distro: runtime.GOOS,
		Kernel: runtime.Version(),
		Uptime: "n/a",
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		snap.Hostname = h
	} else {
		snap.Hostname = "localhost"
	}

	if d := readOSPrettyName(); d != "" {
		snap.Distro = d
	}
	if k := readTrimmed("/proc/sys/kernel/osrelease"); k != "" {
		snap.Kernel = k
	}
	if up := readUptime(); up != "" {
		snap.Uptime = up
	}
	snap.Load1, snap.Load5, snap.Load15 = readLoadAvg()
	readMemInfo(&snap)
	snap.Mounts = readMounts()
	if len(snap.Mounts) > 0 {
		snap.RootPct = snap.Mounts[0].UsedPct
		snap.RootUsedGB = snap.Mounts[0].UsedGB
		snap.RootTotGB = snap.Mounts[0].TotalGB
	}
	return snap
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readOSPrettyName() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			v := strings.TrimPrefix(line, "PRETTY_NAME=")
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

func readUptime() string {
	raw := readTrimmed("/proc/uptime")
	if raw == "" {
		return ""
	}
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return ""
	}
	d := time.Duration(secs) * time.Second
	days := int(d.Hours()) / 24
	hrs := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hrs, mins)
	}
	if hrs > 0 {
		return fmt.Sprintf("%dh %dm", hrs, mins)
	}
	return fmt.Sprintf("%dm", mins)
}

func readLoadAvg() (float64, float64, float64) {
	raw := readTrimmed("/proc/loadavg")
	fields := strings.Fields(raw)
	if len(fields) < 3 {
		return 0, 0, 0
	}
	l1, _ := strconv.ParseFloat(fields[0], 64)
	l5, _ := strconv.ParseFloat(fields[1], 64)
	l15, _ := strconv.ParseFloat(fields[2], 64)
	return l1, l5, l15
}

func readMemInfo(snap *Snapshot) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		snap.MemTotalGB = 8.0
		snap.MemUsedGB = float64(ms.Sys) / (1024 * 1024 * 1024)
		snap.MemAvailGB = snap.MemTotalGB - snap.MemUsedGB
		snap.MemPct = (snap.MemUsedGB / snap.MemTotalGB) * 100
		return
	}
	defer f.Close()

	vals := make(map[string]float64)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		k := strings.TrimSuffix(fields[0], ":")
		v, err := strconv.ParseFloat(fields[1], 64)
		if err == nil {
			vals[k] = v // kB
		}
	}

	const kbToGiB = 1024.0 * 1024.0
	tot := vals["MemTotal"] / kbToGiB
	avail := vals["MemAvailable"] / kbToGiB
	if avail == 0 {
		avail = (vals["MemFree"] + vals["Buffers"] + vals["Cached"]) / kbToGiB
	}
	used := tot - avail
	if used < 0 {
		used = 0
	}
	cache := (vals["Buffers"] + vals["Cached"] + vals["SReclaimable"]) / kbToGiB

	snap.MemTotalGB = round2(tot)
	snap.MemUsedGB = round2(used)
	snap.MemAvailGB = round2(avail)
	snap.MemCacheGB = round2(cache)
	if tot > 0 {
		snap.MemPct = round1((used / tot) * 100)
	}

	swapTot := vals["SwapTotal"] / kbToGiB
	swapFree := vals["SwapFree"] / kbToGiB
	swapUsed := swapTot - swapFree
	if swapUsed < 0 {
		swapUsed = 0
	}
	snap.SwapTotalGB = round2(swapTot)
	snap.SwapUsedGB = round2(swapUsed)
	if swapTot > 0 {
		snap.SwapPct = round1((swapUsed / swapTot) * 100)
	}
}

func readMounts() []MountInfo {
	candidates := []string{"/"}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		candidates = append(candidates, home)
	}
	candidates = append(candidates, "/tmp")

	seenDev := make(map[uint64]bool)
	var out []MountInfo
	for _, path := range candidates {
		var st syscall.Statfs_t
		if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
			continue
		}
		var statT syscall.Stat_t
		if err := syscall.Stat(path, &statT); err == nil {
			if seenDev[uint64(statT.Dev)] {
				continue
			}
			seenDev[uint64(statT.Dev)] = true
		}
		bsize := float64(st.Bsize)
		totBytes := float64(st.Blocks) * bsize
		freeBytes := float64(st.Bavail) * bsize
		usedBytes := float64(st.Blocks-st.Bfree) * bsize

		const gib = 1024.0 * 1024.0 * 1024.0
		pct := 0.0
		if totBytes > 0 {
			pct = round1((usedBytes / totBytes) * 100)
		}
		status := "healthy"
		if pct >= 90 {
			status = "critical"
		} else if pct >= 75 {
			status = "warning"
		}
		out = append(out, MountInfo{
			Mount:   path,
			UsedGB:  round2(usedBytes / gib),
			TotalGB: round2(totBytes / gib),
			FreeGB:  round2(freeBytes / gib),
			UsedPct: pct,
			Status:  status,
		})
	}
	return out
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10.0
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100.0
}
