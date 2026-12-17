package agent

import (
	"context"
	"math"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/xiaoxura/pharos/internal/model"
)

var wholeDiskPattern = regexp.MustCompile(`^(sd[a-z]+|vd[a-z]+|xvd[a-z]+|hd[a-z]+|nvme\d+n\d+|mmcblk\d+)$`)

type Collector struct {
	prevNetIn     uint64
	prevNetOut    uint64
	prevNetTime   time.Time
	hasNetPrev    bool
	prevDiskRead  uint64
	prevDiskWrite uint64
	prevDiskTime  time.Time
	hasDiskPrev   bool

	lastMemTotal  uint64
	cpuPerCore    []float64
	detail        *model.MetricDetail
	lastDetail    time.Time
	prevProcTimes map[int32]float64
	prevProcTime  time.Time
	prevIfaces    map[string]ifaceSample
	prevIfaceTime time.Time
	smartCache    []model.SmartDetail
	lastSmart     time.Time
	includeIfaces []string
	ignoreIfaces  []string
}

func NewCollector() *Collector {
	return NewCollectorWithOptions(nil, nil)
}

func NewCollectorWithOptions(includeIfaces, ignoreIfaces []string) *Collector {
	c := &Collector{
		includeIfaces: normalizeIfacePatterns(includeIfaces),
		ignoreIfaces:  normalizeIfacePatterns(ignoreIfaces),
	}
	// Prime CPU, network & disk I/O baselines so the first reported sample has real deltas.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = cpu.PercentWithContext(ctx, 0, false)
	if inB, outB, ok := c.readNetBytes(ctx); ok {
		c.prevNetIn = inB
		c.prevNetOut = outB
		c.prevNetTime = time.Now()
		c.hasNetPrev = true
	}
	if rB, wB, ok := readDiskIOBytes(ctx); ok {
		c.prevDiskRead = rB
		c.prevDiskWrite = wB
		c.prevDiskTime = time.Now()
		c.hasDiskPrev = true
	}
	return c
}

func (c *Collector) CollectHostInfo(ctx context.Context, agentVersion string) model.HostInfo {
	info := model.HostInfo{
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		CPUCores:     runtime.NumCPU(),
		AgentVersion: agentVersion,
	}

	if hi, err := host.InfoWithContext(ctx); err == nil {
		info.Hostname = hi.Hostname
		info.OS = hi.OS
		info.Platform = hi.Platform
		info.PlatformVersion = hi.PlatformVersion
		info.KernelVersion = hi.KernelVersion
		info.BootTime = hi.BootTime
		if hi.KernelArch != "" {
			info.Arch = hi.KernelArch
		}
	}

	if cpus, err := cpu.InfoWithContext(ctx); err == nil && len(cpus) > 0 {
		info.CPUModel = strings.TrimSpace(cpus[0].ModelName)
	}
	if cnt, err := cpu.CountsWithContext(ctx, true); err == nil && cnt > 0 {
		info.CPUCores = cnt
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		info.MemTotal = vm.Total
	}
	if sm, err := mem.SwapMemoryWithContext(ctx); err == nil {
		info.SwapTotal = sm.Total
	}
	_, diskTotal := readDiskUsage(ctx)
	info.DiskTotal = diskTotal

	return info
}

