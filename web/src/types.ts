export type TrafficMode = 'both' | 'out' | 'in' | 'max'
export type BillingCycle = '' | 'monthly' | 'quarterly' | 'semiannual' | 'annual' | 'onetime'
export type ProbeType = 'tcp' | 'http'
export type MCPScope = 'read' | 'admin'

export interface TrafficStats {
  limit_bytes: number
  mode: TrafficMode
  reset_day: number
  cycle_start: number
  next_reset_at: number
  used_in: number
  used_out: number
  offset_bytes: number
  used_total: number
  remaining_bytes: number
  used_percent: number
}

export interface BillingInfo {
  price?: number
  currency?: string
  cycle?: BillingCycle
  expires_at?: number
}

export interface ProbeTarget {
  id: string
  name: string
  type: ProbeType
  target: string
  interval_sec: number
  enabled: boolean
  created_at: string
}

export interface ProbeResult {
  target_id: string
  ts: number
  latency_ms: number
  success: boolean
}

export interface ProbeSeries {
  target_id: string
  target_name: string
  type: ProbeType
  target: string
  avg_latency: number
  loss_percent: number
  points: ProbeResult[]
}

export interface HostInfo {
  hostname?: string
  public_ipv4?: string
  public_ipv6?: string
  geo_country_code?: string
  os: string
  platform: string
  platform_version: string
  arch: string
  kernel_version: string
  cpu_model: string
  cpu_cores: number
  mem_total: number
  swap_total: number
  disk_total: number
  boot_time: number
  agent_version: string
}

export interface MetricSnapshot {
  ts: number
  cpu_percent: number
  mem_used: number
  mem_total: number
  mem_percent: number
  swap_used: number
  swap_total: number
  disk_used: number
  disk_total: number
  disk_percent: number
  disk_read_speed: number
  disk_write_speed: number
  temperature: number
  load1: number
  load5: number
  load15: number
  net_in_speed: number
  net_out_speed: number
  net_in_total: number
  net_out_total: number
  uptime: number
  process_count: number
  tcp_conn_count: number
  udp_conn_count: number
}

export interface NodeOverview {
  id: string
  name: string
  group_name: string
  region: string
  note?: string
  sort_order: number
  online: boolean
  last_seen_at?: string
  host_info?: HostInfo
  latest?: MetricSnapshot
  traffic: TrafficStats
  billing?: BillingInfo
  created_at: string
}

export interface AdminNode {
  id: string
  name: string
  group_name: string
  region: string
  note: string
  token: string
  sort_order: number
  online: boolean
  traffic: TrafficStats
  billing?: BillingInfo
  host_info?: HostInfo
  last_seen_at?: string
  created_at: string
}

export interface BootstrapStatus {
  initialized: boolean
  site_name: string
  site_subtitle?: string
  public_url?: string
  public_view: boolean
  default_view_mode?: 'card' | 'table'
  offline_threshold_sec?: number
  retention_days: number
  mcp_enabled?: boolean
  authenticated: boolean
  username?: string
  version: string
}

export interface SiteSettings {
  site_name: string
  site_subtitle?: string
  public_url?: string
  public_view: boolean
  default_view_mode?: 'card' | 'table'
  offline_threshold_sec?: number
  retention_days: number
  mcp_enabled?: boolean
}

export interface SystemStatsResponse {
  stats: {
    db_size_bytes: number
    node_count: number
    metric_count: number
    probe_target_count: number
    probe_result_count: number
    mcp_token_count: number
    active_sessions: number
  }
  version: string
  commit: string
  uptime_sec: number
}

export interface PruneResponse {
  report: {
    metrics_deleted: number
    probes_deleted: number
    sessions_deleted: number
  }
  stats: SystemStatsResponse['stats']
}

export interface MCPToken {
  id: string
  name: string
  prefix: string
  scope: MCPScope
  last_used_at?: string
  created_at: string
}

export interface MCPTokenCreated extends MCPToken {
  token: string
}

export type TimeRange = '1h' | '6h' | '24h' | '7d'
