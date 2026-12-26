package model

import "time"

const (
	TrafficModeBoth = "both" // inbound + outbound
	TrafficModeOut  = "out"  // outbound only
	TrafficModeIn   = "in"   // inbound only
	TrafficModeMax  = "max"  // max(inbound, outbound)

	ProbeTypeTCP  = "tcp"
	ProbeTypeHTTP = "http"
	ProbeTypeICMP = "icmp"
	ProbeTypeDNS  = "dns"
	ProbeTypeTLS  = "tls"

	MCPScopeRead  = "read"
	MCPScopeAdmin = "admin"
)

// TrafficConfig holds per-node billing cycle & quota configuration.
type TrafficConfig struct {
	LimitBytes      uint64 `json:"limit_bytes"`                 // 0 means unlimited
	Mode            string `json:"mode"`                        // both | out | in | max
	ResetDay        int    `json:"reset_day"`                   // 0 = never reset (cumulative), 1..31 = monthly reset/add day
	MonthlyAddBytes uint64 `json:"monthly_add_bytes,omitempty"` // >0 with ResetDay>0: never reset used, add this quota on ResetDay each month
}

// TrafficStats represents current billing cycle (or cumulative) traffic usage for a node.
type TrafficStats struct {
	LimitBytes      uint64  `json:"limit_bytes"`
	Mode            string  `json:"mode"`
	ResetDay        int     `json:"reset_day"`
	MonthlyAddBytes uint64  `json:"monthly_add_bytes,omitempty"`
	CycleStart      int64   `json:"cycle_start"`
	NextResetAt     int64   `json:"next_reset_at"`
	UsedIn          uint64  `json:"used_in"`
	UsedOut         uint64  `json:"used_out"`
	OffsetBytes     int64   `json:"offset_bytes"`
	UsedTotal       uint64  `json:"used_total"`
	RemainingBytes  uint64  `json:"remaining_bytes"`
	UsedPercent     float64 `json:"used_percent"`
	BootIn          uint64  `json:"boot_in,omitempty"`
	BootOut         uint64  `json:"boot_out,omitempty"`
}

// BillingInfo stores optional VPS renewal & cost metadata.
type BillingInfo struct {
	Price     float64 `json:"price,omitempty"`
	Currency  string  `json:"currency,omitempty"` // CNY | USD | EUR | HKD | JPY
	Cycle     string  `json:"cycle,omitempty"`    // monthly | quarterly | semiannual | annual | onetime
	ExpiresAt int64   `json:"expires_at,omitempty"`
	AutoRenew bool    `json:"auto_renew,omitempty"`
}

// ProbeTarget defines a network latency/loss target pushed to agents.
type ProbeTarget struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Type         string    `json:"type"`   // "tcp" | "http" | "icmp" | "dns" | "tls"
	Target       string    `json:"target"` // host:port for tcp/tls, URL for http, host/IP for icmp/dns
	IntervalSec  int       `json:"interval_sec"`
	Enabled      bool      `json:"enabled"`
	AllNodes     bool      `json:"all_nodes"`
	NodeIDs      []string  `json:"node_ids,omitempty"`
	ExpectStatus int       `json:"expect_status,omitempty"` // HTTP: 0 accepts <400, otherwise exact code
	Keyword      string    `json:"keyword,omitempty"`       // HTTP: optional response body keyword
	CreatedAt    time.Time `json:"created_at"`
}

// AppliesToNode reports whether this probe target should run on the given node.
func (p ProbeTarget) AppliesToNode(nodeID string) bool {
	if p.AllNodes {
		return true
	}
	for _, id := range p.NodeIDs {
		if id == nodeID {
			return true
		}
	}
	return false
}

// ProbeResult is a single probe measurement reported by an agent.
type ProbeResult struct {
	TargetID  string  `json:"target_id"`
	Timestamp int64   `json:"ts"`
	LatencyMs float64 `json:"latency_ms"` // -1 when failed/lost
	Success   bool    `json:"success"`
	Detail    string  `json:"detail,omitempty"`
	Extra     float64 `json:"extra,omitempty"` // e.g. TLS cert days left, DNS record count
}

