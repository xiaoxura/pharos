import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  ArrowLeft,
  Bot,
  Copy,
  KeyRound,
  LogOut,
  MoreHorizontal,
  Pencil,
  Plus,
  RotateCcw,
  Server,
  Settings,
  Terminal,
  Trash2,
} from 'lucide-react'
import {
  Alert,
  Badge,
  Button,
  DropdownMenu,
  EmptyState,
  MenuItem,
  MenuSeparator,
  Progress,
  SearchInput,
  Segmented,
  toast,
} from 'oink-ui'
import { api } from '../api'
import type { AdminNode, MCPToken, ProbeTarget, SiteSettings } from '../types'
import {
  billingCycleLabel,
  currencySymbol,
  expiryDaysLeft,
  formatBytes,
  formatFullDate,
  monthlyEquivalent,
  trafficModeLabel,
} from '../utils/format'
import type { AdminTab, SettingsSection } from '../utils/route'
import { DeployModal } from './DeployModal'
import { Logo } from './Logo'
import { MCPPanel, MCPTokenCreateModal } from './MCPPanel'
import { ConfirmModal } from './Modal'
import { NodeFormModal } from './NodeFormModal'
import { ProbeFormModal } from './ProbeFormModal'
import { RegionBadge } from './RegionBadge'
import { SettingsPanel } from './SettingsPanel'
import { ThemeToggle } from './ThemeToggle'

interface Props {
  settings: SiteSettings
  username?: string
  version: string
  tab: AdminTab
  settingsSection: SettingsSection
  onTabChange: (tab: AdminTab) => void
  onSettingsSectionChange: (section: SettingsSection) => void
  onBack: () => void
  onLogout: () => void
  onSettingsUpdated: (s: SiteSettings) => void
  onUsernameUpdated: (username: string) => void
  onNodesChanged: () => void
}

interface ConfirmState {
  title: string
  description: string
  confirmText: string
  danger?: boolean
  action: () => Promise<void>
}

function progressTone(pct: number): 'accent' | 'warning' | 'danger' {
  if (pct >= 90) return 'danger'
  if (pct >= 75) return 'warning'
  return 'accent'
}

