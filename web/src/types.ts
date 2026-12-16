export type TrafficMode = 'both' | 'out' | 'in' | 'max'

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

export interface HostInfo {
  hostname: string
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
  note: string
  sort_order: number
  online: boolean
  last_seen_at?: string
  host_info?: HostInfo
  latest?: MetricSnapshot
  traffic: TrafficStats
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
  host_info?: HostInfo
  last_seen_at?: string
  created_at: string
}

export interface BootstrapStatus {
  initialized: boolean
  site_name: string
  public_view: boolean
  retention_days: number
  authenticated: boolean
  username?: string
  version: string
}

export interface SiteSettings {
  site_name: string
  public_view: boolean
  retention_days: number
}

export type TimeRange = '1h' | '6h' | '24h' | '7d'
