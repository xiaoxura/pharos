package agent

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/xiaoxura/pharos/internal/model"
)

const detailInterval = 10 * time.Second

var raidDegradedPattern = regexp.MustCompile(`\[[U_]*_[U_]*\]`)

type ifaceSample struct {
	rx uint64
	tx uint64
}

type procSample struct {
	pid    int32
	name   string
	cpu    float64
	memPct float64
	rss    uint64
}

// attachDetail refreshes the lower-frequency hardware/process inspection payload and
// attaches it to the snapshot.
func (c *Collector) attachDetail(ctx context.Context, snap *model.MetricSnapshot, now time.Time) {
	if c.detail != nil && now.Sub(c.lastDetail) < detailInterval {
		snap.Detail = c.detail
		return
	}
	d := &model.MetricDetail{}
	if len(c.cpuPerCore) > 0 {
		d.CPUPerCore = append([]float64(nil), c.cpuPerCore...)
	}
	d.Disks = c.collectDisks(ctx)
	d.Nets = c.collectNets(ctx, now)
	d.Processes = c.collectProcesses(ctx, now)
	d.Ports = c.collectPorts(ctx)
	d.Containers = collectDocker(ctx)
	d.FailedServices = collectFailedServices(ctx)
	if runtime.GOOS == "linux" {
		d.RAID = collectRAID()
		d.SMART = c.collectSMART(ctx, now)
	}
	c.detail = d
	c.lastDetail = now
	snap.Detail = d
}