export function AdminView({
  settings,
  username,
  version,
  tab,
  settingsSection,
  onTabChange,
  onSettingsSectionChange,
  onBack,
  onLogout,
  onSettingsUpdated,
  onUsernameUpdated,
  onNodesChanged,
}: Props) {
  const setTab = onTabChange
  const [nodes, setNodes] = useState<AdminNode[]>([])
  const [probes, setProbes] = useState<ProbeTarget[]>([])
  const [mcpTokens, setMcpTokens] = useState<MCPToken[]>([])
  const [mcpEnabled, setMcpEnabled] = useState<boolean>(settings.mcp_enabled ?? true)
  const [mcpModalOpen, setMcpModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')

  // Modals
  const [formOpen, setFormOpen] = useState(false)
  const [editingNode, setEditingNode] = useState<AdminNode | null>(null)
  const [probeModalOpen, setProbeModalOpen] = useState(false)
  const [editingProbe, setEditingProbe] = useState<ProbeTarget | null>(null)
  const [inspectNode, setInspectNode] = useState<AdminNode | null>(null)
  const [confirmState, setConfirmState] = useState<ConfirmState | null>(null)
  const [confirmLoading, setConfirmLoading] = useState(false)

  function copyIP(ip: string) {
    void navigator.clipboard.writeText(ip)
    toast.success(`已复制 IP：${ip}`)
  }

  const loadNodes = useCallback(async () => {
    setLoading(true)
    try {
      const [nRes, pRes, mRes] = await Promise.all([
        api.adminListNodes(),
        api.adminListProbes().catch(() => ({ probes: [] as ProbeTarget[] })),
        api
          .adminListMCPTokens()
          .catch(() => ({ mcp_enabled: settings.mcp_enabled ?? true, tokens: [] as MCPToken[] })),
      ])
      setNodes(nRes.nodes ?? [])
      setProbes(pRes.probes ?? [])
      setMcpTokens(mRes.tokens ?? [])
      setMcpEnabled(mRes.mcp_enabled)
    } catch (err) {
      setError(err instanceof Error ? err.message : '加载数据失败')
    } finally {
      setLoading(false)
    }
  }, [settings.mcp_enabled])

  useEffect(() => {
    void loadNodes()
  }, [loadNodes])

  const billingSummary = useMemo(() => {
    const monthlyByCur = new Map<string, number>()
    let expiringSoon = 0
    let expired = 0
    let hasBilling = false

    for (const n of nodes) {
      const b = n.billing
      if (!b) continue
      if (b.price && b.price > 0) {
        hasBilling = true
        const m = monthlyEquivalent(b.price, b.cycle)
        if (m > 0) {
          const cur = (b.currency || 'CNY').toUpperCase()
          monthlyByCur.set(cur, (monthlyByCur.get(cur) ?? 0) + m)
        }
      }
      const d = expiryDaysLeft(b.expires_at)
      if (d !== null) {
        hasBilling = true
        if (d <= 0) expired++
        else if (d <= 7) expiringSoon++
      }
    }
    return {
      hasBilling,
      monthlyList: Array.from(monthlyByCur.entries()),
      expiringSoon,
      expired,
    }
  }, [nodes])

  const filteredNodes = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return nodes
    return nodes.filter(
      (n) =>
        n.name.toLowerCase().includes(q) ||
        n.id.toLowerCase().includes(q) ||
        n.group_name.toLowerCase().includes(q) ||
        n.region.toLowerCase().includes(q),
    )
  }, [nodes, query])

  const onlineCount = useMemo(() => nodes.filter((n) => n.online).length, [nodes])

  function openCreate() {
    setEditingNode(null)
    setFormOpen(true)
  }

  function openEdit(n: AdminNode) {
    setEditingNode(n)
    setFormOpen(true)
  }

  function requestRotateToken(n: AdminNode) {
    setConfirmState({
      title: '重置节点 Token',
      description: `重置后「${n.name}」的旧 Agent 会立即断线，需使用新 Token 重新接入。确定继续吗？`,
      confirmText: '确认重置',
      action: async () => {
        const res = await api.adminRotateToken(n.id)
        await loadNodes()
        setInspectNode({ ...n, token: res.token })
        toast.success('节点 Token 已重置')
      },
    })
  }

  function requestResetCycleUsage(n: AdminNode) {
    setConfirmState({
      title: '清零本周期流量',
      description: `确定将「${n.name}」当前计费周期的已用流量和校准偏移归零吗？后续将从当前网卡读数重新累计。`,
      confirmText: '确认清零',
      action: async () => {
        await api.adminUpdateNode(n.id, {
          name: n.name,
          group_name: n.group_name,
          region: n.region,
          note: n.note,
          sort_order: n.sort_order,
          traffic_limit_bytes: n.traffic?.limit_bytes ?? 0,
          traffic_mode: n.traffic?.mode || 'both',
          traffic_reset_day: n.traffic?.reset_day || 1,
          reset_cycle_usage: true,
        })
        setFormOpen(false)
        await loadNodes()
        onNodesChanged()
        toast.success(`已清零「${n.name}」本周期流量`)
      },
    })
  }

  function requestDeleteNode(n: AdminNode) {
    setConfirmState({
      title: '删除节点',
      description: `确定永久删除节点「${n.name}」及其所有历史监控指标吗？此操作无法撤销。`,
      confirmText: '确认删除',
      danger: true,
      action: async () => {
        await api.adminDeleteNode(n.id)
        if (inspectNode?.id === n.id) setInspectNode(null)
        await loadNodes()
        onNodesChanged()
        toast.success(`已删除节点「${n.name}」`)
      },
    })
  }

  function requestDeleteProbe(p: ProbeTarget) {
    setConfirmState({
      title: '删除拨测任务',
      description: `确定删除拨测任务「${p.name}」及其所有延迟历史记录吗？在线 Agent 将自动停止探测该目标。`,
      confirmText: '确认删除',
      danger: true,
      action: async () => {
        await api.adminDeleteProbe(p.id)
        await loadNodes()
        toast.success(`已删除拨测任务「${p.name}」`)
      },
    })
  }

  function requestDeleteMCPToken(t: MCPToken) {
    setConfirmState({
      title: '吊销 MCP 令牌',
      description: `确定吊销令牌「${t.name}」(${t.prefix}) 吗？吊销后使用该令牌的 AI Agent 将立即失去访问权限。`,
      confirmText: '确认吊销',
      danger: true,
      action: async () => {
        await api.adminDeleteMCPToken(t.id)
        await loadNodes()
        toast.success(`已吊销令牌「${t.name}」`)
      },
    })
  }

  async function handleToggleMCP(next: boolean) {
    setError('')
    try {
      const res = await api.adminSetMCPEnabled(next)
      setMcpEnabled(res.mcp_enabled)
      onSettingsUpdated({ ...settings, mcp_enabled: res.mcp_enabled })
    } catch (err) {
      setError(err instanceof Error ? err.message : '更新 MCP 状态失败')
    }
  }

  async function runConfirmAction() {
    if (!confirmState) return
    setConfirmLoading(true)
    setError('')
    try {
      await confirmState.action()
      setConfirmState(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : '操作失败')
      setConfirmState(null)
    } finally {
      setConfirmLoading(false)
    }
  }

  const navItems: { id: AdminTab; label: string; icon: typeof Server; count?: number }[] = [
    { id: 'nodes', label: '节点管理', icon: Server, count: nodes.length },
    { id: 'probes', label: '网络拨测', icon: Activity, count: probes.length },
    { id: 'mcp', label: 'MCP 接入', icon: Bot, count: mcpTokens.length },
    { id: 'settings', label: '系统设置', icon: Settings },
  ]

  return (
    <div className="min-h-screen flex flex-col md:flex-row ph-canvas">
      {/* Desktop Left Sidebar */}
      <aside className="hidden md:flex md:w-60 xl:w-64 shrink-0 ph-surface border-r ph-border flex-col sticky top-0 h-screen">
        {/* Brand */}
        <div className="h-14 px-4 border-b ph-border flex items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="w-7 h-7 rounded-[var(--ok-r-1)] ph-brand-mark flex items-center justify-center shrink-0">
              <Logo className="w-4 h-4" />
            </div>
            <span className="font-medium text-sm ph-text truncate">{settings.site_name}</span>
          </div>
          <Badge tone="neutral">控制台</Badge>
        </div>

        {/* Navigation */}
        <nav className="p-3 space-y-1 flex-1">
          <div className="px-2.5 pt-1 pb-1.5 text-[11px] ph-text-3">管理菜单</div>
          {navItems.map((item) => {
            const Icon = item.icon
            const active = tab === item.id
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={`w-full flex items-center justify-between gap-2 px-3 h-9 rounded-[var(--ok-r-2)] text-xs transition-colors cursor-pointer ${
                  active
                    ? 'bg-[var(--ok-inverse)] text-[var(--ok-on-inverse)] font-medium'
                    : 'ph-text-2 hover:bg-[var(--ok-hover)] hover:text-[var(--ok-text)]'
                }`}
              >
                <span className="inline-flex items-center gap-2">
                  <Icon className="w-4 h-4" />
                  {item.label}
                </span>
                {item.count !== undefined && (
                  <span
                    className={`text-[11px] px-1.5 py-0.2 rounded-full tabular ${
                      active
                        ? 'bg-white/15 text-current'
                        : 'bg-[var(--ok-fill)] ph-text-3'
                    }`}
                  >
                    {item.count}
                  </span>
                )}
              </button>
            )
          })}
        </nav>

        {/* Bottom footer */}
        <div className="p-3 border-t ph-border space-y-2.5">
          <Button type="button" variant="outline" size="sm" block onClick={onBack}>
            <ArrowLeft className="w-3.5 h-3.5" />
            返回监控面板
          </Button>

          <div className="px-1.5 pt-0.5 flex items-center justify-between gap-2 text-xs">
            <div className="min-w-0">
              <div className="font-medium ph-text truncate">{username || 'admin'}</div>
              <div className="text-[10px] ph-text-3">Pharos v{version}</div>
            </div>
            <div className="flex items-center gap-0.5">
              <ThemeToggle />
              <Button
                type="button"
                variant="ghost"
                size="sm"
                iconOnly
                onClick={onLogout}
                title="退出登录"
                aria-label="退出登录"
              >
                <LogOut className="w-3.5 h-3.5" />
              </Button>
            </div>
          </div>
        </div>
      </aside>

      {/* Mobile Top Nav */}
      <div className="md:hidden sticky top-0 z-30 ph-surface border-b ph-border px-3 h-14 flex items-center justify-between gap-2">
        <Button type="button" variant="ghost" size="sm" onClick={onBack}>
          <ArrowLeft className="w-3.5 h-3.5" />
          监控
        </Button>

        <Segmented
          size="sm"
          value={tab}
          onChange={(v) => setTab(v)}
          options={[
            { value: 'nodes', label: '节点' },
            { value: 'probes', label: '拨测' },
            { value: 'mcp', label: 'MCP' },
            { value: 'settings', label: '设置' },
          ]}
        />

        <div className="flex items-center">
          <ThemeToggle />
          <Button
            type="button"
            variant="ghost"
            size="sm"
            iconOnly
            onClick={onLogout}
            aria-label="退出登录"
          >
            <LogOut className="w-4 h-4" />
          </Button>
        </div>
      </div>

      {/* Right Main Area */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Clean Page Header aligned with centered workspace */}
        <header className="sticky top-0 z-20 h-14 ph-surface border-b ph-border">
          <div className="max-w-6xl mx-auto h-full px-4 sm:px-6 lg:px-8 flex items-center justify-between gap-4">
            <div className="flex items-center gap-2.5 min-w-0">
              <h1 className="text-sm font-medium ph-text truncate">
                {tab === 'nodes'
                  ? '节点管理'
                  : tab === 'probes'
                    ? '网络拨测'
                    : tab === 'mcp'
                      ? 'MCP 接入'
                      : '系统设置'}
              </h1>
              {tab === 'nodes' && (
                <span className="hidden sm:inline-block text-xs ph-text-3 tabular">
                  {onlineCount} 在线 / 共 {nodes.length} 台
                </span>
              )}
            </div>

            {tab === 'nodes' && (
              <div className="flex items-center gap-2.5">
                <div className="hidden sm:block w-56 lg:w-64">
                  <SearchInput
                    size="sm"
                    value={query}
                    onChange={setQuery}
                    placeholder="搜索节点 / 分组 / 地区"
                  />
                </div>
                <Button type="button" variant="primary" size="sm" onClick={openCreate}>
                  <Plus className="w-3.5 h-3.5" />
                  添加节点
                </Button>
              </div>
            )}

            {tab === 'probes' && (
              <Button
                type="button"
                variant="primary"
                size="sm"
                onClick={() => {
                  setEditingProbe(null)
                  setProbeModalOpen(true)
                }}
              >
                <Plus className="w-3.5 h-3.5" />
                添加拨测
              </Button>
            )}

            {tab === 'mcp' && (
              <Button
                type="button"
                variant="primary"
                size="sm"
                onClick={() => setMcpModalOpen(true)}
              >
                <Plus className="w-3.5 h-3.5" />
                创建令牌
              </Button>
            )}
          </div>
        </header>

        {/* Page Content */}
        <main className="flex-1 w-full max-w-6xl mx-auto px-4 sm:px-6 lg:px-8 py-6">
          {error && (
            <div className="mb-4">
              <Alert tone="danger" closable onClose={() => setError('')}>
                {error}
              </Alert>
            </div>
          )}

          {tab === 'nodes' ? (
            <div className="space-y-5">
              {/* Balanced KPI Overview Strip */}
              <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
                <div className="ph-card px-4 py-3.5">
                  <div className="text-[11px] ph-text-3">在线节点</div>
                  <div className="mt-1 flex items-baseline gap-1.5 tabular">
                    <span className="text-lg font-medium ph-text">{onlineCount}</span>
                    <span className="text-xs ph-text-3">/ {nodes.length} 台</span>
                  </div>
                  <div className="mt-1 text-[11px]">
                    {nodes.length - onlineCount > 0 ? (
                      <span className="text-[var(--ok-danger-text)]">
                        {nodes.length - onlineCount} 台离线
                      </span>
                    ) : (
                      <span className="text-[var(--ok-success-text)]">全部运行正常</span>
                    )}
                  </div>
                </div>

                <div className="ph-card px-4 py-3.5">
                  <div className="text-[11px] ph-text-3">月均支出</div>
                  <div className="mt-1 text-base font-medium ph-text tabular truncate">
                    {billingSummary.monthlyList.length > 0
                      ? billingSummary.monthlyList
                          .map(([c, v]) => `${currencySymbol(c)}${v.toFixed(2)}`)
                          .join(' + ')
                      : '—'}
                  </div>
                  <div className="mt-1 text-[11px] ph-text-3 tabular truncate">
                    {billingSummary.monthlyList.length > 0
                      ? `折合年 ${billingSummary.monthlyList
                          .map(([c, v]) => `${currencySymbol(c)}${(v * 12).toFixed(0)} ${c}`)
                          .join(' + ')}`
                      : '可在节点编辑中记录费用'}
                  </div>
                </div>

                <div className="ph-card px-4 py-3.5">
                  <div className="text-[11px] ph-text-3">续费与到期</div>
                  <div className="mt-1 flex items-baseline gap-2 tabular">
                    {billingSummary.expired > 0 ? (
                      <span className="text-base font-medium text-[var(--ok-danger-text)]">
                        {billingSummary.expired} 台已到期
                      </span>
                    ) : billingSummary.expiringSoon > 0 ? (
                      <span className="text-base font-medium text-[var(--ok-warning-text)]">
                        {billingSummary.expiringSoon} 台临期
                      </span>
                    ) : (
                      <span className="text-base font-medium ph-text">状态正常</span>
                    )}
                  </div>
                  <div className="mt-1 text-[11px] ph-text-3">
                    {billingSummary.expiringSoon > 0
                      ? `${billingSummary.expiringSoon} 台将在 7 天内到期`
                      : '7 天内无即将到期节点'}
                  </div>
                </div>

                <div className="ph-card px-4 py-3.5">
                  <div className="text-[11px] ph-text-3">拨测与 AI 接入</div>
                  <div className="mt-1 flex items-baseline gap-2 tabular">
                    <span className="text-lg font-medium ph-text">{probes.length}</span>
                    <span className="text-xs ph-text-3">拨测</span>
                    <span className="ph-text-3">·</span>
                    <span className="text-lg font-medium ph-text">{mcpTokens.length}</span>
                    <span className="text-xs ph-text-3">MCP</span>
                  </div>
                  <div className="mt-1 text-[11px] ph-text-3 truncate">
                    {settings.public_url ? (
                      <span>地址 {settings.public_url}</span>
                    ) : (
                      <button
                        type="button"
                        onClick={() => setTab('settings')}
                        className="ph-text-2 hover:text-[var(--ok-text)] underline underline-offset-2 cursor-pointer"
                      >
                        去配置公开访问域名 / IP
                      </button>
                    )}
                  </div>
                </div>
              </div>

              {/* Nodes Table Card */}
              <div className="ph-card overflow-hidden">
                <div className="overflow-x-auto">
                  {loading ? (
                    <div className="py-12 text-center text-xs ph-text-3">加载中...</div>
                  ) : filteredNodes.length === 0 ? (
                    <div className="py-10">
                      <EmptyState
                        size="sm"
                        icon={<Server className="w-5 h-5" />}
                        title={query ? '没有匹配的节点' : '暂无监控节点'}
                        description={
                          query ? '尝试调整搜索关键词' : '添加节点后会生成一键 systemd 安装命令'
                        }
                        actions={
                          !query ? (
                            <Button type="button" variant="primary" size="sm" onClick={openCreate}>
                              <Plus className="w-3.5 h-3.5" />
                              添加第一个节点
                            </Button>
                          ) : undefined
                        }
                      />
                    </div>
                  ) : (
                    <table className="w-full text-left text-sm ph-table">
                      <thead>
                        <tr className="text-xs">
                          <th className="py-3 px-5">节点</th>
                          <th className="py-3 px-4">分组 / 地区</th>
                          <th className="py-3 px-4">月流量配额</th>
                          <th className="py-3 px-5 text-right">操作</th>
                        </tr>
                      </thead>
                      <tbody>
                        {filteredNodes.map((n) => (
                          <tr key={n.id} className="ph-row-hover transition-colors">
                            <td className="py-3.5 px-5">
                              <div className="flex items-center gap-2">
                                <span
                                  className="w-2 h-2 rounded-full shrink-0"
                                  style={{
                                    backgroundColor: n.online
                                      ? 'var(--ok-success)'
                                      : 'var(--ok-text-3)',
                                  }}
                                  title={n.online ? '在线' : '离线'}
                                />
                                <span className="font-medium ph-text">{n.name}</span>
                                {!n.online && <Badge tone="neutral">离线</Badge>}
                              </div>
                              <div className="text-[11px] ph-text-3 pl-4 mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5">
                                <span>{n.id}</span>
                                {(n.host_info?.public_ipv4 || n.host_info?.public_ipv6) && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      copyIP(n.host_info!.public_ipv4 || n.host_info!.public_ipv6!)
                                    }
                                    title="点击复制公网 IP（仅管理员可见）"
                                    className="inline-flex items-center gap-1 ph-text-2 hover:text-[var(--ok-text)] tabular cursor-pointer"
                                  >
                                    <span>
                                      · {n.host_info.public_ipv4 || n.host_info.public_ipv6}
                                    </span>
                                    <Copy className="w-2.5 h-2.5" />
                                  </button>
                                )}
                                {n.note && <span className="truncate max-w-44">· {n.note}</span>}
                              </div>
                            </td>

                            <td className="py-3.5 px-4 text-xs ph-text-2">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <RegionBadge code={n.region || n.host_info?.geo_country_code} />
                                {n.group_name && <span>{n.group_name}</span>}
                                {!(n.region || n.host_info?.geo_country_code) && !n.group_name && (
                                  <span className="ph-text-3">-</span>
                                )}
                              </div>
                              {(n.billing?.expires_at || (n.billing?.price ?? 0) > 0) && (
                                <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px] tabular">
                                  {n.billing?.price ? (
                                    <span className="ph-text-2">
                                      {currencySymbol(n.billing.currency)}
                                      {n.billing.price}
                                      {n.billing.cycle
                                        ? `/${billingCycleLabel(n.billing.cycle)}`
                                        : ''}
                                    </span>
                                  ) : null}
                                  {(() => {
                                    const d = expiryDaysLeft(n.billing?.expires_at)
                                    if (d === null) return null
                                    return (
                                      <span
                                        title={formatFullDate(n.billing?.expires_at)}
                                        style={{
                                          color:
                                            d <= 0
                                              ? 'var(--ok-danger-text)'
                                              : d <= 7
                                                ? 'var(--ok-warning-text)'
                                                : 'var(--ok-text-3)',
                                        }}
                                      >
                                        {d <= 0 ? '已到期' : `${d}天后到期`}
                                      </span>
                                    )
                                  })()}
                                </div>
                              )}
                            </td>

                            <td className="py-3.5 px-4 text-xs tabular min-w-52">
                              {n.traffic && n.traffic.limit_bytes > 0 ? (
                                <div className="space-y-1.5">
                                  <div className="flex items-center justify-between gap-2">
                                    <span className="ph-text font-medium">
                                      {formatBytes(n.traffic.used_total)} /{' '}
                                      {formatBytes(n.traffic.limit_bytes)}
                                    </span>
                                    <span className="ph-text-3">
                                      {n.traffic.used_percent.toFixed(1)}%
                                    </span>
                                  </div>
                                  <Progress
                                    size="sm"
                                    value={Math.min(100, Math.max(0, n.traffic.used_percent))}
                                    tone={progressTone(n.traffic.used_percent)}
                                    noDoneState
                                    label={`${n.name} 月流量使用率`}
                                  />
                                  <div className="text-[11px] ph-text-3">
                                    {trafficModeLabel(n.traffic.mode)} · 每月 {n.traffic.reset_day}{' '}
                                    日重置
                                  </div>
                                </div>
                              ) : (
                                <div>
                                  <div className="ph-text">
                                    {formatBytes(n.traffic?.used_total)}
                                    <span className="ph-text-3 ml-1">/ 不限</span>
                                  </div>
                                  <div className="text-[11px] ph-text-3 mt-0.5">
                                    每月 {n.traffic?.reset_day || 1} 日重置
                                  </div>
                                </div>
                              )}
                            </td>

                            <td className="py-3.5 px-5 text-right">
                              <div className="inline-flex items-center gap-1.5">
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="sm"
                                  onClick={() => setInspectNode(n)}
                                >
                                  <Terminal className="w-3 h-3" />
                                  接入
                                </Button>
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="sm"
                                  onClick={() => openEdit(n)}
                                >
                                  <Pencil className="w-3 h-3" />
                                  编辑
                                </Button>
                                <DropdownMenu
                                  placement="bottom-end"
                                  matchTriggerWidth={false}
                                  trigger={
                                    <Button
                                      type="button"
                                      variant="outline"
                                      size="sm"
                                      iconOnly
                                      aria-label="更多操作"
                                    >
                                      <MoreHorizontal className="w-3.5 h-3.5" />
                                    </Button>
                                  }
                                >
                                  <MenuItem
                                    icon={<RotateCcw className="w-3.5 h-3.5" />}
                                    onSelect={() => requestResetCycleUsage(n)}
                                  >
                                    清零本周期流量
                                  </MenuItem>
                                  <MenuItem
                                    icon={<KeyRound className="w-3.5 h-3.5" />}
                                    onSelect={() => requestRotateToken(n)}
                                  >
                                    重置 Token
                                  </MenuItem>
                                  <MenuSeparator />
                                  <MenuItem
                                    tone="danger"
                                    icon={<Trash2 className="w-3.5 h-3.5" />}
                                    onSelect={() => requestDeleteNode(n)}
                                  >
                                    删除节点
                                  </MenuItem>
                                </DropdownMenu>
                              </div>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
              </div>
            </div>
          ) : tab === 'probes' ? (
            <div className="ph-card overflow-hidden">
              <div className="overflow-x-auto">
                {loading ? (
                  <div className="py-12 text-center text-xs ph-text-3">加载中...</div>
                ) : probes.length === 0 ? (
                  <div className="py-10">
                    <EmptyState
                      size="sm"
                      icon={<Activity className="w-5 h-5" />}
                      title="还没有配置网络拨测任务"
                      description="添加三网或海外 TCPing / HTTP 目标后，所有在线 Agent 会自动定时测速并绘制延迟曲线"
                      actions={
                        <Button
                          type="button"
                          variant="primary"
                          size="sm"
                          onClick={() => {
                            setEditingProbe(null)
                            setProbeModalOpen(true)
                          }}
                        >
                          <Plus className="w-3.5 h-3.5" />
                          添加第一个拨测任务
                        </Button>
                      }
                    />
                  </div>
                ) : (
                  <table className="w-full text-left text-sm ph-table">
                    <thead>
                      <tr className="text-xs">
                        <th className="py-3 px-5">任务名称</th>
                        <th className="py-3 px-4">协议</th>
                        <th className="py-3 px-4">探测目标</th>
                        <th className="py-3 px-4">间隔</th>
                        <th className="py-3 px-4">状态</th>
                        <th className="py-3 px-5 text-right">操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {probes.map((p) => (
                        <tr key={p.id} className="ph-row-hover transition-colors">
                          <td className="py-3 px-5 font-medium ph-text">{p.name}</td>
                          <td className="py-3 px-4">
                            <Badge tone="neutral">{p.type.toUpperCase()}</Badge>
                          </td>
                          <td className="py-3 px-4 text-xs ph-text-2">{p.target}</td>
                          <td className="py-3 px-4 text-xs ph-text-3 tabular">{p.interval_sec}s</td>
                          <td className="py-3 px-4">
                            <Badge tone={p.enabled ? 'success' : 'neutral'} dot>
                              {p.enabled ? '启用' : '停用'}
                            </Badge>
                          </td>
                          <td className="py-3 px-5 text-right">
                            <div className="inline-flex items-center gap-1.5">
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                onClick={() => {
                                  setEditingProbe(p)
                                  setProbeModalOpen(true)
                                }}
                              >
                                <Pencil className="w-3 h-3" />
                                编辑
                              </Button>
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                iconOnly
                                onClick={() => requestDeleteProbe(p)}
                                aria-label="删除拨测"
                              >
                                <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                              </Button>
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
            </div>
          ) : tab === 'mcp' ? (
            <MCPPanel
              enabled={mcpEnabled}
              publicUrl={settings.public_url}
              tokens={mcpTokens}
              loading={loading}
              onToggleEnabled={handleToggleMCP}
              onOpenCreate={() => setMcpModalOpen(true)}
              onRequestDelete={requestDeleteMCPToken}
            />
          ) : (
            <SettingsPanel
              settings={settings}
              username={username}
              section={settingsSection}
              onSectionChange={onSettingsSectionChange}
              onSettingsUpdated={onSettingsUpdated}
              onUsernameUpdated={onUsernameUpdated}
              onError={setError}
            />
          )}
        </main>
      </div>

      {/* Create / Edit Node Modal */}
      <NodeFormModal
        open={formOpen}
        node={editingNode}
        onClose={() => setFormOpen(false)}
        onRequestResetCycle={(n) => requestResetCycleUsage(n)}
        onSaved={(saved, isNew) => {
          setFormOpen(false)
          if (isNew) setInspectNode(saved)
          void loadNodes()
          onNodesChanged()
        }}
      />

      {/* Deploy Command Modal */}
      <DeployModal
        node={inspectNode}
        publicUrl={settings.public_url}
        onClose={() => setInspectNode(null)}
      />

      {/* Probe Create / Edit Modal */}
      <ProbeFormModal
        open={probeModalOpen}
        probe={editingProbe}
        onClose={() => setProbeModalOpen(false)}
        onSaved={() => {
          setProbeModalOpen(false)
          void loadNodes()
        }}
      />

      {/* MCP Token Create Modal */}
      <MCPTokenCreateModal
        open={mcpModalOpen}
        publicUrl={settings.public_url}
        onClose={() => setMcpModalOpen(false)}
        onCreated={() => void loadNodes()}
      />

      {/* Confirm Modal */}
      <ConfirmModal
        open={Boolean(confirmState)}
        title={confirmState?.title ?? ''}
        description={confirmState?.description ?? ''}
        confirmText={confirmState?.confirmText}
        danger={confirmState?.danger}
        loading={confirmLoading}
        onConfirm={() => void runConfirmAction()}
        onClose={() => {
          if (!confirmLoading) setConfirmState(null)
        }}
      />
    </div>
  )
}
