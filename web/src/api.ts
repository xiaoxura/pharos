import type {
  AdminNode,
  AgentBinaryUploadResult,
  AgentSyncProgressEvent,
  AgentSyncResult,
  AlertEvent,
  AlertSettings,
  BackupsResponse,
  BillingCycle,
  BootstrapStatus,
  CustomRange,
  HostedAgentInfo,
  Incident,
  MCPScope,
  MCPToken,
  MCPTokenCreated,
  MetricSnapshot,
  NodeGroup,
  NodeOverview,
  ProbeSeries,
  ProbeTarget,
  ProbeType,
  PruneResponse,
  SiteSettings,
  SystemStatsResponse,
  SystemUpdateApplyResult,
  SystemUpdateCheckResult,
  SystemUpdateInfo,
  TimeRange,
  TrafficMode,
} from './types'

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(fn: (() => void) | null): void {
  unauthorizedHandler = fn
}

function shouldNotifyUnauthorized(url: string, status: number): boolean {
  if (status !== 401) return false
  if (url === '/api/auth/login' || url === '/api/admin/account') return false
  return true
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const { headers: initHeaders, credentials, ...restInit } = init ?? {}
  const res = await fetch(url, {
    ...restInit,
    credentials: credentials ?? 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(initHeaders ?? {}),
    },
  })
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = { error: text }
    }
  }
  if (!res.ok) {
    if (shouldNotifyUnauthorized(url, res.status)) {
      unauthorizedHandler?.()
    }
    const errMsg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${res.status}`
    throw new Error(errMsg)
  }
  return data as T
}

export interface NodeUpsertPayload {
  name: string
  group_name: string
  region: string
  tags?: string
  note: string
  hide_for_guest?: boolean
  bandwidth_in_mbps?: number
  bandwidth_out_mbps?: number
  sort_order?: number
  traffic_limit_bytes: number
  traffic_mode: TrafficMode
  traffic_reset_day: number
  traffic_monthly_add_bytes?: number
  calibrate_used_bytes?: number
  reset_cycle_usage?: boolean
  billing_price?: number
  billing_currency?: string
  billing_cycle?: BillingCycle
  billing_auto_renew?: boolean
  expires_at?: number
  probe_ids?: string[]
}

export interface ProbeUpsertPayload {
  name: string
  type: ProbeType
  target: string
  interval_sec: number
  enabled: boolean
  all_nodes?: boolean
  node_ids?: string[]
  expect_status?: number
  keyword?: string
}

export interface IncidentPayload {
  title: string
  message: string
  kind: string
  level: string
  starts_at: number
  ends_at: number
  active: boolean
}

function rangeQuery(range: TimeRange, custom?: CustomRange): string {
  if (range === 'custom' && custom && custom.to > custom.from) {
    return `from=${Math.floor(custom.from / 1000)}&to=${Math.floor(custom.to / 1000)}`
  }
  return `range=${range === 'custom' ? '1h' : range}`
}

export const api = {
  bootstrap: () => request<BootstrapStatus>('/api/bootstrap'),

  setup: (payload: {
    username: string
    password: string
    site_name: string
    public_url?: string
    setup_token?: string
  }) =>
    request<BootstrapStatus>('/api/setup', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  login: (payload: { username: string; password: string }) =>
    request<{ authenticated: boolean; username: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  logout: () =>
    request<{ ok: boolean }>('/api/auth/logout', {
      method: 'POST',
    }),

  listNodes: () => request<{ nodes: NodeOverview[]; groups?: string[] }>('/api/nodes'),

  getNode: (id: string) => request<NodeOverview>(`/api/nodes/${encodeURIComponent(id)}`),

  listIncidents: () => request<{ incidents: Incident[] }>('/api/incidents'),

  getNodeMetrics: (id: string, range: TimeRange, custom?: CustomRange) =>
    request<{ node_id: string; range: TimeRange; points: MetricSnapshot[] }>(
      `/api/nodes/${encodeURIComponent(id)}/metrics?${rangeQuery(range, custom)}`,
    ),

  getNodeProbes: (id: string, range: TimeRange, custom?: CustomRange) =>
    request<{ node_id: string; range: TimeRange; series: ProbeSeries[] }>(
      `/api/nodes/${encodeURIComponent(id)}/probes?${rangeQuery(range, custom)}`,
    ),

  adminListNodes: () => request<{ nodes: AdminNode[] }>('/api/admin/nodes'),

  adminCreateNode: (payload: NodeUpsertPayload) =>
    request<AdminNode>('/api/admin/nodes', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminUpdateNode: (id: string, payload: NodeUpsertPayload) =>
    request<AdminNode>(`/api/admin/nodes/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminRotateToken: (id: string) =>
    request<{ id: string; token: string }>(
      `/api/admin/nodes/${encodeURIComponent(id)}/rotate-token`,
      { method: 'POST' },
    ),

  adminTriggerNodeUpdate: (id: string, source?: 'auto' | 'controller' | 'github') =>
    request<{ ok: boolean; node_id: string; source?: string; target_version: string }>(
      `/api/admin/nodes/${encodeURIComponent(id)}/update`,
      {
        method: 'POST',
        body: source ? JSON.stringify({ source }) : undefined,
      },
    ),

  adminTriggerUpdateAll: (force = false, source?: 'auto' | 'controller' | 'github') =>
    request<{
      ok: boolean
      sent_count: number
      node_ids: string[]
      skipped_count: number
      source?: string
      target_version: string
    }>('/api/admin/nodes/update-all', {
      method: 'POST',
      body: JSON.stringify(source ? { force, source } : { force }),
    }),

  adminDeleteNode: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/nodes/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  adminBatchAssignGroup: (node_ids: string[], group_name: string) =>
    request<{ updated: number }>('/api/admin/nodes/batch-group', {
      method: 'POST',
      body: JSON.stringify({ node_ids, group_name }),
    }),

  adminListNodeGroups: () => request<{ groups: NodeGroup[] }>('/api/admin/node-groups'),

  adminCreateNodeGroup: (payload: { name: string; sort_order?: number; node_ids?: string[] }) =>
    request<NodeGroup>('/api/admin/node-groups', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminUpdateNodeGroup: (
    id: string,
    payload: { name: string; sort_order?: number; node_ids?: string[] },
  ) =>
    request<NodeGroup>(`/api/admin/node-groups/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminDeleteNodeGroup: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/node-groups/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  adminListProbes: () => request<{ probes: ProbeTarget[] }>('/api/admin/probes'),

  adminCreateProbe: (payload: ProbeUpsertPayload) =>
    request<ProbeTarget>('/api/admin/probes', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminUpdateProbe: (id: string, payload: ProbeUpsertPayload) =>
    request<ProbeTarget>(`/api/admin/probes/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminDeleteProbe: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/probes/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  adminUpdateSettings: (payload: Partial<SiteSettings>) =>
    request<SiteSettings>('/api/admin/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminUpdateAccount: (payload: {
    current_password: string
    new_username?: string
    new_password?: string
  }) =>
    request<{ username: string; revoked_sessions: number }>('/api/admin/account', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminRevokeOtherSessions: () =>
    request<{ revoked_sessions: number }>('/api/admin/sessions/revoke-others', {
      method: 'POST',
    }),

  adminSystemStats: () => request<SystemStatsResponse>('/api/admin/system/stats'),

  adminSystemPrune: () =>
    request<PruneResponse>('/api/admin/system/prune', {
      method: 'POST',
    }),

  adminListMCPTokens: () =>
    request<{ mcp_enabled: boolean; tokens: MCPToken[] }>('/api/admin/mcp/tokens'),

  adminCreateMCPToken: (payload: { name: string; scope: MCPScope }) =>
    request<MCPTokenCreated>('/api/admin/mcp/tokens', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminDeleteMCPToken: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/mcp/tokens/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  adminSetMCPEnabled: (enabled: boolean) =>
    request<{ mcp_enabled: boolean }>('/api/admin/mcp/enabled', {
      method: 'PUT',
      body: JSON.stringify({ enabled }),
    }),

  adminGetAlertSettings: () => request<AlertSettings>('/api/admin/alerts/settings'),

  adminUpdateAlertSettings: (payload: AlertSettings) =>
    request<AlertSettings>('/api/admin/alerts/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminListAlerts: (limit = 200) =>
    request<{ active: AlertEvent[]; alerts: AlertEvent[] }>(`/api/admin/alerts?limit=${limit}`),

  adminDeleteAlert: (id: number) =>
    request<{ ok: boolean }>(`/api/admin/alerts/${id}`, { method: 'DELETE' }),

  adminClearResolvedAlerts: () =>
    request<{ deleted: number }>('/api/admin/alerts/clear-resolved', { method: 'POST' }),

  adminTestAlert: (override?: {
    notify_webhook?: string
    notify_webhook_kind?: string
    notify_telegram_token?: string
    notify_telegram_chat?: string
  }) =>
    request<{ ok: boolean }>('/api/admin/alerts/test', {
      method: 'POST',
      body: override ? JSON.stringify(override) : undefined,
    }),

  adminListIncidents: () => request<{ incidents: Incident[] }>('/api/admin/incidents'),

  adminCreateIncident: (payload: IncidentPayload) =>
    request<Incident>('/api/admin/incidents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminUpdateIncident: (id: string, payload: IncidentPayload) =>
    request<Incident>(`/api/admin/incidents/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminDeleteIncident: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/incidents/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  adminListBackups: () => request<BackupsResponse>('/api/admin/system/backups'),

  adminCreateBackup: () =>
    request<{ name: string; size_bytes: number; created_at: number }>('/api/admin/system/backup', {
      method: 'POST',
    }),

  adminRestoreBackup: (file: File) => {
    const form = new FormData()
    form.append('file', file)
    return uploadForm<{ ok: boolean }>('/api/admin/system/restore', form)
  },

  adminUpdateInfo: () => request<SystemUpdateInfo>('/api/admin/system/update/info'),

  adminUpdateCheck: () =>
    request<SystemUpdateCheckResult>('/api/admin/system/update/check', {
      method: 'POST',
    }),

  adminUpdateFromGitHub: (payload: {
    mirror?: string
    sync_agents?: boolean
    force?: boolean
  }) =>
    request<SystemUpdateApplyResult>('/api/admin/system/update/github', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminUpdateUpload: (file: File) => {
    const form = new FormData()
    form.append('file', file)
    return uploadForm<SystemUpdateApplyResult>('/api/admin/system/update/upload', form)
  },

  adminUploadAgentBinary: (file: File, name: string) => {
    const form = new FormData()
    form.append('name', name)
    form.append('file', file)
    return uploadForm<AgentBinaryUploadResult>('/api/admin/system/agents/upload', form)
  },

  adminSyncAgents: (payload: { targets?: string[]; mirror?: string; version?: string }) =>
    request<AgentSyncResult>('/api/admin/system/agents/sync', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminSyncAgentsStream: async (
    payload: { targets?: string[]; mirror?: string; version?: string },
    onEvent?: (ev: AgentSyncProgressEvent) => void,
  ): Promise<AgentSyncResult> => {
    const res = await fetch('/api/admin/system/agents/sync?stream=1', {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/x-ndjson',
      },
      body: JSON.stringify(payload),
    })
    if (!res.ok) {
      const text = await res.text()
      let msg = `请求失败 (${res.status})`
      if (text) {
        try {
          const parsed = JSON.parse(text) as { error?: string }
          if (parsed.error) msg = parsed.error
        } catch {
          msg = text
        }
      }
      throw new Error(msg)
    }

    const ct = res.headers.get('content-type') || ''
    if (!ct.includes('ndjson') || !res.body) {
      return (await res.json()) as AgentSyncResult
    }

    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    let buf = ''
    let finalResult: AgentSyncResult | null = null
    let streamError: string | null = null

    const handleLine = (line: string) => {
      const trimmed = line.trim()
      if (!trimmed) return
      const ev = JSON.parse(trimmed) as AgentSyncProgressEvent
      onEvent?.(ev)
      if (ev.type === 'done') {
        finalResult = {
          ok: Boolean(ev.ok),
          synced: ev.synced ?? [],
          skipped: ev.skipped_list ?? [],
          failed: ev.failed ?? [],
          hosted_agents: ev.hosted_agents ?? [],
        }
      } else if (ev.type === 'error') {
        streamError = ev.error || '拉取子节点二进制失败'
      }
    }

    while (true) {
      const { value, done } = await reader.read()
      if (done) break
      buf += decoder.decode(value, { stream: true })
      let idx = buf.indexOf('\n')
      while (idx >= 0) {
        handleLine(buf.slice(0, idx))
        buf = buf.slice(idx + 1)
        idx = buf.indexOf('\n')
      }
    }
    buf += decoder.decode()
    if (buf.trim()) {
      handleLine(buf)
    }
    if (streamError) {
      throw new Error(streamError)
    }
    if (!finalResult) {
      throw new Error('拉取连接提前中断')
    }
    return finalResult
  },

  adminDeleteAgentBinary: (name: string) =>
    request<{ ok: boolean; name: string; hosted_agents: HostedAgentInfo[] }>(
      `/api/admin/system/agents/${encodeURIComponent(name)}`,
      { method: 'DELETE' },
    ),
}

async function uploadForm<T>(url: string, form: FormData): Promise<T> {
  const res = await fetch(url, {
    method: 'POST',
    credentials: 'same-origin',
    body: form,
  })
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = { error: text }
    }
  }
  if (!res.ok) {
    if (shouldNotifyUnauthorized(url, res.status)) {
      unauthorizedHandler?.()
    }
    const msg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${res.status}`
    throw new Error(msg)
  }
  return data as T
}