// ProbeSeries groups historical points and summary stats for one target on a node.
type ProbeSeries struct {
	TargetID     string        `json:"target_id"`
	TargetName   string        `json:"target_name"`
	Type         string        `json:"type"`
	Target       string        `json:"target"`
	AvgLatency   float64       `json:"avg_latency"`
	LossPercent  float64       `json:"loss_percent"`
	LatestDetail string        `json:"latest_detail,omitempty"`
	LatestExtra  float64       `json:"latest_extra,omitempty"`
	Points       []ProbeResult `json:"points"`
}

// ProbeBarSlot represents one recent sample slot in a node card's 18-bar probe strip.
type ProbeBarSlot struct {
	LatencyMs   float64 `json:"ms"`
	LossPercent float64 `json:"loss,omitempty"`
}

// ProbeCardLine represents one row (e.g. "联通", "电信", "移动", or a custom probe) on a node card.
type ProbeCardLine struct {
	Key         string         `json:"key"`
	Name        string         `json:"name"`
	LatencyMs   float64        `json:"latency_ms"`
	LossPercent float64        `json:"loss_percent"`
	HasData     bool           `json:"has_data"`
	Bars        []ProbeBarSlot `json:"bars"`
}

// NodeProbeSummary groups the dashboard card-level latency & packet-loss lines for one node.
type NodeProbeSummary struct {
	Mode  string          `json:"mode"`  // "three_net" | "custom"
	Lines []ProbeCardLine `json:"lines"` // up to 3 lines
}

// HostInfo describes mostly static system metadata reported by an agent.
type HostInfo struct {
	Hostname        string `json:"hostname,omitempty"`
	PublicIPv4      string `json:"public_ipv4,omitempty"`
	PublicIPv6      string `json:"public_ipv6,omitempty"`
	GeoCountryCode  string `json:"geo_country_code,omitempty"`
	OS              string `json:"os"`
	Platform        string `json:"platform"`
	PlatformVersion string `json:"platform_version"`
	Arch            string `json:"arch"`
	KernelVersion   string `json:"kernel_version"`
	CPUModel        string `json:"cpu_model"`
	CPUCores        int    `json:"cpu_cores"`
	MemTotal        uint64 `json:"mem_total"`
	SwapTotal       uint64 `json:"swap_total"`
	DiskTotal       uint64 `json:"disk_total"`
	BootTime        uint64 `json:"boot_time"`
	AgentVersion    string `json:"agent_version"`
}

// MetricSnapshot is a single point-in-time telemetry sample from an agent.
type MetricSnapshot struct {
	Timestamp      int64         `json:"ts"`
	CPUPercent     float64       `json:"cpu_percent"`
	MemUsed        uint64        `json:"mem_used"`
	MemTotal       uint64        `json:"mem_total"`
	MemPercent     float64       `json:"mem_percent"`
	SwapUsed       uint64        `json:"swap_used"`
	SwapTotal      uint64        `json:"swap_total"`
	DiskUsed       uint64        `json:"disk_used"`
	DiskTotal      uint64        `json:"disk_total"`
	DiskPercent    float64       `json:"disk_percent"`
	DiskReadSpeed  uint64        `json:"disk_read_speed"`  // bytes/sec
	DiskWriteSpeed uint64        `json:"disk_write_speed"` // bytes/sec
	Temperature    float64       `json:"temperature"`      // Celsius, 0 when unavailable
	Load1          float64       `json:"load1"`
	Load5          float64       `json:"load5"`
	Load15         float64       `json:"load15"`
	NetInSpeed     uint64        `json:"net_in_speed"`  // bytes/sec
	NetOutSpeed    uint64        `json:"net_out_speed"` // bytes/sec
	NetInTotal     uint64        `json:"net_in_total"`  // cumulative bytes
	NetOutTotal    uint64        `json:"net_out_total"` // cumulative bytes
	Uptime         uint64        `json:"uptime"`        // seconds
	ProcessCount   uint64        `json:"process_count"`
	TCPConnCount   int           `json:"tcp_conn_count"`
	UDPConnCount   int           `json:"udp_conn_count"`
	Detail         *MetricDetail `json:"detail,omitempty"`
}

