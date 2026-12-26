export type TrafficMode = 'both' | 'out' | 'in' | 'max'
export type BillingCycle = '' | 'monthly' | 'quarterly' | 'semiannual' | 'annual' | 'onetime'
export type ProbeType = 'tcp' | 'http' | 'icmp' | 'dns' | 'tls'
export type MCPScope = 'read' | 'admin'

export interface TrafficStats {
  limit_bytes: number
  mode: TrafficMode
  reset_day: number
  monthly_add_bytes?: number
  cycle_start: number
  next_reset_at: number
  used_in: number
  used_out: number
  offset_bytes: number
  used_total: number
  remaining_bytes: number
  used_percent: number
  boot_in?: number
  boot_out?: number
}

export interface BillingInfo {
  price?: number
  currency?: string
  cycle?: BillingCycle
  expires_at?: number
  auto_renew?: boolean
}

export interface ProbeTarget {
  id: string
  name: string
  type: ProbeType
  target: string
  interval_sec: number
  enabled: boolean
  all_nodes: boolean
  node_ids?: string[]
  expect_status?: number
  keyword?: string
  created_at: string
}

export interface ProbeResult {
  target_id: string
  ts: number
  latency_ms: number
  success: boolean
  detail?: string
  extra?: number
}

export interface ProbeSeries {
  target_id: string
  target_name: string
  type: ProbeType
  target: string
  avg_latency: number
  loss_percent: number
  latest_detail?: string
  latest_extra?: number
  points: ProbeResult[]
}

export interface ProbeBarSlot {
  ms: number
  loss?: number
}

export interface ProbeCardLine {
  key: string
  name: string
  latency_ms: number
  loss_percent: number
  has_data: boolean
  bars: ProbeBarSlot[]
}

export interface NodeProbeSummary {
  mode: 'three_net' | 'custom' | string
  lines: ProbeCardLine[]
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
  detail?: MetricDetail
}

export interface DiskDetail {
  device: string
  mount: string
  fstype: string
  total: number
  used: number
  percent: number
}

export interface NetDetail {
  name: string
  in_speed: number
  out_speed: number
  in_total: number
  out_total: number
}

export interface ProcessDetail {
  pid: number
  name: string
  cpu_percent: number
  mem_percent: number
  rss: number
}

export interface PortDetail {
  proto: string
  addr: string
  port: number
  pid: number
  process?: string
}

export interface ContainerDetail {
  id: string
  name: string
  image: string
  state: string
  status: string
}

export interface ServiceDetail {
  unit: string
  state: string
  sub: string
  description: string
}

export interface RAIDDetail {
  device: string
  status: string
  degraded: boolean
}

export interface SmartDetail {
  device: string
  health: string
  healthy: boolean
}

export interface MetricDetail {
  cpu_per_core?: number[]
  disks?: DiskDetail[]
  nets?: NetDetail[]
  processes?: ProcessDetail[]
  ports?: PortDetail[]
  containers?: ContainerDetail[]
  failed_services?: ServiceDetail[]
  raid?: RAIDDetail[]
  smart?: SmartDetail[]
}

export interface NodeGroup {
  id: string
  name: string
  sort_order: number
  node_count: number
  created_at: string
}

export interface NodeOverview {
  id: string
  name: string
  group_name: string
  region: string
  tags?: string
  note?: string
  hide_for_guest?: boolean
  bandwidth_in_mbps?: number
  bandwidth_out_mbps?: number
  sort_order: number
  online: boolean
  last_seen_at?: string
  host_info?: HostInfo
  latest?: MetricSnapshot
  traffic: TrafficStats
  billing?: BillingInfo
  probes?: NodeProbeSummary
  created_at: string
  uptime_30d?: number
}

export interface AdminNode {
  id: string
  name: string
  group_name: string
  region: string
  tags?: string
  note: string
  hide_for_guest?: boolean
  bandwidth_in_mbps?: number
  bandwidth_out_mbps?: number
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
  setup_token_required?: boolean
  site_name: string
  site_subtitle?: string
  public_url?: string
  github_mirror?: string
  public_view: boolean
  default_view_mode?: 'card' | 'table'
  offline_threshold_sec?: number
  retention_days: number
  mcp_enabled?: boolean
  authenticated: boolean
  username?: string
  version: string
  agent_version?: string
}

