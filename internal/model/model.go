package model

import "time"

const (
	TrafficModeBoth = "both" // inbound + outbound
	TrafficModeOut  = "out"  // outbound only
	TrafficModeIn   = "in"   // inbound only
	TrafficModeMax  = "max"  // max(inbound, outbound)

	ProbeTypeTCP  = "tcp"
	ProbeTypeHTTP = "http"

	MCPScopeRead  = "read"
	MCPScopeAdmin = "admin"
)

// TrafficConfig holds per-node billing cycle & quota configuration.
type TrafficConfig struct {
	LimitBytes uint64 `json:"limit_bytes"` // 0 means unlimited
	Mode       string `json:"mode"`        // both | out | in | max
	ResetDay   int    `json:"reset_day"`   // 1..31
}

// TrafficStats represents current billing cycle traffic usage for a node.
type TrafficStats struct {
	LimitBytes     uint64  `json:"limit_bytes"`
	Mode           string  `json:"mode"`
	ResetDay       int     `json:"reset_day"`
	CycleStart     int64   `json:"cycle_start"`
	NextResetAt    int64   `json:"next_reset_at"`
	UsedIn         uint64  `json:"used_in"`
	UsedOut        uint64  `json:"used_out"`
	OffsetBytes    int64   `json:"offset_bytes"`
	UsedTotal      uint64  `json:"used_total"`
	RemainingBytes uint64  `json:"remaining_bytes"`
	UsedPercent    float64 `json:"used_percent"`
}

// BillingInfo stores optional VPS renewal & cost metadata (price/currency redacted for guests).
type BillingInfo struct {
	Price     float64 `json:"price,omitempty"`
	Currency  string  `json:"currency,omitempty"` // CNY | USD | EUR | HKD | JPY
	Cycle     string  `json:"cycle,omitempty"`    // monthly | quarterly | semiannual | annual | onetime
	ExpiresAt int64   `json:"expires_at,omitempty"`
}

// ProbeTarget defines a network latency/loss target pushed to agents.
type ProbeTarget struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"`   // "tcp" | "http"
	Target      string    `json:"target"` // host:port for tcp, full http(s):// URL for http
	IntervalSec int       `json:"interval_sec"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
}

// ProbeResult is a single probe measurement reported by an agent.
type ProbeResult struct {
	TargetID  string  `json:"target_id"`
	Timestamp int64   `json:"ts"`
	LatencyMs float64 `json:"latency_ms"` // -1 when failed/lost
	Success   bool    `json:"success"`
}

// ProbeSeries groups historical points and summary stats for one target on a node.
type ProbeSeries struct {
	TargetID    string        `json:"target_id"`
	TargetName  string        `json:"target_name"`
	Type        string        `json:"type"`
	Target      string        `json:"target"`
	AvgLatency  float64       `json:"avg_latency"`
	LossPercent float64       `json:"loss_percent"`
	Points      []ProbeResult `json:"points"`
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
	Timestamp      int64   `json:"ts"`
	CPUPercent     float64 `json:"cpu_percent"`
	MemUsed        uint64  `json:"mem_used"`
	MemTotal       uint64  `json:"mem_total"`
	MemPercent     float64 `json:"mem_percent"`
	SwapUsed       uint64  `json:"swap_used"`
	SwapTotal      uint64  `json:"swap_total"`
	DiskUsed       uint64  `json:"disk_used"`
	DiskTotal      uint64  `json:"disk_total"`
	DiskPercent    float64 `json:"disk_percent"`
	DiskReadSpeed  uint64  `json:"disk_read_speed"`  // bytes/sec
	DiskWriteSpeed uint64  `json:"disk_write_speed"` // bytes/sec
	Temperature    float64 `json:"temperature"`      // Celsius, 0 when unavailable
	Load1          float64 `json:"load1"`
	Load5          float64 `json:"load5"`
	Load15         float64 `json:"load15"`
	NetInSpeed     uint64  `json:"net_in_speed"`  // bytes/sec
	NetOutSpeed    uint64  `json:"net_out_speed"` // bytes/sec
	NetInTotal     uint64  `json:"net_in_total"`  // cumulative bytes
	NetOutTotal    uint64  `json:"net_out_total"` // cumulative bytes
	Uptime         uint64  `json:"uptime"`        // seconds
	ProcessCount   uint64  `json:"process_count"`
	TCPConnCount   int     `json:"tcp_conn_count"`
	UDPConnCount   int     `json:"udp_conn_count"`
}

// Node represents a managed server registered in the controller.
type Node struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	GroupName  string       `json:"group_name"`
	Region     string       `json:"region"`
	Note       string       `json:"note"`
	Token      string       `json:"token,omitempty"`
	SortOrder  int          `json:"sort_order"`
	Traffic    TrafficStats `json:"traffic"`
	Billing    BillingInfo  `json:"billing"`
	HostInfo   *HostInfo    `json:"host_info,omitempty"`
	LastSeenAt *time.Time   `json:"last_seen_at,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
}

// NodeOverview combines stored node metadata with live status and latest snapshot.
type NodeOverview struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	GroupName  string          `json:"group_name"`
	Region     string          `json:"region"`
	Note       string          `json:"note,omitempty"`
	SortOrder  int             `json:"sort_order"`
	Online     bool            `json:"online"`
	LastSeenAt *time.Time      `json:"last_seen_at,omitempty"`
	HostInfo   *HostInfo       `json:"host_info,omitempty"`
	Latest     *MetricSnapshot `json:"latest,omitempty"`
	Traffic    TrafficStats    `json:"traffic"`
	Billing    BillingInfo     `json:"billing"`
	CreatedAt  time.Time       `json:"created_at"`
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
	Type    string        `json:"type"` // "ack", "pong", "probes", "error"
	Message string        `json:"message,omitempty"`
	Probes  []ProbeTarget `json:"probes,omitempty"`
}

// BootstrapStatus tells the frontend whether initial setup is needed and auth state.
type BootstrapStatus struct {
	Initialized         bool   `json:"initialized"`
	SiteName            string `json:"site_name"`
	SiteSubtitle        string `json:"site_subtitle"`
	PublicURL           string `json:"public_url,omitempty"`
	PublicView          bool   `json:"public_view"`
	DefaultViewMode     string `json:"default_view_mode"`
	OfflineThresholdSec int    `json:"offline_threshold_sec"`
	RetentionDays       int    `json:"retention_days"`
	MCPEnabled          bool   `json:"mcp_enabled"`
	Authenticated       bool   `json:"authenticated"`
	Username            string `json:"username,omitempty"`
	Version             string `json:"version"`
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