type DiskDetail struct {
	Device  string  `json:"device"`
	Mount   string  `json:"mount"`
	FSType  string  `json:"fstype"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Percent float64 `json:"percent"`
}

type NetDetail struct {
	Name     string `json:"name"`
	InSpeed  uint64 `json:"in_speed"`
	OutSpeed uint64 `json:"out_speed"`
	InTotal  uint64 `json:"in_total"`
	OutTotal uint64 `json:"out_total"`
}

type ProcessDetail struct {
	PID    int32   `json:"pid"`
	Name   string  `json:"name"`
	CPUPct float64 `json:"cpu_percent"`
	MemPct float64 `json:"mem_percent"`
	RSS    uint64  `json:"rss"`
}

type PortDetail struct {
	Proto   string `json:"proto"`
	Addr    string `json:"addr"`
	Port    int    `json:"port"`
	PID     int32  `json:"pid"`
	Process string `json:"process,omitempty"`
}

type ContainerDetail struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	State  string `json:"state"`
	Status string `json:"status"`
}

type ServiceDetail struct {
	Unit        string `json:"unit"`
	State       string `json:"state"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
}

type RAIDDetail struct {
	Device   string `json:"device"`
	Status   string `json:"status"`
	Degraded bool   `json:"degraded"`
}

type SmartDetail struct {
	Device  string `json:"device"`
	Health  string `json:"health"`
	Healthy bool   `json:"healthy"`
}

// MetricDetail carries higher-cardinality live inspection data reported with metrics.
type MetricDetail struct {
	CPUPerCore     []float64         `json:"cpu_per_core,omitempty"`
	Disks          []DiskDetail      `json:"disks,omitempty"`
	Nets           []NetDetail       `json:"nets,omitempty"`
	Processes      []ProcessDetail   `json:"processes,omitempty"`
	Ports          []PortDetail      `json:"ports,omitempty"`
	Containers     []ContainerDetail `json:"containers,omitempty"`
	FailedServices []ServiceDetail   `json:"failed_services,omitempty"`
	RAID           []RAIDDetail      `json:"raid,omitempty"`
	SMART          []SmartDetail     `json:"smart,omitempty"`
}

// NodeGroup represents an explicitly managed node group with display sort order.
type NodeGroup struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	NodeCount int       `json:"node_count"`
	CreatedAt time.Time `json:"created_at"`
}

// Node represents a managed server registered in the controller.
type Node struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	GroupName    string       `json:"group_name"`
	Region       string       `json:"region"`
	Tags             string       `json:"tags,omitempty"`
	Note             string       `json:"note"`
	HideForGuest     bool         `json:"hide_for_guest,omitempty"`
	BandwidthInMbps  int          `json:"bandwidth_in_mbps,omitempty"`
	BandwidthOutMbps int          `json:"bandwidth_out_mbps,omitempty"`
	Token            string       `json:"token,omitempty"`
	SortOrder    int          `json:"sort_order"`
	Traffic      TrafficStats `json:"traffic"`
	Billing      BillingInfo  `json:"billing"`
	HostInfo     *HostInfo    `json:"host_info,omitempty"`
	LastSeenAt   *time.Time   `json:"last_seen_at,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// NodeOverview combines stored node metadata with live status and latest snapshot.
type NodeOverview struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	GroupName    string          `json:"group_name"`
	Region       string          `json:"region"`
	Tags             string          `json:"tags,omitempty"`
	Note             string          `json:"note,omitempty"`
	HideForGuest     bool            `json:"hide_for_guest,omitempty"`
	BandwidthInMbps  int             `json:"bandwidth_in_mbps,omitempty"`
	BandwidthOutMbps int             `json:"bandwidth_out_mbps,omitempty"`
	SortOrder        int             `json:"sort_order"`
	Online       bool            `json:"online"`
	LastSeenAt   *time.Time      `json:"last_seen_at,omitempty"`
	HostInfo     *HostInfo       `json:"host_info,omitempty"`
	Latest       *MetricSnapshot   `json:"latest,omitempty"`
	Traffic      TrafficStats      `json:"traffic"`
	Billing      BillingInfo       `json:"billing"`
	Probes       *NodeProbeSummary `json:"probes,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	Uptime30d    float64           `json:"uptime_30d,omitempty"`
}