export interface SiteSettings {
  site_name: string
  site_subtitle?: string
  public_url?: string
  github_mirror?: string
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

export type TimeRange = '1h' | '6h' | '24h' | '7d' | '30d' | 'custom'

export interface CustomRange {
  from: number
  to: number
}

export interface AlertEvent {
  id: number
  node_id: string
  node_name: string
  kind: string
  severity: 'warning' | 'critical' | string
  status: 'firing' | 'resolved' | string
  title: string
  message: string
  value: number
  threshold: number
  started_at: number
  resolved_at?: number
  notified_at?: number
}

export type WebhookKind = 'generic' | 'feishu' | 'dingtalk' | 'wecom' | 'bark' | 'discord'

export interface AlertSettings {
  alert_enabled: boolean
  alert_cpu: number
  alert_mem: number
  alert_disk: number
  alert_temp: number
  alert_traffic: number
  alert_expire_days: number
  alert_probe_loss: number
  alert_tls_days: number
  alert_hold_count: number
  notify_webhook: string
  notify_webhook_kind: WebhookKind
  notify_telegram_token: string
  notify_telegram_chat: string
}

export interface Incident {
  id: string
  title: string
  message: string
  kind: 'maintenance' | 'incident' | 'notice' | string
  level: 'info' | 'warning' | 'critical' | string
  starts_at: number
  ends_at: number
  active: boolean
  created_at: number
}

export interface BackupInfo {
  name: string
  size_bytes: number
  created_at: number
}

export interface BackupsResponse {
  backups: BackupInfo[]
  interval_hours: number
  keep_count: number
  directory: string
}

export interface HostedAgentInfo {
  name: string
  version?: string
  size_bytes: number
  sha256: string
  updated_at: number
}

export interface SystemUpdateInfo {
  current_version: string
  agent_version?: string
  commit: string
  os: string
  arch: string
  executable: string
  can_self_update: boolean
  reason?: string
  hosted_agents: HostedAgentInfo[]
}

export interface SystemUpdateCheckResult {
  current_version: string
  latest_version: string
  current_agent_version?: string
  latest_agent_version?: string
  agent_has_update?: boolean
  tag_name: string
  has_update: boolean
  release_url: string
  published_at: string
  notes: string
  asset_name: string
  asset_available: boolean
  available_agents?: string[]
}

export interface SystemUpdateApplyResult {
  ok: boolean
  from_version: string
  to_version: string
  synced_agents?: string[]
  restarting: boolean
}

export interface ControllerUpdateProgressEvent {
  type: 'stage' | 'progress' | 'done' | 'error'
  stage?: 'checksums' | 'downloading' | 'verifying' | 'syncing_agent' | 'applying'
  name?: string
  index?: number
  total?: number
  downloaded?: number
  total_bytes?: number
  percent?: number
  ok?: boolean
  from_version?: string
  to_version?: string
  synced_agents?: string[]
  restarting?: boolean
  error?: string
}

export interface UploadProgressInfo {
  loaded: number
  total: number
  percent: number
  stage: 'uploading' | 'verifying'
}

export interface AgentBinaryUploadResult {
  ok: boolean
  name: string
  version?: string
  size_bytes: number
  sha256: string
  hosted_agents: HostedAgentInfo[]
}

export interface AgentSyncFailure {
  name: string
  error: string
}

export interface AgentSyncResult {
  ok: boolean
  synced: string[]
  skipped?: string[]
  failed: AgentSyncFailure[]
  hosted_agents: HostedAgentInfo[]
}

export interface AgentSyncProgressEvent {
  type:
    | 'start'
    | 'checksums'
    | 'file_start'
    | 'file_progress'
    | 'file_verifying'
    | 'file_done'
    | 'done'
    | 'error'
  stage?: string
  name?: string
  index?: number
  total?: number
  downloaded?: number
  total_bytes?: number
  percent?: number
  ok?: boolean
  skipped?: boolean
  error?: string
  targets?: string[]
  synced?: string[]
  skipped_list?: string[]
  failed?: AgentSyncFailure[]
  hosted_agents?: HostedAgentInfo[]
}
