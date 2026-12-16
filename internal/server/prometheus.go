package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/version"
)

func promEscape(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return v
}

// prometheusAuth reports whether the scrape is allowed and whether the caller holds
// authenticated admin/MCP credentials (which may view billing expiration metrics).
func (s *Server) prometheusAuth(r *http.Request) (allowed bool, authed bool) {
	if _, _, ok := s.currentSession(r); ok {
		return true, true
	}
	cfg, cfgErr := s.store.GetSettings(r.Context())
	token := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		token = strings.TrimSpace(token[7:])
	} else {
		token = strings.TrimSpace(r.Header.Get("X-API-Key"))
	}
	if token != "" && cfgErr == nil && cfg.MCPEnabled {
		if _, ok, err := s.store.VerifyMCPToken(r.Context(), token); err == nil && ok {
			return true, true
		}
	}
	if cfgErr == nil && cfg.PublicView {
		return true, false
	}
	return false, false
}

func (s *Server) handlePrometheus(w http.ResponseWriter, r *http.Request) {
	allowed, authed := s.prometheusAuth(r)
	if !allowed {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	nodes, err := s.hub.BuildOverviews(r.Context(), authed)
	if err != nil {
		http.Error(w, "failed to load nodes", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	labels := make([]string, len(nodes))
	for i, n := range nodes {
		labels[i] = fmt.Sprintf(`node_id="%s",node="%s",group="%s",region="%s"`,
			promEscape(n.ID), promEscape(n.Name), promEscape(n.GroupName), promEscape(n.Region))
	}

	var b strings.Builder
	write := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	write("# HELP pharos_build_info Pharos build information.\n# TYPE pharos_build_info gauge\n")
	write("pharos_build_info{version=\"%s\"} 1\n", promEscape(version.Version))

	emitFamily := func(name, help, typ string, fn func(i int, n model.NodeOverview)) {
		write("# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
		for i, n := range nodes {
			fn(i, n)
		}
	}

	emitFamily("pharos_node_online", "Whether the agent is online (1) or offline (0).", "gauge", func(i int, n model.NodeOverview) {
		v := 0
		if n.Online {
			v = 1
		}
		write("pharos_node_online{%s} %d\n", labels[i], v)
	})
	emitFamily("pharos_node_uptime_30d_percent", "Node 30-day availability percentage.", "gauge", func(i int, n model.NodeOverview) {
		write("pharos_node_uptime_30d_percent{%s} %.2f\n", labels[i], n.Uptime30d)
	})
	emitFamily("pharos_node_traffic_used_bytes", "Traffic bytes consumed in current billing cycle.", "gauge", func(i int, n model.NodeOverview) {
		write("pharos_node_traffic_used_bytes{%s} %d\n", labels[i], n.Traffic.UsedTotal)
	})
	emitFamily("pharos_node_traffic_limit_bytes", "Configured traffic quota in bytes (0 means unlimited).", "gauge", func(i int, n model.NodeOverview) {
		write("pharos_node_traffic_limit_bytes{%s} %d\n", labels[i], n.Traffic.LimitBytes)
	})
	emitFamily("pharos_node_traffic_used_percent", "Percentage of traffic quota used in current cycle.", "gauge", func(i int, n model.NodeOverview) {
		write("pharos_node_traffic_used_percent{%s} %.2f\n", labels[i], n.Traffic.UsedPercent)
	})

	if authed {
		hasExpires := false
		for _, n := range nodes {
			if n.Billing.ExpiresAt > 0 {
				hasExpires = true
				break
			}
		}
		if hasExpires {
			emitFamily("pharos_node_billing_expires_timestamp_seconds", "Unix timestamp when the node subscription expires.", "gauge", func(i int, n model.NodeOverview) {
				if n.Billing.ExpiresAt > 0 {
					write("pharos_node_billing_expires_timestamp_seconds{%s} %d\n", labels[i], n.Billing.ExpiresAt)
				}
			})
		}
	}

	emitLatestFloat := func(name, help string, get func(m *model.MetricSnapshot) float64) {
		emitFamily(name, help, "gauge", func(i int, n model.NodeOverview) {
			if n.Latest != nil {
				write("%s{%s} %.2f\n", name, labels[i], get(n.Latest))
			}
		})
	}
	emitLatestUint := func(name, help string, get func(m *model.MetricSnapshot) uint64) {
		emitFamily(name, help, "gauge", func(i int, n model.NodeOverview) {
			if n.Latest != nil {
				write("%s{%s} %d\n", name, labels[i], get(n.Latest))
			}
		})
	}

	emitLatestFloat("pharos_node_cpu_percent", "CPU usage percentage.", func(m *model.MetricSnapshot) float64 { return m.CPUPercent })
	emitLatestUint("pharos_node_mem_used_bytes", "Used memory in bytes.", func(m *model.MetricSnapshot) uint64 { return m.MemUsed })
	emitLatestUint("pharos_node_mem_total_bytes", "Total memory in bytes.", func(m *model.MetricSnapshot) uint64 { return m.MemTotal })
	emitLatestFloat("pharos_node_mem_percent", "Memory usage percentage.", func(m *model.MetricSnapshot) float64 { return m.MemPercent })
	emitLatestUint("pharos_node_disk_used_bytes", "Used disk space in bytes.", func(m *model.MetricSnapshot) uint64 { return m.DiskUsed })
	emitLatestUint("pharos_node_disk_total_bytes", "Total disk space in bytes.", func(m *model.MetricSnapshot) uint64 { return m.DiskTotal })
	emitLatestFloat("pharos_node_disk_percent", "Disk usage percentage.", func(m *model.MetricSnapshot) float64 { return m.DiskPercent })
	emitLatestUint("pharos_node_net_in_bytes_per_second", "Inbound network throughput in bytes/sec.", func(m *model.MetricSnapshot) uint64 { return m.NetInSpeed })
	emitLatestUint("pharos_node_net_out_bytes_per_second", "Outbound network throughput in bytes/sec.", func(m *model.MetricSnapshot) uint64 { return m.NetOutSpeed })
	emitLatestFloat("pharos_node_load1", "1-minute system load average.", func(m *model.MetricSnapshot) float64 { return m.Load1 })
	emitLatestFloat("pharos_node_load5", "5-minute system load average.", func(m *model.MetricSnapshot) float64 { return m.Load5 })
	emitLatestFloat("pharos_node_load15", "15-minute system load average.", func(m *model.MetricSnapshot) float64 { return m.Load15 })
	emitLatestFloat("pharos_node_temperature_celsius", "Host sensor temperature in Celsius.", func(m *model.MetricSnapshot) float64 { return m.Temperature })
	emitLatestUint("pharos_node_uptime_seconds", "System uptime in seconds.", func(m *model.MetricSnapshot) uint64 { return m.Uptime })
	emitLatestUint("pharos_node_process_count", "Number of running processes.", func(m *model.MetricSnapshot) uint64 { return m.ProcessCount })
	emitLatestUint("pharos_node_tcp_connections", "Number of active TCP connections.", func(m *model.MetricSnapshot) uint64 { return uint64(max(0, m.TCPConnCount)) })
	emitLatestUint("pharos_node_udp_connections", "Number of active UDP sockets.", func(m *model.MetricSnapshot) uint64 { return uint64(max(0, m.UDPConnCount)) })

	_, _ = w.Write([]byte(b.String()))
}
