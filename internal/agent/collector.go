package agent

import (
	"context"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/xiaoxura/pharos/internal/model"
)

type Collector struct {
	prevNetIn   uint64
	prevNetOut  uint64
	prevNetTime time.Time
	hasNetPrev  bool
}

func NewCollector() *Collector {
	c := &Collector{}
	// Prime CPU & network baseline so the first reported sample has real deltas.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = cpu.PercentWithContext(ctx, 0, false)
	if inB, outB, ok := readNetBytes(ctx); ok {
		c.prevNetIn = inB
		c.prevNetOut = outB
		c.prevNetTime = time.Now()
		c.hasNetPrev = true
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

	if pcts, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(pcts) > 0 {
		snap.CPUPercent = round2(clampPercent(pcts[0]))
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		snap.MemUsed = vm.Used
		snap.MemTotal = vm.Total
		snap.MemPercent = round2(clampPercent(vm.UsedPercent))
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

	if avg, err := load.AvgWithContext(ctx); err == nil {
		snap.Load1 = round2(avg.Load1)
		snap.Load5 = round2(avg.Load5)
		snap.Load15 = round2(avg.Load15)
	}

	if inB, outB, ok := readNetBytes(ctx); ok {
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

func readNetBytes(ctx context.Context) (inBytes uint64, outBytes uint64, ok bool) {
	stats, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return 0, 0, false
	}
	var allIn, allOut uint64
	var filtIn, filtOut uint64
	var hasPhysical bool

	for _, st := range stats {
		name := strings.ToLower(st.Name)
		if name == "lo" || strings.HasPrefix(name, "loopback") {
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
		return filtIn, filtOut, true
	}
	return allIn, allOut, true
}

func isVirtualIface(name string) bool {
	prefixes := []string{
		"veth", "docker", "br-", "virbr", "flannel", "cni", "cali", "kube", "tun", "tap", "wg", "tailscale",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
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