func (c *Collector) Collect(ctx context.Context) model.MetricSnapshot {
	now := time.Now()
	snap := model.MetricSnapshot{
		Timestamp: now.Unix(),
	}

	if pcts, err := cpu.PercentWithContext(ctx, 0, true); err == nil && len(pcts) > 0 {
		var sum float64
		cores := make([]float64, 0, len(pcts))
		for _, p := range pcts {
			sum += p
			cores = append(cores, round2(clampPercent(p)))
		}
		snap.CPUPercent = round2(clampPercent(sum / float64(len(pcts))))
		c.cpuPerCore = cores
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		snap.MemUsed = vm.Used
		snap.MemTotal = vm.Total
		snap.MemPercent = round2(clampPercent(vm.UsedPercent))
		c.lastMemTotal = vm.Total
	}

	if sm, err := mem.SwapMemoryWithContext(ctx); err == nil {
		snap.SwapUsed = sm.Used
		snap.SwapTotal = sm.Total
	}

	diskUsed, diskTotal := readDiskUsage(ctx)
	snap.DiskUsed = diskUsed
	snap.DiskTotal = diskTotal
	if diskTotal > 0 {
		snap.DiskPercent = round2(clampPercent(float64(diskUsed) / float64(diskTotal) * 100))
	}

	if rB, wB, ok := readDiskIOBytes(ctx); ok {
		if c.hasDiskPrev {
			dt := now.Sub(c.prevDiskTime).Seconds()
			if dt > 0.1 {
				if rB >= c.prevDiskRead {
					snap.DiskReadSpeed = uint64(float64(rB-c.prevDiskRead) / dt)
				}
				if wB >= c.prevDiskWrite {
					snap.DiskWriteSpeed = uint64(float64(wB-c.prevDiskWrite) / dt)
				}
			}
		}
		c.prevDiskRead = rB
		c.prevDiskWrite = wB
		c.prevDiskTime = now
		c.hasDiskPrev = true
	}

	snap.Temperature = readTemperature(ctx)

	if avg, err := load.AvgWithContext(ctx); err == nil {
		snap.Load1 = round2(avg.Load1)
		snap.Load5 = round2(avg.Load5)
		snap.Load15 = round2(avg.Load15)
	}

	if inB, outB, ok := c.readNetBytes(ctx); ok {
		snap.NetInTotal = inB
		snap.NetOutTotal = outB
		if c.hasNetPrev {
			dt := now.Sub(c.prevNetTime).Seconds()
			if dt > 0.1 {
				if inB >= c.prevNetIn {
					snap.NetInSpeed = uint64(float64(inB-c.prevNetIn) / dt)
				}
				if outB >= c.prevNetOut {
					snap.NetOutSpeed = uint64(float64(outB-c.prevNetOut) / dt)
				}
			}
		}
		c.prevNetIn = inB
		c.prevNetOut = outB
		c.prevNetTime = now
		c.hasNetPrev = true
	}

	if hi, err := host.InfoWithContext(ctx); err == nil {
		snap.Uptime = hi.Uptime
		snap.ProcessCount = hi.Procs
	}

	if conns, err := gnet.ConnectionsWithContext(ctx, "tcp"); err == nil {
		snap.TCPConnCount = len(conns)
	}
	if conns, err := gnet.ConnectionsWithContext(ctx, "udp"); err == nil {
		snap.UDPConnCount = len(conns)
	}

	c.attachDetail(ctx, &snap, now)
	return snap
}

func readDiskUsage(ctx context.Context) (used uint64, total uint64) {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		if u, err := disk.UsageWithContext(ctx, "/"); err == nil {
			return u.Used, u.Total
		}
		return 0, 0
	}

	seenDev := make(map[string]struct{})
	for _, p := range parts {
		if isIgnoredFS(p.Fstype) || isIgnoredMount(p.Mountpoint) {
			continue
		}
		devKey := p.Device
		if devKey == "" {
			devKey = p.Mountpoint
		}
		if _, dup := seenDev[devKey]; dup {
			continue
		}
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		seenDev[devKey] = struct{}{}
		used += u.Used
		total += u.Total
	}

	if total == 0 {
		if u, err := disk.UsageWithContext(ctx, "/"); err == nil {
			return u.Used, u.Total
		}
	}
	return used, total
}

func isIgnoredFS(fsType string) bool {
	fs := strings.ToLower(fsType)
	switch fs {
	case "tmpfs", "devtmpfs", "squashfs", "overlay", "proc", "sysfs",
		"cgroup", "cgroup2", "devpts", "mqueue", "hugetlbfs", "debugfs",
		"tracefs", "securityfs", "pstore", "autofs", "nsfs", "ramfs",
		"fusectl", "configfs", "efivarfs", "rpc_pipefs":
		return true
	}
	return strings.HasPrefix(fs, "fuse.")
}

func isIgnoredMount(mp string) bool {
	return strings.HasPrefix(mp, "/snap/") ||
		strings.HasPrefix(mp, "/boot/efi") ||
		strings.HasPrefix(mp, "/run/") ||
		strings.HasPrefix(mp, "/var/lib/docker/") ||
		strings.HasPrefix(mp, "/var/lib/containerd/")
}