func (c *Collector) collectDisks(ctx context.Context) []model.DiskDetail {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		if u, err := disk.UsageWithContext(ctx, "/"); err == nil && u.Total > 0 {
			return []model.DiskDetail{{
				Mount: "/", Total: u.Total, Used: u.Used,
				Percent: round2(clampPercent(float64(u.Used) / float64(u.Total) * 100)),
			}}
		}
		return nil
	}
	seenDev := make(map[string]struct{})
	var out []model.DiskDetail
	for _, p := range parts {
		if isIgnoredFS(p.Fstype) || isIgnoredMount(p.Mountpoint) {
			continue
		}
		key := p.Device
		if key == "" {
			key = p.Mountpoint
		}
		if _, dup := seenDev[key]; dup {
			continue
		}
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		seenDev[key] = struct{}{}
		out = append(out, model.DiskDetail{
			Device:  p.Device,
			Mount:   p.Mountpoint,
			FSType:  p.Fstype,
			Total:   u.Total,
			Used:    u.Used,
			Percent: round2(clampPercent(u.UsedPercent)),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

func (c *Collector) collectNets(ctx context.Context, now time.Time) []model.NetDetail {
	stats, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return nil
	}
	dt := 0.0
	if !c.prevIfaceTime.IsZero() {
		dt = now.Sub(c.prevIfaceTime).Seconds()
	}
	next := make(map[string]ifaceSample, len(stats))
	var out []model.NetDetail
	for _, st := range stats {
		low := strings.ToLower(st.Name)
		if low == "lo" || strings.HasPrefix(low, "loopback") {
			continue
		}
		next[st.Name] = ifaceSample{rx: st.BytesRecv, tx: st.BytesSent}
		if isVirtualIface(low) {
			continue
		}
		nd := model.NetDetail{Name: st.Name, InTotal: st.BytesRecv, OutTotal: st.BytesSent}
		if dt > 0.1 {
			if prev, ok := c.prevIfaces[st.Name]; ok {
				if st.BytesRecv >= prev.rx {
					nd.InSpeed = uint64(float64(st.BytesRecv-prev.rx) / dt)
				}
				if st.BytesSent >= prev.tx {
					nd.OutSpeed = uint64(float64(st.BytesSent-prev.tx) / dt)
				}
			}
		}
		out = append(out, nd)
	}
	c.prevIfaces = next
	c.prevIfaceTime = now
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func (c *Collector) collectProcesses(ctx context.Context, now time.Time) []model.ProcessDetail {
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil
	}
	dt := 0.0
	if !c.prevProcTime.IsZero() {
		dt = now.Sub(c.prevProcTime).Seconds()
	}
	newTimes := make(map[int32]float64, len(procs))
	samples := make([]procSample, 0, len(procs))
	for _, p := range procs {
		ts, err := p.TimesWithContext(ctx)
		if err != nil {
			continue
		}
		total := ts.User + ts.System
		newTimes[p.Pid] = total
		var cpuPct float64
		if dt > 0.1 {
			if prev, ok := c.prevProcTimes[p.Pid]; ok && total >= prev {
				cpuPct = (total - prev) / dt * 100
			}
		}
		name, _ := p.NameWithContext(ctx)
		var rss uint64
		var memPct float64
		if mi, err := p.MemoryInfoWithContext(ctx); err == nil && mi != nil {
			rss = mi.RSS
			if c.lastMemTotal > 0 {
				memPct = float64(mi.RSS) / float64(c.lastMemTotal) * 100
			}
		}
		samples = append(samples, procSample{
			pid: p.Pid, name: name,
			cpu: round2(clampPercent(cpuPct)), memPct: round2(memPct), rss: rss,
		})
	}
	c.prevProcTimes = newTimes
	c.prevProcTime = now
	sort.Slice(samples, func(i, j int) bool {
		if samples[i].cpu != samples[j].cpu {
			return samples[i].cpu > samples[j].cpu
		}
		return samples[i].rss > samples[j].rss
	})
	if len(samples) > 5 {
		samples = samples[:5]
	}
	out := make([]model.ProcessDetail, 0, len(samples))
	for _, s := range samples {
		out = append(out, model.ProcessDetail{
			PID: s.pid, Name: s.name, CPUPct: s.cpu, MemPct: s.memPct, RSS: s.rss,
		})
	}
	return out
}

func (c *Collector) collectPorts(ctx context.Context) []model.PortDetail {
	seen := make(map[string]bool)
	var out []model.PortDetail
	add := func(proto string, conn gnet.ConnectionStat) {
		if len(out) >= 500 {
			return
		}
		addr := conn.Laddr.IP
		port := conn.Laddr.Port
		if port == 0 {
			return
		}
		key := proto + "|" + addr + "|" + strconv.Itoa(int(port))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, model.PortDetail{
			Proto: proto, Addr: addr, Port: int(port), PID: conn.Pid,
		})
	}
	if conns, err := gnet.ConnectionsWithContext(ctx, "tcp"); err == nil {
		for _, conn := range conns {
			if strings.EqualFold(conn.Status, "LISTEN") {
				add("tcp", conn)
			}
		}
	}
	if conns, err := gnet.ConnectionsWithContext(ctx, "udp"); err == nil {
		for _, conn := range conns {
			if conn.Raddr.IP == "" || conn.Raddr.IP == "0.0.0.0" || conn.Raddr.IP == "::" {
				add("udp", conn)
			}
		}
	}
	// Sort deterministically before truncating so low-numbered service ports are never dropped.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Proto != out[j].Proto {
			return out[i].Proto < out[j].Proto
		}
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].Addr < out[j].Addr
	})
	if len(out) > 50 {
		out = out[:50]
	}
	names := make(map[int32]string)
	for i := range out {
		if out[i].PID <= 0 {
			continue
		}
		if name, ok := names[out[i].PID]; ok {
			out[i].Process = name
			continue
		}
		if p, err := process.NewProcess(out[i].PID); err == nil {
			if name, err := p.NameWithContext(ctx); err == nil {
				names[out[i].PID] = name
				out[i].Process = name
			}
		}
	}
	return out
}

type dockerContainer struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	Image  string   `json:"Image"`
	State  string   `json:"State"`
	Status string   `json:"Status"`
}

func collectDocker(ctx context.Context) []model.ContainerDetail {
	if runtime.GOOS == "windows" {
		return nil
	}
	socket := os.Getenv("DOCKER_SOCKET")
	if socket == "" {
		socket = "/var/run/docker.sock"
	}
	if _, err := os.Stat(socket); err != nil {
		return nil
	}
	transport := &http.Transport{
		DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 2 * time.Second}
			return d.DialContext(dctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	defer transport.CloseIdleConnections()
	dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var raw []dockerContainer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&raw); err != nil {
		return nil
	}
	sort.Slice(raw, func(i, j int) bool {
		ir := raw[i].State == "running"
		jr := raw[j].State == "running"
		if ir != jr {
			return ir
		}
		ni, nj := "", ""
		if len(raw[i].Names) > 0 {
			ni = raw[i].Names[0]
		}
		if len(raw[j].Names) > 0 {
			nj = raw[j].Names[0]
		}
		return ni < nj
	})
	if len(raw) > 30 {
		raw = raw[:30]
	}
	out := make([]model.ContainerDetail, 0, len(raw))
	for _, c := range raw {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		id := c.ID
		if len(id) > 12 {
			id = id[:12]
		}
		out = append(out, model.ContainerDetail{
			ID: id, Name: name, Image: c.Image, State: c.State, Status: c.Status,
		})
	}
	return out
}

