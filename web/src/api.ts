import type {
  AdminNode,
  BillingCycle,
  BootstrapStatus,
  MCPScope,
  MCPToken,
  MCPTokenCreated,
  MetricSnapshot,
  NodeOverview,
  ProbeSeries,
  ProbeTarget,
  ProbeType,
  PruneResponse,
  SiteSettings,
  SystemStatsResponse,
  TimeRange,
  TrafficMode,
} from './types'

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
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
  note: string
  sort_order?: number
  traffic_limit_bytes: number
  traffic_mode: TrafficMode
  traffic_reset_day: number
  calibrate_used_bytes?: number
  reset_cycle_usage?: boolean
  billing_price?: number
  billing_currency?: string
  billing_cycle?: BillingCycle
  expires_at?: number
}

export interface ProbeUpsertPayload {
  name: string
  type: ProbeType
  target: string
  interval_sec: number
  enabled: boolean
}

export const api = {
  bootstrap: () => request<BootstrapStatus>('/api/bootstrap'),

  setup: (payload: {
    username: string
    password: string
    site_name: string
    public_url?: string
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

  listNodes: () => request<{ nodes: NodeOverview[] }>('/api/nodes'),

  getNode: (id: string) => request<NodeOverview>(`/api/nodes/${encodeURIComponent(id)}`),

  getNodeMetrics: (id: string, range: TimeRange) =>
    request<{ node_id: string; range: TimeRange; points: MetricSnapshot[] }>(
      `/api/nodes/${encodeURIComponent(id)}/metrics?range=${range}`,
    ),

  getNodeProbes: (id: string, range: TimeRange) =>
    request<{ node_id: string; range: TimeRange; series: ProbeSeries[] }>(
      `/api/nodes/${encodeURIComponent(id)}/probes?range=${range}`,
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

  adminDeleteNode: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/nodes/${encodeURIComponent(id)}`, {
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

  adminUpdateSettings: (payload: SiteSettings) =>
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
}