// AgentMessage is the envelope sent over WebSocket from Agent to Server.
type AgentMessage struct {
	Type         string          `json:"type"` // "hello", "metrics", "probe_results", "ping"
	HostInfo     *HostInfo       `json:"host_info,omitempty"`
	Metrics      *MetricSnapshot `json:"metrics,omitempty"`
	ProbeResults []ProbeResult   `json:"probe_results,omitempty"`
}

// ServerMessage is the envelope sent over WebSocket from Server to Agent.
type ServerMessage struct {
	Type    string        `json:"type"` // "ack", "pong", "probes", "update", "error"
	Message string        `json:"message,omitempty"`
	Probes  []ProbeTarget `json:"probes,omitempty"`
	Source  string        `json:"source,omitempty"` // optional override for "update": "auto" | "controller" | "github"
}

// BootstrapStatus tells the frontend whether initial setup is needed and auth state.
type BootstrapStatus struct {
	Initialized         bool   `json:"initialized"`
	SetupTokenRequired  bool   `json:"setup_token_required,omitempty"`
	SiteName            string `json:"site_name"`
	SiteSubtitle        string `json:"site_subtitle"`
	PublicURL           string `json:"public_url,omitempty"`
	GitHubMirror        string `json:"github_mirror,omitempty"`
	PublicView          bool   `json:"public_view"`
	DefaultViewMode     string `json:"default_view_mode"`
	OfflineThresholdSec int    `json:"offline_threshold_sec"`
	RetentionDays       int    `json:"retention_days"`
	MCPEnabled          bool   `json:"mcp_enabled"`
	Authenticated       bool   `json:"authenticated"`
	Username            string `json:"username,omitempty"`
	Version             string `json:"version"`
	AgentVersion        string `json:"agent_version,omitempty"`
}

// MCPToken represents a scoped API token used by external AI agents over MCP.
type MCPToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scope      string     `json:"scope"` // "read" | "admin"
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// MCPTokenCreated is returned once when a new MCP token is minted.
type MCPTokenCreated struct {
	MCPToken
	Token string `json:"token"`
}

// AlertEvent is a persisted firing or resolved alert occurrence.
type AlertEvent struct {
	ID         int64   `json:"id"`
	NodeID     string  `json:"node_id"`
	NodeName   string  `json:"node_name"`
	Kind       string  `json:"kind"`
	Severity   string  `json:"severity"`
	Status     string  `json:"status"` // "firing" | "resolved"
	Title      string  `json:"title"`
	Message    string  `json:"message"`
	Value      float64 `json:"value"`
	Threshold  float64 `json:"threshold"`
	StartedAt  int64   `json:"started_at"`
	ResolvedAt int64   `json:"resolved_at,omitempty"`
	NotifiedAt int64   `json:"notified_at,omitempty"`
}

// Incident represents a public notice, incident or maintenance window.
type Incident struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	Kind      string `json:"kind"`  // maintenance | incident | notice
	Level     string `json:"level"` // info | warning | critical
	StartsAt  int64  `json:"starts_at"`
	EndsAt    int64  `json:"ends_at"`
	Active    bool   `json:"active"`
	CreatedAt int64  `json:"created_at"`
}