func normalizeIfacePatterns(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func matchIfacePatterns(name string, patterns []string) bool {
	for _, p := range patterns {
		if strings.HasSuffix(p, "*") {
			if strings.HasPrefix(name, strings.TrimSuffix(p, "*")) {
				return true
			}
		} else if name == p {
			return true
		}
	}
	return false
}

func (c *Collector) readNetBytes(ctx context.Context) (inBytes uint64, outBytes uint64, ok bool) {
	stats, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return 0, 0, false
	}
	inB, outB := sumNetCounters(stats, c.includeIfaces, c.ignoreIfaces)
	return inB, outB, true
}

func sumNetCounters(stats []gnet.IOCountersStat, include, ignore []string) (inBytes uint64, outBytes uint64) {
	if len(include) > 0 {
		for _, st := range stats {
			name := strings.ToLower(st.Name)
			if name == "lo" || strings.HasPrefix(name, "loopback") {
				continue
			}
			if !matchIfacePatterns(name, include) || matchIfacePatterns(name, ignore) {
				continue
			}
			inBytes += st.BytesRecv
			outBytes += st.BytesSent
		}
		return inBytes, outBytes
	}

	var allIn, allOut uint64
	var filtIn, filtOut uint64
	var hasPhysical bool

	for _, st := range stats {
		name := strings.ToLower(st.Name)
		if name == "lo" || strings.HasPrefix(name, "loopback") {
			continue
		}
		if matchIfacePatterns(name, ignore) {
			continue
		}
		allIn += st.BytesRecv
		allOut += st.BytesSent
		if isVirtualIface(name) {
			continue
		}
		hasPhysical = true
		filtIn += st.BytesRecv
		filtOut += st.BytesSent
	}
	if hasPhysical {
		return filtIn, filtOut
	}
	return allIn, allOut
}

func isVirtualIface(name string) bool {
	prefixes := []string{
		"veth", "docker", "br-", "virbr", "flannel", "cni", "cali", "kube", "cilium",
		"podman", "lxc", "lxd", "incus", "vnet", "macvtap", "dummy", "ifb", "ip6tnl", "sit", "gre",
		"tun", "tap", "utun", "wg", "tailscale", "zt", "warp", "cloudflare", "nebula",
		"flclash", "clash", "mihomo", "sing", "meta",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func readDiskIOBytes(ctx context.Context) (readBytes uint64, writeBytes uint64, ok bool) {
	counters, err := disk.IOCountersWithContext(ctx)
	if err != nil || len(counters) == 0 {
		return 0, 0, false
	}
	var wholeR, wholeW uint64
	var anyR, anyW uint64
	var hasWhole bool

	for name, st := range counters {
		low := strings.ToLower(name)
		if strings.HasPrefix(low, "loop") || strings.HasPrefix(low, "ram") || strings.HasPrefix(low, "zram") {
			continue
		}
		anyR += st.ReadBytes
		anyW += st.WriteBytes
		if wholeDiskPattern.MatchString(low) {
			hasWhole = true
			wholeR += st.ReadBytes
			wholeW += st.WriteBytes
		}
	}
	if hasWhole {
		return wholeR, wholeW, true
	}
	return anyR, anyW, true
}

func readTemperature(ctx context.Context) float64 {
	// gopsutil/v4/sensors may return non-nil *sensors.Warnings alongside valid
	// readings when individual hwmon entries are unreadable; only bail out if
	// no readings were returned at all.
	list, _ := sensors.TemperaturesWithContext(ctx)
	if len(list) == 0 {
		return 0
	}
	var preferred, fallback float64
	for _, s := range list {
		t := s.Temperature
		if math.IsNaN(t) || math.IsInf(t, 0) || t <= 1 || t >= 130 {
			continue
		}
		key := strings.ToLower(s.SensorKey)
		if strings.Contains(key, "coretemp") ||
			strings.Contains(key, "k10temp") ||
			strings.Contains(key, "zenpower") ||
			strings.Contains(key, "cpu") ||
			strings.Contains(key, "package") ||
			strings.Contains(key, "tctl") ||
			strings.Contains(key, "tdie") {
			if t > preferred {
				preferred = t
			}
		} else if t > fallback {
			fallback = t
		}
	}
	if preferred > 0 {
		return round2(preferred)
	}
	return round2(fallback)
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