func collectFailedServices(ctx context.Context) []model.ServiceDetail {
	if runtime.GOOS != "linux" {
		return nil
	}
	path, err := exec.LookPath("systemctl")
	if err != nil {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	outBytes, err := exec.CommandContext(sctx, path, "--failed", "--no-legend", "--plain", "--no-pager").Output()
	if err != nil && len(outBytes) == 0 {
		return nil
	}
	var out []model.ServiceDetail
	for _, line := range strings.Split(string(outBytes), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		out = append(out, model.ServiceDetail{
			Unit: fields[0], State: fields[2], Sub: fields[3], Description: desc,
		})
		if len(out) >= 20 {
			break
		}
	}
	return out
}

func collectRAID() []model.RAIDDetail {
	data, err := os.ReadFile("/proc/mdstat")
	if err != nil {
		return nil
	}
	var out []model.RAIDDetail
	var cur *model.RAIDDetail
	var block strings.Builder
	flush := func() {
		if cur == nil {
			return
		}
		text := block.String()
		cur.Degraded = raidDegradedPattern.MatchString(text) || strings.Contains(text, "(F)")
		out = append(out, *cur)
		cur = nil
		block.Reset()
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "md") && strings.Contains(line, " : ") {
			flush()
			parts := strings.SplitN(line, " : ", 2)
			cur = &model.RAIDDetail{Device: strings.TrimSpace(parts[0]), Status: strings.TrimSpace(parts[1])}
			block.WriteString(line)
			block.WriteByte('\n')
		} else if cur != nil {
			if strings.TrimSpace(line) == "" {
				flush()
			} else {
				block.WriteString(line)
				block.WriteByte('\n')
			}
		}
	}
	flush()
	return out
}

func (c *Collector) collectSMART(ctx context.Context, now time.Time) []model.SmartDetail {
	if !c.lastSmart.IsZero() && now.Sub(c.lastSmart) < 10*time.Minute {
		return c.smartCache
	}
	c.lastSmart = now
	path, err := exec.LookPath("smartctl")
	if err != nil {
		return nil
	}
	counters, err := disk.IOCountersWithContext(ctx)
	if err != nil {
		return nil
	}
	var devices []string
	for name := range counters {
		low := strings.ToLower(name)
		if wholeDiskPattern.MatchString(low) {
			devices = append(devices, low)
		}
	}
	sort.Strings(devices)
	if len(devices) > 8 {
		devices = devices[:8]
	}
	var out []model.SmartDetail
	for _, dev := range devices {
		sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		res, _ := exec.CommandContext(sctx, path, "-H", "--nocheck=standby", "/dev/"+dev).CombinedOutput()
		cancel()
		health, healthy, ok := parseSMARTHealth(string(res))
		if !ok {
			continue
		}
		out = append(out, model.SmartDetail{Device: dev, Health: health, Healthy: healthy})
	}
	c.smartCache = out
	return out
}

// parseSMARTHealth extracts the SMART health status strictly from health summary lines
// so unrelated words (e.g. "BROKEN", "INVOKED") never trigger false-positive "OK" matches.
func parseSMARTHealth(output string) (health string, healthy bool, found bool) {
	for _, line := range strings.Split(output, "\n") {
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "overall-health") &&
			!strings.Contains(lower, "health status") &&
			!strings.Contains(lower, "smart status") {
			continue
		}
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		val := strings.TrimSpace(line[idx+1:])
		if val == "" {
			continue
		}
		upper := strings.ToUpper(val)
		switch {
		case strings.Contains(upper, "FAILED"):
			return val, false, true
		case strings.Contains(upper, "PASSED"), upper == "OK", strings.HasPrefix(upper, "OK "):
			return val, true, true
		}
	}
	return "", false, false
}
