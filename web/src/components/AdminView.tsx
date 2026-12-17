import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Activity,
  ArrowLeft,
  ArrowUpCircle,
  Bell,
  Bot,
  Copy,
  EyeOff,
  FolderKanban,
  KeyRound,
  LogOut,
  Megaphone,
  MoreHorizontal,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Server,
  Settings,
  Sparkles,
  Terminal,
  Trash2,
} from 'lucide-react'
import {
  Alert,
  Badge,
  Button,
  Checkbox,
  Chip,
  DropdownMenu,
  EmptyState,
  MenuItem,
  MenuSeparator,
  Progress,
  SearchInput,
  Segmented,
  Select,
  toast,
} from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AdminNode, AlertEvent, Incident, MCPToken, NodeGroup, ProbeTarget, SiteSettings } from '../types'
import {
  billingCycleLabel,
  currencySymbol,
  expiryDaysLeft,
  formatBytes,
  formatFullDate,
  monthlyEquivalent,
  splitTags,
  trafficModeLabel,
} from '../utils/format'
import type { AdminTab, SettingsSection } from '../utils/route'
import { AlertsPanel } from './AlertsPanel'
import { BandwidthBadge } from './BandwidthBadge'
import { DeployModal } from './DeployModal'
import { IncidentsPanel } from './IncidentsPanel'
import { LangToggle } from './LangToggle'
import { Logo } from './Logo'
import { MCPPanel, MCPTokenCreateModal } from './MCPPanel'
import { ConfirmModal } from './Modal'
import { NodeFormModal } from './NodeFormModal'
import { NodeGroupModal } from './NodeGroupModal'
import { ProbeFormModal } from './ProbeFormModal'
import { ProbePresetModal } from './ProbePresetModal'
import { RegionBadge } from './RegionBadge'
import { SettingsPanel } from './SettingsPanel'
import { TablePagination, usePagination } from './TablePagination'
import { ThemeToggle } from './ThemeToggle'

interface Props {
  settings: SiteSettings
  username?: string
  version: string
  agentVersion?: string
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
  agentVersion,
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
  const { t, tf } = useI18n()
  const setTab = onTabChange
  const [nodes, setNodes] = useState<AdminNode[]>([])
  const [nodeGroups, setNodeGroups] = useState<NodeGroup[]>([])
  const [groupFilter, setGroupFilter] = useState<string>('ALL')
  const [groupModalOpen, setGroupModalOpen] = useState(false)
  const [selectedNodeIds, setSelectedNodeIds] = useState<string[]>([])
  const [batchGroupTarget, setBatchGroupTarget] = useState<string>('__none__')
  const [batchAssigning, setBatchAssigning] = useState(false)
  const [probes, setProbes] = useState<ProbeTarget[]>([])
  const [mcpTokens, setMcpTokens] = useState<MCPToken[]>([])
  const [mcpEnabled, setMcpEnabled] = useState<boolean>(settings.mcp_enabled ?? true)
  const [alertCount, setAlertCount] = useState(0)
  const [incidentCount, setIncidentCount] = useState(0)
  const [mcpModalOpen, setMcpModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)
  const [refreshingNodes, setRefreshingNodes] = useState(false)
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const burstTimersRef = useRef<number[]>([])

  // Modals
  const [formOpen, setFormOpen] = useState(false)
  const [editingNode, setEditingNode] = useState<AdminNode | null>(null)
  const [probeModalOpen, setProbeModalOpen] = useState(false)
  const [probePresetOpen, setProbePresetOpen] = useState(false)
  const [editingProbe, setEditingProbe] = useState<ProbeTarget | null>(null)
  const [incidentCreateSignal, setIncidentCreateSignal] = useState(0)
  const [inspectNode, setInspectNode] = useState<AdminNode | null>(null)
  const [confirmState, setConfirmState] = useState<ConfirmState | null>(null)
  const [confirmLoading, setConfirmLoading] = useState(false)

  function copyIP(ip: string) {
    void navigator.clipboard.writeText(ip)
    toast.success(tf('已复制 IP：{0}', ip))
  }

  const loadNodes = useCallback(async () => {
    setLoading(true)
    try {
      const [nRes, gRes, pRes, mRes, aRes, iRes] = await Promise.all([
        api.adminListNodes(),
        api.adminListNodeGroups().catch(() => ({ groups: [] as NodeGroup[] })),
        api.adminListProbes().catch(() => ({ probes: [] as ProbeTarget[] })),
        api
          .adminListMCPTokens()
          .catch(() => ({ mcp_enabled: settings.mcp_enabled ?? true, tokens: [] as MCPToken[] })),
        api.adminListAlerts(1).catch(() => ({ active: [] as AlertEvent[], alerts: [] as AlertEvent[] })),
        api.adminListIncidents().catch(() => ({ incidents: [] as Incident[] })),
      ])
      setNodes(nRes.nodes ?? [])
      setNodeGroups(gRes.groups ?? [])
      setProbes(pRes.probes ?? [])
      setMcpTokens(mRes.tokens ?? [])
      setMcpEnabled(mRes.mcp_enabled)
      setAlertCount((aRes.active ?? []).length)
      setIncidentCount((iRes.incidents ?? []).filter((i) => i.active).length)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('加载数据失败'))
    } finally {
      setLoading(false)
    }
  }, [settings.mcp_enabled, t])

  const refreshLiveNodes = useCallback(async (showSpinner = false) => {
    if (showSpinner) setRefreshingNodes(true)
    try {
      const [nRes, aRes] = await Promise.all([
        api.adminListNodes(),
        api.adminListAlerts(1).catch(() => null),
      ])
      setNodes(nRes.nodes ?? [])
      if (aRes) setAlertCount((aRes.active ?? []).length)
    } catch {
      // Non-fatal background refresh
    } finally {
      if (showSpinner) setRefreshingNodes(false)
    }
  }, [])

  const scheduleUpdateBurstRefresh = useCallback(() => {
    for (const id of burstTimersRef.current) window.clearTimeout(id)
    burstTimersRef.current = [3000, 7000, 12000].map((delay) =>
      window.setTimeout(() => {
        if (document.visibilityState !== 'hidden') {
          void refreshLiveNodes(false)
        }
      }, delay),
    )
  }, [refreshLiveNodes])

  useEffect(() => {
    void loadNodes()
  }, [loadNodes])

  // Keep node online state, agent version, and live traffic fresh while viewing Nodes tab.
  useEffect(() => {
    if (tab !== 'nodes') return
    const timer = window.setInterval(() => {
      if (document.visibilityState !== 'hidden') {
        void refreshLiveNodes(false)
      }
    }, 5000)
    const onResume = () => {
      if (document.visibilityState !== 'hidden') {
        void refreshLiveNodes(false)
      }
    }
    document.addEventListener('visibilitychange', onResume)
    window.addEventListener('pageshow', onResume)
    window.addEventListener('online', onResume)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', onResume)
      window.removeEventListener('pageshow', onResume)
      window.removeEventListener('online', onResume)
    }
  }, [tab, refreshLiveNodes])

  // Keep sidebar alert badge fresh on non-nodes tabs without clobbering form inputs.
  useEffect(() => {
    if (tab === 'nodes' || tab === 'alerts') return
    const refreshBadge = () => {
      if (document.visibilityState === 'hidden') return
      void api
        .adminListAlerts(1)
        .then((aRes) => setAlertCount((aRes.active ?? []).length))
        .catch(() => undefined)
    }
    refreshBadge()
    const timer = window.setInterval(refreshBadge, 15000)
    return () => window.clearInterval(timer)
  }, [tab])

  useEffect(() => {
    return () => {
      for (const id of burstTimersRef.current) window.clearTimeout(id)
    }
  }, [])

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

  const orderedGroupNames = useMemo(() => {
    const names = nodeGroups.map((g) => g.name)
    const seen = new Set(names)
    for (const n of nodes) {
      if (n.group_name && !seen.has(n.group_name)) {
        seen.add(n.group_name)
        names.push(n.group_name)
      }
    }
    return names
  }, [nodeGroups, nodes])

  const groupCounts = useMemo(() => {
    const map = new Map<string, number>()
    let ungrouped = 0
    for (const n of nodes) {
      if (n.group_name) {
        map.set(n.group_name, (map.get(n.group_name) ?? 0) + 1)
      } else {
        ungrouped++
      }
    }
    return { map, ungrouped }
  }, [nodes])

  useEffect(() => {
    if (
      groupFilter !== 'ALL' &&
      groupFilter !== '__ungrouped__' &&
      !orderedGroupNames.includes(groupFilter)
    ) {
      setGroupFilter('ALL')
    }
  }, [groupFilter, orderedGroupNames])

  useEffect(() => {
    const existing = new Set(nodes.map((n) => n.id))
    setSelectedNodeIds((prev) => prev.filter((id) => existing.has(id)))
  }, [nodes])

  const filteredNodes = useMemo(() => {
    let base = nodes
    if (groupFilter === '__ungrouped__') {
      base = base.filter((n) => !n.group_name)
    } else if (groupFilter !== 'ALL') {
      base = base.filter((n) => n.group_name === groupFilter)
    }
    const q = query.trim().toLowerCase()
    if (!q) return base
    return base.filter(
      (n) =>
        n.name.toLowerCase().includes(q) ||
        n.id.toLowerCase().includes(q) ||
        n.group_name.toLowerCase().includes(q) ||
        n.region.toLowerCase().includes(q),
    )
  }, [nodes, groupFilter, query])

  const nodePager = usePagination(filteredNodes, 10)
  const probePager = usePagination(probes, 10)

  const pageNodeIds = useMemo(() => nodePager.items.map((n) => n.id), [nodePager.items])
  const allPageSelected =
    pageNodeIds.length > 0 && pageNodeIds.every((id) => selectedNodeIds.includes(id))
  const somePageSelected =
    !allPageSelected && pageNodeIds.some((id) => selectedNodeIds.includes(id))

  function toggleSelectNode(id: string, checked: boolean) {
    setSelectedNodeIds((prev) =>
      checked ? (prev.includes(id) ? prev : [...prev, id]) : prev.filter((x) => x !== id),
    )
  }

  function toggleSelectPage(checked: boolean) {
    if (checked) {
      setSelectedNodeIds((prev) => Array.from(new Set([...prev, ...pageNodeIds])))
    } else {
      const pageSet = new Set(pageNodeIds)
      setSelectedNodeIds((prev) => prev.filter((id) => !pageSet.has(id)))
    }
  }

  async function handleBatchAssignGroup() {
    if (selectedNodeIds.length === 0) return
    const target = batchGroupTarget === '__none__' ? '' : batchGroupTarget
    setBatchAssigning(true)
    try {
      await api.adminBatchAssignGroup(selectedNodeIds, target)
      toast.success(
        target
          ? tf('已将 {0} 台节点移至分组「{1}」', selectedNodeIds.length, target)
          : tf('已将 {0} 台节点移出分组', selectedNodeIds.length),
      )
      setSelectedNodeIds([])
      await loadNodes()
      onNodesChanged()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
    } finally {
      setBatchAssigning(false)
    }
  }

  const onlineCount = useMemo(() => nodes.filter((n) => n.online).length, [nodes])
  const cleanAgentVer = (agentVersion || version).replace(/^v/, '')
  const isAgentOutdated = useCallback(
    (n: AdminNode) => {
      const av = (n.host_info?.agent_version || '').replace(/^v/, '')
      if (!n.online || !av || !cleanAgentVer) return false
      const parse = (v: string) =>
        v
          .trim()
          .replace(/^v/, '')
          .split(/[-+]/)[0]
          .split('.')
          .slice(0, 3)
          .map((x) => Number.parseInt(x, 10) || 0)
      const target = parse(cleanAgentVer)
      const cur = parse(av)
      for (let i = 0; i < 3; i++) {
        if ((target[i] ?? 0) !== (cur[i] ?? 0)) return (target[i] ?? 0) > (cur[i] ?? 0)
      }
      return false
    },
    [cleanAgentVer],
  )
  const outdatedOnlineCount = useMemo(
    () => nodes.filter((n) => isAgentOutdated(n)).length,
    [nodes, isAgentOutdated],
  )
  const [updatingAll, setUpdatingAll] = useState(false)

  async function handleTriggerNodeUpdate(
    n: AdminNode,
    source?: 'auto' | 'controller' | 'github',
  ) {
    try {
      await api.adminTriggerNodeUpdate(n.id, source)
      toast.success(
        source === 'github'
          ? tf('已向「{0}」下发 GitHub 更新指令，节点将直接从 GitHub Releases 更新', n.name)
          : source === 'controller'
            ? tf('已向「{0}」下发主控更新指令，节点将从主控托管目录更新', n.name)
            : tf('已向「{0}」下发更新指令，节点将自动校验并热重启', n.name),
      )
      scheduleUpdateBurstRefresh()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('下发更新失败'))
    }
  }

  async function handleTriggerUpdateAll() {
    setUpdatingAll(true)
    try {
      const res = await api.adminTriggerUpdateAll(false)
      if (res.sent_count > 0) {
        toast.success(tf('已向 {0} 台在线节点下发更新指令', res.sent_count))
        scheduleUpdateBurstRefresh()
      } else {
        toast(t('所有在线节点已是最新版本'))
      }
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('下发更新失败'))
    } finally {
      setUpdatingAll(false)
    }
  }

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
      title: t('重置节点 Token'),
      description: tf('重置后「{0}」的旧 Agent 会立即断线，需使用新 Token 重新接入。确定继续吗？', n.name),
      confirmText: t('确认重置'),
      action: async () => {
        const res = await api.adminRotateToken(n.id)
        await loadNodes()
        setInspectNode({ ...n, token: res.token })
        toast.success(t('节点 Token 已重置'))
      },
    })
  }

  function requestResetCycleUsage(n: AdminNode) {
    setConfirmState({
      title: t('清零本周期流量'),
      description: tf('确定将「{0}」当前计费周期的已用流量和校准偏移归零吗？后续将从当前网卡读数重新累计。', n.name),
      confirmText: t('确认清零'),
      action: async () => {
        await api.adminUpdateNode(n.id, {
          name: n.name,
          group_name: n.group_name,
          region: n.region,
          tags: n.tags ?? '',
          note: n.note,
          hide_for_guest: Boolean(n.hide_for_guest),
          bandwidth_in_mbps: n.bandwidth_in_mbps ?? 0,
          bandwidth_out_mbps: n.bandwidth_out_mbps ?? 0,
          sort_order: n.sort_order,
          traffic_limit_bytes: n.traffic?.limit_bytes ?? 0,
          traffic_mode: n.traffic?.mode || 'both',
          traffic_reset_day: n.traffic?.reset_day ?? 1,
          traffic_monthly_add_bytes: n.traffic?.monthly_add_bytes ?? 0,
          billing_price: n.billing?.price ?? 0,
          billing_currency: n.billing?.currency || 'CNY',
          billing_cycle: n.billing?.cycle || '',
          billing_auto_renew: Boolean(n.billing?.auto_renew),
          expires_at: n.billing?.expires_at ?? 0,
          reset_cycle_usage: true,
        })
        setFormOpen(false)
        await loadNodes()
        onNodesChanged()
        toast.success(tf('已清零「{0}」本周期流量', n.name))
      },
    })
  }

  function requestDeleteNode(n: AdminNode) {
    setConfirmState({
      title: t('删除节点'),
      description: tf('确定永久删除节点「{0}」及其所有历史监控指标吗？此操作无法撤销。', n.name),
      confirmText: t('确认删除'),
      danger: true,
      action: async () => {
        await api.adminDeleteNode(n.id)
        if (inspectNode?.id === n.id) setInspectNode(null)
        await loadNodes()
        onNodesChanged()
        toast.success(tf('已删除节点「{0}」', n.name))
      },
    })
  }

  function requestDeleteProbe(p: ProbeTarget) {
    setConfirmState({
      title: t('删除拨测任务'),
      description: tf('确定删除拨测任务「{0}」及其所有延迟历史记录吗？在线 Agent 将自动停止探测该目标。', p.name),
      confirmText: t('确认删除'),
      danger: true,
      action: async () => {
        await api.adminDeleteProbe(p.id)
        await loadNodes()
        toast.success(tf('已删除拨测任务「{0}」', p.name))
      },
    })
  }

  function requestDeleteMCPToken(tok: MCPToken) {
    setConfirmState({
      title: t('吊销 MCP 令牌'),
      description: tf('确定吊销令牌「{0}」({1}) 吗？吊销后使用该令牌的 AI Agent 将立即失去访问权限。', tok.name, tok.prefix),
      confirmText: t('确认吊销'),
      danger: true,
      action: async () => {
        await api.adminDeleteMCPToken(tok.id)
        await loadNodes()
        toast.success(tf('已吊销令牌「{0}」', tok.name))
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
      setError(err instanceof Error ? err.message : t('更新 MCP 状态失败'))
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
      setError(err instanceof Error ? err.message : t('操作失败'))
      setConfirmState(null)
    } finally {
      setConfirmLoading(false)
    }
  }

  const navItems: { id: AdminTab; label: string; icon: typeof Server; count?: number }[] = [
    { id: 'nodes', label: t('节点管理'), icon: Server, count: nodes.length },
    { id: 'probes', label: t('网络拨测'), icon: Activity, count: probes.length },
    { id: 'alerts', label: t('告警'), icon: Bell, count: alertCount },
    { id: 'incidents', label: t('事件公告'), icon: Megaphone, count: incidentCount },
    { id: 'mcp', label: t('MCP 接入'), icon: Bot, count: mcpTokens.length },
    { id: 'settings', label: t('系统设置'), icon: Settings },
  ]

  return (
    <div className="min-h-screen flex flex-col md:flex-row ph-canvas">
      {/* Desktop Left Sidebar */}
      <aside className="hidden md:flex md:w-60 xl:w-64 shrink-0 ph-surface border-r ph-border flex-col sticky top-0 h-screen">
        {/* Brand */}
        <div className="h-14 px-4 border-b ph-border flex items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 min-w-0">
            <Logo className="w-7 h-7 rounded-[var(--ok-r-1)]" />
            <span className="font-medium text-sm ph-text truncate">{settings.site_name}</span>
          </div>
          <Badge tone="neutral">{t('控制台')}</Badge>
        </div>

        {/* Navigation */}
        <nav className="p-3 space-y-1 flex-1">
          <div className="px-2.5 pt-1 pb-1.5 text-[11px] ph-text-3">{t('管理菜单')}</div>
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
            {t('返回监控面板')}
          </Button>

          <div className="px-1.5 pt-0.5 flex items-center justify-between gap-2 text-xs">
            <div className="min-w-0">
              <div className="font-medium ph-text truncate">{username || 'admin'}</div>
              <div className="text-[10px] ph-text-3">Pharos v{version}</div>
            </div>
            <div className="flex items-center gap-0.5">
              <LangToggle />
              <ThemeToggle />
              <Button
                type="button"
                variant="ghost"
                size="sm"
                iconOnly
                onClick={onLogout}
                title={t('退出登录')}
                aria-label={t('退出登录')}
              >
                <LogOut className="w-3.5 h-3.5" />
              </Button>
            </div>
          </div>
        </div>
      </aside>

      {/* Mobile Top Nav: double-row for full-width scrollable tabs */}
      <div className="md:hidden sticky top-0 z-30 ph-surface border-b ph-border pt-[env(safe-area-inset-top)]">
        <div className="h-12 px-3 flex items-center justify-between gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onBack}>
            <ArrowLeft className="w-3.5 h-3.5" />
            {t('监控')}
          </Button>

          <div className="flex items-center gap-0.5 shrink-0">
            <LangToggle />
            <ThemeToggle />
            <Button
              type="button"
              variant="ghost"
              size="sm"
              iconOnly
              onClick={onLogout}
              aria-label={t('退出登录')}
            >
              <LogOut className="w-4 h-4" />
            </Button>
          </div>
        </div>

        <div className="px-3 pb-2 pt-0.5 overflow-x-auto no-scrollbar border-t ph-border/60">
          <div className="inline-flex items-center gap-1.5 min-w-max">
            {navItems.map((item) => {
              const Icon = item.icon
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setTab(item.id)}
                  className={`inline-flex items-center gap-1.5 px-3 h-8 rounded-full text-xs whitespace-nowrap transition-colors cursor-pointer ${
                    tab === item.id
                      ? 'bg-[var(--ok-inverse)] text-[var(--ok-on-inverse)] font-medium'
                      : 'bg-[var(--ok-fill)] ph-text-2 hover:bg-[var(--ok-fill-hover)]'
                  }`}
                >
                  <Icon className="w-3.5 h-3.5 shrink-0" />
                  <span>{item.label}</span>
                  {item.count !== undefined && item.count > 0 && (
                    <span className="text-[11px] tabular opacity-75">{item.count}</span>
                  )}
                </button>
              )
            })}
          </div>
        </div>
      </div>

      {/* Right Main Area */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Clean Page Header aligned with centered workspace (hidden on mobile when no actions) */}
        <header
          className={`${tab === 'alerts' || tab === 'settings' ? 'hidden md:block' : ''} md:sticky md:top-0 z-20 h-13 sm:h-14 ph-surface border-b ph-border`}
        >
          <div className="max-w-6xl mx-auto h-full px-3.5 sm:px-6 lg:px-8 flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <h1 className="text-sm font-medium ph-text truncate">
                {tab === 'nodes'
                  ? t('节点管理')
                  : tab === 'probes'
                    ? t('网络拨测')
                    : tab === 'alerts'
                      ? t('告警')
                      : tab === 'incidents'
                        ? t('事件公告')
                        : tab === 'mcp'
                          ? t('MCP 接入')
                          : t('系统设置')}
              </h1>
              {tab === 'nodes' && (
                <span className="hidden sm:inline-block text-xs ph-text-3 tabular">
                  {onlineCount} {t('在线')} / {nodes.length}
                </span>
              )}
            </div>

            {tab === 'nodes' && (
              <div className="flex items-center gap-2">
                <div className="hidden sm:block w-56 lg:w-64">
                  <SearchInput
                    size="sm"
                    value={query}
                    onChange={setQuery}
                    placeholder={t('搜索节点 / 分组 / 地区')}
                  />
                </div>
                {outdatedOnlineCount > 0 && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    loading={updatingAll}
                    onClick={() => void handleTriggerUpdateAll()}
                  >
                    <ArrowUpCircle className="w-3.5 h-3.5" />
                    <span className="hidden sm:inline">
                      {tf('更新节点 ({0})', outdatedOnlineCount)}
                    </span>
                    <span className="sm:hidden">{outdatedOnlineCount}</span>
                  </Button>
                )}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setGroupModalOpen(true)}
                >
                  <FolderKanban className="w-3.5 h-3.5" />
                  <span className="hidden sm:inline">{t('分组管理')}</span>
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  iconOnly
                  onClick={() => void refreshLiveNodes(true)}
                  title={t('刷新')}
                  aria-label={t('刷新')}
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${refreshingNodes ? 'animate-spin' : ''}`} />
                </Button>
                <Button type="button" variant="primary" size="sm" onClick={openCreate}>
                  <Plus className="w-3.5 h-3.5" />
                  {t('添加节点')}
                </Button>
              </div>
            )}

            {tab === 'probes' && (
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setProbePresetOpen(true)}
                >
                  <Sparkles className="w-3.5 h-3.5" />
                  {t('导入预设')}
                </Button>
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
                  {t('添加拨测')}
                </Button>
              </div>
            )}

            {tab === 'incidents' && (
              <Button
                type="button"
                variant="primary"
                size="sm"
                onClick={() => setIncidentCreateSignal((v) => v + 1)}
              >
                <Plus className="w-3.5 h-3.5" />
                {t('新增事件 / 公告')}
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
                {t('创建令牌')}
              </Button>
            )}
          </div>
        </header>

        {/* Page Content */}
        <main className="flex-1 w-full max-w-6xl mx-auto px-3.5 sm:px-6 lg:px-8 pt-4 sm:pt-6 pb-[calc(1.5rem+env(safe-area-inset-bottom))]">
          {error && (
            <div className="mb-4">
              <Alert tone="danger" closable onClose={() => setError('')}>
                {error}
              </Alert>
            </div>
          )}

          {tab === 'nodes' ? (
            <div className="space-y-4 sm:space-y-5">
              {/* Balanced KPI Overview Strip */}
              <div className="grid grid-cols-2 lg:grid-cols-4 gap-2.5 sm:gap-3.5">
                <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
                  <div className="text-[11px] ph-text-3 truncate">{t('在线节点')}</div>
                  <div className="mt-1 flex items-baseline gap-1.5 tabular whitespace-nowrap">
                    <span className="text-base sm:text-lg font-medium ph-text">{onlineCount}</span>
                    <span className="text-xs ph-text-3">/ {nodes.length}</span>
                  </div>
                  <div className="mt-1 text-[11px] truncate">
                    {nodes.length - onlineCount > 0 ? (
                      <span className="text-[var(--ok-danger-text)]">
                        {tf('{0} 个节点离线', nodes.length - onlineCount)}
                      </span>
                    ) : (
                      <span className="text-[var(--ok-success-text)]">{t('全部运行正常')}</span>
                    )}
                  </div>
                </div>

                <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
                  <div className="text-[11px] ph-text-3 truncate">{t('月均支出')}</div>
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
                      : t('可在节点编辑中记录费用')}
                  </div>
                </div>

                <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
                  <div className="text-[11px] ph-text-3 truncate">{t('续费与到期')}</div>
                  <div className="mt-1 flex items-baseline gap-2 tabular whitespace-nowrap">
                    {billingSummary.expired > 0 ? (
                      <span className="text-base font-medium text-[var(--ok-danger-text)]">
                        {tf('{0} 台已到期', billingSummary.expired)}
                      </span>
                    ) : billingSummary.expiringSoon > 0 ? (
                      <span className="text-base font-medium text-[var(--ok-warning-text)]">
                        {tf('{0} 台临期', billingSummary.expiringSoon)}
                      </span>
                    ) : (
                      <span className="text-base font-medium ph-text">{t('状态正常')}</span>
                    )}
                  </div>
                  <div className="mt-1 text-[11px] ph-text-3 truncate">
                    {billingSummary.expiringSoon > 0
                      ? `${billingSummary.expiringSoon} 台将在 7 天内到期`
                      : t('7 天内无即将到期节点')}
                  </div>
                </div>

                <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
                  <div className="text-[11px] ph-text-3 truncate">{t('拨测与 AI 接入')}</div>
                  <div className="mt-1 flex items-baseline gap-1.5 sm:gap-2 tabular whitespace-nowrap">
                    <span className="text-base sm:text-lg font-medium ph-text">{probes.length}</span>
                    <span className="text-xs ph-text-3">{t('拨测')}</span>
                    <span className="ph-text-3">·</span>
                    <span className="text-base sm:text-lg font-medium ph-text">{mcpTokens.length}</span>
                    <span className="text-xs ph-text-3">MCP</span>
                  </div>
                  <div className="mt-1 text-[11px] ph-text-3 truncate">
                    {settings.public_url ? (
                      <span>{settings.public_url}</span>
                    ) : (
                      <button
                        type="button"
                        onClick={() => setTab('settings')}
                        className="ph-text-2 hover:text-[var(--ok-text)] underline underline-offset-2 cursor-pointer"
                      >
                        {t('去配置公开访问域名 / IP')}
                      </button>
                    )}
                  </div>
                </div>
              </div>

              {/* Mobile search bar for nodes */}
              {nodes.length > 0 && (
                <div className="sm:hidden">
                  <SearchInput
                    size="sm"
                    value={query}
                    onChange={setQuery}
                    placeholder={t('搜索节点 / 分组 / 地区')}
                  />
                </div>
              )}

              {/* Group Filter Strip & Batch Group Bar */}
              {(orderedGroupNames.length > 0 || selectedNodeIds.length > 0) && (
                <div className="flex flex-wrap items-center justify-between gap-2.5">
                  {orderedGroupNames.length > 0 && (
                    <div className="flex items-center gap-1.5 overflow-x-auto sm:flex-wrap pb-0.5 sm:pb-0">
                      <Chip
                        selected={groupFilter === 'ALL'}
                        onClick={() => setGroupFilter('ALL')}
                      >
                        {t('全部')} ({nodes.length})
                      </Chip>
                      {orderedGroupNames.map((g) => (
                        <Chip
                          key={g}
                          selected={groupFilter === g}
                          onClick={() => setGroupFilter(g)}
                        >
                          {g} ({groupCounts.map.get(g) ?? 0})
                        </Chip>
                      ))}
                      {groupCounts.ungrouped > 0 && (
                        <Chip
                          selected={groupFilter === '__ungrouped__'}
                          onClick={() => setGroupFilter('__ungrouped__')}
                        >
                          {t('未分组')} ({groupCounts.ungrouped})
                        </Chip>
                      )}
                    </div>
                  )}

                  {selectedNodeIds.length > 0 && (
                    <div className="flex flex-wrap items-center gap-2 ml-auto">
                      <span className="text-xs ph-text-2 tabular">
                        {tf('已选 {0} 台', selectedNodeIds.length)}
                      </span>
                      <div className="w-36">
                        <Select
                          size="sm"
                          block
                          value={batchGroupTarget}
                          onChange={setBatchGroupTarget}
                          options={[
                            { value: '__none__', label: t('移出分组（未分组）') },
                            ...orderedGroupNames.map((g) => ({ value: g, label: g })),
                          ]}
                          aria-label={t('目标分组')}
                        />
                      </div>
                      <Button
                        type="button"
                        variant="primary"
                        size="sm"
                        loading={batchAssigning}
                        onClick={() => void handleBatchAssignGroup()}
                      >
                        {t('应用分组')}
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => setSelectedNodeIds([])}
                      >
                        {t('取消')}
                      </Button>
                    </div>
                  )}
                </div>
              )}

              {/* Nodes List Card (mobile cards + desktop table) */}
              <div className="ph-card overflow-hidden">
                {loading ? (
                  <div className="py-12 text-center text-xs ph-text-3">{t('加载中...')}</div>
                ) : filteredNodes.length === 0 ? (
                  <div className="py-10">
                    <EmptyState
                      size="sm"
                      icon={<Server className="w-5 h-5" />}
                      title={query ? t('没有匹配的节点') : t('暂无监控节点')}
                      description={
                        query ? t('尝试调整搜索关键词') : t('添加节点后会生成一键 systemd 安装命令')
                      }
                      actions={
                        !query ? (
                          <Button type="button" variant="primary" size="sm" onClick={openCreate}>
                            <Plus className="w-3.5 h-3.5" />
                            {t('添加第一个节点')}
                          </Button>
                        ) : undefined
                      }
                    />
                  </div>
                ) : (
                  <>
                    {/* Mobile Node Cards */}
                    <div className="md:hidden divide-y" style={{ borderColor: 'var(--ok-line)' }}>
                      {nodePager.items.map((n) => (
                        <div key={n.id} className="p-4 space-y-3">
                          <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span
                                  className="w-2 h-2 rounded-full shrink-0"
                                  style={{
                                    backgroundColor: n.online
                                      ? 'var(--ok-success)'
                                      : 'var(--ok-text-3)',
                                  }}
                                />
                                <span className="font-medium text-sm ph-text truncate">{n.name}</span>
                                {!n.online && <Badge tone="neutral">{t('离线')}</Badge>}
                                {n.hide_for_guest && (
                                  <Badge tone="warning">
                                    <EyeOff className="w-3 h-3" />
                                    {t('隐藏')}
                                  </Badge>
                                )}
                                {isAgentOutdated(n) && (
                                  <Badge tone="warning">
                                    {t('可更新')}
                                  </Badge>
                                )}
                              </div>
                              <div className="text-[11px] ph-text-3 mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5">
                                <span>{n.id}</span>
                                {n.host_info?.agent_version && (
                                  <span className="tabular">· v{n.host_info.agent_version.replace(/^v/, '')}</span>
                                )}
                                {(n.host_info?.public_ipv4 || n.host_info?.public_ipv6) && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      copyIP(n.host_info!.public_ipv4 || n.host_info!.public_ipv6!)
                                    }
                                    className="inline-flex items-center gap-1 ph-text-2 tabular cursor-pointer"
                                  >
                                    <span>· {n.host_info.public_ipv4 || n.host_info.public_ipv6}</span>
                                    <Copy className="w-2.5 h-2.5" />
                                  </button>
                                )}
                              </div>
                            </div>
                            <div className="flex items-center gap-1.5 shrink-0 text-xs ph-text-2">
                              <RegionBadge code={n.region || n.host_info?.geo_country_code} />
                              {n.group_name && <span>{n.group_name}</span>}
                            </div>
                          </div>

                          {((n.bandwidth_in_mbps ?? 0) > 0 ||
                            (n.bandwidth_out_mbps ?? 0) > 0 ||
                            splitTags(n.tags).length > 0 ||
                            n.billing?.expires_at ||
                            (n.billing?.price ?? 0) > 0 ||
                            n.note) && (
                            <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                              <BandwidthBadge
                                inMbps={n.bandwidth_in_mbps}
                                outMbps={n.bandwidth_out_mbps}
                              />
                              {splitTags(n.tags).map((tag) => (
                                <span
                                  key={tag}
                                  className="px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 leading-none"
                                >
                                  {tag}
                                </span>
                              ))}
                              {n.billing?.price ? (
                                <span className="ph-text-2 tabular">
                                  {currencySymbol(n.billing.currency)}
                                  {n.billing.price}
                                  {n.billing.cycle ? `/${billingCycleLabel(n.billing.cycle)}` : ''}
                                </span>
                              ) : null}
                              {(() => {
                                const d = expiryDaysLeft(n.billing?.expires_at)
                                if (d === null) return null
                                return (
                                  <span
                                    className="inline-flex items-center gap-0.5 tabular"
                                    style={{
                                      color:
                                        d <= 0
                                          ? 'var(--ok-danger-text)'
                                          : d <= 7
                                            ? 'var(--ok-warning-text)'
                                            : 'var(--ok-text-3)',
                                    }}
                                  >
                                    {n.billing?.auto_renew && <RefreshCw className="w-2.5 h-2.5" />}
                                    <span>{d <= 0 ? t('已到期') : tf('{0} 天后到期', d)}</span>
                                  </span>
                                )
                              })()}
                              {n.note && <span className="ph-text-3 truncate max-w-full">· {n.note}</span>}
                            </div>
                          )}

                          <div className="text-xs tabular">
                            {n.traffic && n.traffic.limit_bytes > 0 ? (
                              <div className="space-y-1.5">
                                <div className="flex items-center justify-between gap-2">
                                  <span className="ph-text font-medium">
                                    {formatBytes(n.traffic.used_total)} /{' '}
                                    {formatBytes(n.traffic.limit_bytes)}
                                  </span>
                                  <span className="ph-text-3">
                                    {n.traffic.used_percent.toFixed(1)}% ·{' '}
                                    {n.traffic.reset_day === 0
                                      ? t('不清零')
                                      : (n.traffic.monthly_add_bytes ?? 0) > 0
                                        ? tf(
                                            '每月 {0} 日 +{1}',
                                            n.traffic.reset_day,
                                            formatBytes(n.traffic.monthly_add_bytes),
                                          )
                                        : tf('每月 {0} 日重置', n.traffic.reset_day)}
                                  </span>
                                </div>
                                <Progress
                                  size="sm"
                                  value={Math.min(100, Math.max(0, n.traffic.used_percent))}
                                  tone={progressTone(n.traffic.used_percent)}
                                  noDoneState
                                  label={tf('{0} 月流量使用率', n.name)}
                                />
                              </div>
                            ) : (
                              <div className="flex items-center justify-between gap-2 ph-text-2">
                                <span>
                                  {formatBytes(n.traffic?.used_total)}{' '}
                                  <span className="ph-text-3">/ {t('不限')}</span>
                                </span>
                                <span className="text-[11px] ph-text-3">
                                  {(n.traffic?.reset_day ?? 1) === 0
                                    ? t('不清零')
                                    : tf('每月 {0} 日重置', n.traffic?.reset_day ?? 1)}
                                </span>
                              </div>
                            )}
                          </div>

                          <div className="flex items-center gap-2 pt-1">
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              className="flex-1"
                              onClick={() => setInspectNode(n)}
                            >
                              <Terminal className="w-3 h-3" />
                              {t('接入')}
                            </Button>
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              className="flex-1"
                              onClick={() => openEdit(n)}
                            >
                              <Pencil className="w-3 h-3" />
                              {t('编辑')}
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
                                icon={<ArrowUpCircle className="w-3.5 h-3.5" />}
                                disabled={!n.online}
                                onSelect={() => void handleTriggerNodeUpdate(n)}
                              >
                                {t('立即更新 Agent')}
                              </MenuItem>
                              <MenuItem
                                icon={<ArrowUpCircle className="w-3.5 h-3.5" />}
                                disabled={!n.online}
                                onSelect={() => void handleTriggerNodeUpdate(n, 'github')}
                              >
                                {t('从 GitHub 更新 Agent')}
                              </MenuItem>
                              <MenuItem
                                icon={<ArrowUpCircle className="w-3.5 h-3.5" />}
                                disabled={!n.online}
                                onSelect={() => void handleTriggerNodeUpdate(n, 'controller')}
                              >
                                {t('从主控更新 Agent')}
                              </MenuItem>
                              <MenuItem
                                icon={<RotateCcw className="w-3.5 h-3.5" />}
                                onSelect={() => requestResetCycleUsage(n)}
                              >
                                {t('清零本周期流量')}
                              </MenuItem>
                              <MenuItem
                                icon={<KeyRound className="w-3.5 h-3.5" />}
                                onSelect={() => requestRotateToken(n)}
                              >
                                {t('重置节点 Token')}
                              </MenuItem>
                              <MenuSeparator />
                              <MenuItem
                                tone="danger"
                                icon={<Trash2 className="w-3.5 h-3.5" />}
                                onSelect={() => requestDeleteNode(n)}
                              >
                                {t('删除节点')}
                              </MenuItem>
                            </DropdownMenu>
                          </div>
                        </div>
                      ))}
                    </div>

                    {/* Desktop Node Table */}
                    <div className="hidden md:block overflow-x-auto">
                      <table className="w-full text-left text-sm ph-table">
                      <thead>
                        <tr className="text-xs">
                          <th className="py-3 pl-4 pr-1 w-9">
                            <Checkbox
                              checked={allPageSelected}
                              indeterminate={somePageSelected}
                              onChange={toggleSelectPage}
                              aria-label={t('全选当前页')}
                            />
                          </th>
                          <th className="py-3 px-4">{t('节点')}</th>
                          <th className="py-3 px-4">{t('分组 / 地区')}</th>
                          <th className="py-3 px-4">{t('月流量配额')}</th>
                          <th className="py-3 px-5 text-right">{t('操作')}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {nodePager.items.map((n) => (
                          <tr key={n.id} className="ph-row-hover transition-colors">
                            <td className="py-3.5 pl-4 pr-1 w-9 align-top">
                              <div className="pt-0.5">
                                <Checkbox
                                  checked={selectedNodeIds.includes(n.id)}
                                  onChange={(checked) => toggleSelectNode(n.id, checked)}
                                  aria-label={n.name}
                                />
                              </div>
                            </td>
                            <td className="py-3.5 px-4">
                              <div className="flex items-center gap-2">
                                <span
                                  className="w-2 h-2 rounded-full shrink-0"
                                  style={{
                                    backgroundColor: n.online
                                      ? 'var(--ok-success)'
                                      : 'var(--ok-text-3)',
                                  }}
                                  title={n.online ? t('在线') : t('离线')}
                                />
                                <span className="font-medium ph-text">{n.name}</span>
                                {!n.online && <Badge tone="neutral">{t('离线')}</Badge>}
                                {n.hide_for_guest && (
                                  <Badge tone="warning">
                                    <EyeOff className="w-3 h-3" />
                                    {t('隐藏')}
                                  </Badge>
                                )}
                                {isAgentOutdated(n) && (
                                  <Badge tone="warning">
                                    {t('可更新')}
                                  </Badge>
                                )}
                              </div>
                              <div className="text-[11px] ph-text-3 pl-4 mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5">
                                <span>{n.id}</span>
                                {n.host_info?.agent_version && (
                                  <span className="tabular">· v{n.host_info.agent_version.replace(/^v/, '')}</span>
                                )}
                                {(n.host_info?.public_ipv4 || n.host_info?.public_ipv6) && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      copyIP(n.host_info!.public_ipv4 || n.host_info!.public_ipv6!)
                                    }
                                    title={t('点击复制公网 IP（仅管理员可见）')}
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
                              {((n.bandwidth_in_mbps ?? 0) > 0 ||
                                (n.bandwidth_out_mbps ?? 0) > 0 ||
                                splitTags(n.tags).length > 0) && (
                                <div className="mt-1 flex flex-wrap items-center gap-1">
                                  <BandwidthBadge
                                    inMbps={n.bandwidth_in_mbps}
                                    outMbps={n.bandwidth_out_mbps}
                                  />
                                  {splitTags(n.tags).map((tag) => (
                                    <span
                                      key={tag}
                                      className="px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 leading-none"
                                    >
                                      {tag}
                                    </span>
                                  ))}
                                </div>
                              )}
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
                                        title={`${formatFullDate(n.billing?.expires_at)}${n.billing?.auto_renew ? ` · ${t('自动续费')}` : ''}`}
                                        className="inline-flex items-center gap-0.5"
                                        style={{
                                          color:
                                            d <= 0
                                              ? 'var(--ok-danger-text)'
                                              : d <= 7
                                                ? 'var(--ok-warning-text)'
                                                : 'var(--ok-text-3)',
                                        }}
                                      >
                                        {n.billing?.auto_renew && <RefreshCw className="w-2.5 h-2.5" />}
                                        <span>{d <= 0 ? t('已到期') : tf('{0} 天后到期', d)}</span>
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
                                    label={tf('{0} 月流量使用率', n.name)}
                                  />
                                  <div className="text-[11px] ph-text-3">
                                    {t(trafficModeLabel(n.traffic.mode))} ·{' '}
                                    {n.traffic.reset_day === 0
                                      ? t('不清零')
                                      : (n.traffic.monthly_add_bytes ?? 0) > 0
                                        ? tf(
                                            '每月 {0} 日 +{1}',
                                            n.traffic.reset_day,
                                            formatBytes(n.traffic.monthly_add_bytes),
                                          )
                                        : tf('每月 {0} 日重置', n.traffic.reset_day)}
                                  </div>
                                </div>
                              ) : (
                                <div>
                                  <div className="ph-text">
                                    {formatBytes(n.traffic?.used_total)}
                                    <span className="ph-text-3 ml-1">/ {t('不限')}</span>
                                  </div>
                                  <div className="text-[11px] ph-text-3 mt-0.5">
                                    {(n.traffic?.reset_day ?? 1) === 0
                                      ? t('不清零')
                                      : tf('每月 {0} 日重置', n.traffic?.reset_day ?? 1)}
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
                                  {t('接入')}
                                </Button>
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="sm"
                                  onClick={() => openEdit(n)}
                                >
                                  <Pencil className="w-3 h-3" />
                                  {t('编辑')}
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
                                    icon={<ArrowUpCircle className="w-3.5 h-3.5" />}
                                    disabled={!n.online}
                                    onSelect={() => void handleTriggerNodeUpdate(n)}
                                  >
                                    {t('立即更新 Agent')}
                                  </MenuItem>
                                  <MenuItem
                                    icon={<ArrowUpCircle className="w-3.5 h-3.5" />}
                                    disabled={!n.online}
                                    onSelect={() => void handleTriggerNodeUpdate(n, 'github')}
                                  >
                                    {t('从 GitHub 更新 Agent')}
                                  </MenuItem>
                                  <MenuItem
                                    icon={<ArrowUpCircle className="w-3.5 h-3.5" />}
                                    disabled={!n.online}
                                    onSelect={() => void handleTriggerNodeUpdate(n, 'controller')}
                                  >
                                    {t('从主控更新 Agent')}
                                  </MenuItem>
                                  <MenuItem
                                    icon={<RotateCcw className="w-3.5 h-3.5" />}
                                    onSelect={() => requestResetCycleUsage(n)}
                                  >
                                    {t('清零本周期流量')}
                                  </MenuItem>
                                  <MenuItem
                                    icon={<KeyRound className="w-3.5 h-3.5" />}
                                    onSelect={() => requestRotateToken(n)}
                                  >
                                    {t('重置节点 Token')}
                                  </MenuItem>
                                  <MenuSeparator />
                                  <MenuItem
                                    tone="danger"
                                    icon={<Trash2 className="w-3.5 h-3.5" />}
                                    onSelect={() => requestDeleteNode(n)}
                                  >
                                    {t('删除节点')}
                                  </MenuItem>
                                </DropdownMenu>
                              </div>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                      </table>
                    </div>
                    <TablePagination
                      total={nodePager.total}
                      page={nodePager.page}
                      pageSize={nodePager.pageSize}
                      onPageChange={nodePager.setPage}
                      onPageSizeChange={nodePager.setPageSize}
                    />
                  </>
                )}
              </div>
            </div>
          ) : tab === 'probes' ? (
            <div className="ph-card overflow-hidden">
              {loading ? (
                <div className="py-12 text-center text-xs ph-text-3">{t('加载中...')}</div>
              ) : probes.length === 0 ? (
                <div className="py-10">
                  <EmptyState
                    size="sm"
                    icon={<Activity className="w-5 h-5" />}
                    title={t('还没有配置网络拨测任务')}
                    description={t('可一键导入国内三网或海外常用预设，或手动添加 TCPing / ICMP / HTTP / DNS / TLS 拨测任务')}
                    actions={
                      <div className="flex flex-wrap items-center justify-center gap-2">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          onClick={() => setProbePresetOpen(true)}
                        >
                          <Sparkles className="w-3.5 h-3.5" />
                          {t('导入预设')}
                        </Button>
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
                          {t('添加第一个拨测任务')}
                        </Button>
                      </div>
                    }
                  />
                </div>
              ) : (
                <>
                  {/* Mobile Probe Cards */}
                  <div className="md:hidden divide-y" style={{ borderColor: 'var(--ok-line)' }}>
                    {probePager.items.map((p) => (
                      <div key={p.id} className="p-4 space-y-2.5">
                        <div className="flex items-start justify-between gap-2">
                          <div className="min-w-0">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="font-medium text-sm ph-text truncate">{p.name}</span>
                              <Badge tone="neutral">{p.type.toUpperCase()}</Badge>
                              <Badge tone={p.enabled ? 'success' : 'neutral'} dot>
                                {p.enabled ? t('启用') : t('停用')}
                              </Badge>
                              {p.all_nodes !== false ? (
                                <Badge tone="neutral">{t('全部节点')}</Badge>
                              ) : (p.node_ids?.length ?? 0) === 0 ? (
                                <Badge tone="warning">{t('未分配节点')}</Badge>
                              ) : (
                                <Badge tone="info">
                                  {tf('指定 {0} 台', p.node_ids?.length ?? 0)}
                                </Badge>
                              )}
                            </div>
                            <div className="text-xs ph-text-2 mt-1 break-all">{p.target}</div>
                            {p.all_nodes === false && (p.node_ids?.length ?? 0) > 0 && (
                              <div className="text-[11px] ph-text-3 mt-1 truncate">
                                {(p.node_ids ?? [])
                                  .map((nid) => nodes.find((n) => n.id === nid)?.name ?? nid)
                                  .join(' · ')}
                              </div>
                            )}
                          </div>
                          <span className="text-[11px] ph-text-3 tabular shrink-0">{p.interval_sec}s</span>
                        </div>
                        <div className="flex items-center gap-2 pt-1">
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="flex-1"
                            onClick={() => {
                              setEditingProbe(p)
                              setProbeModalOpen(true)
                            }}
                          >
                            <Pencil className="w-3 h-3" />
                            {t('编辑')}
                          </Button>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            iconOnly
                            onClick={() => requestDeleteProbe(p)}
                            aria-label="删除拨测"
                          >
                            <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>

                  {/* Desktop Probe Table */}
                  <div className="hidden md:block overflow-x-auto">
                    <table className="w-full text-left text-sm ph-table">
                      <thead>
                        <tr className="text-xs">
                          <th className="py-3 px-5">{t('任务名称')}</th>
                          <th className="py-3 px-4">{t('协议')}</th>
                          <th className="py-3 px-4">{t('探测目标')}</th>
                          <th className="py-3 px-4">{t('适用节点')}</th>
                          <th className="py-3 px-4">{t('探测间隔')}</th>
                          <th className="py-3 px-4">{t('状态')}</th>
                          <th className="py-3 px-5 text-right">{t('操作')}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {probePager.items.map((p) => (
                          <tr key={p.id} className="ph-row-hover transition-colors">
                            <td className="py-3 px-5 font-medium ph-text">{p.name}</td>
                            <td className="py-3 px-4">
                              <Badge tone="neutral">{p.type.toUpperCase()}</Badge>
                            </td>
                            <td className="py-3 px-4 text-xs ph-text-2">{p.target}</td>
                            <td className="py-3 px-4 text-xs">
                              {p.all_nodes !== false ? (
                                <Badge tone="neutral">{t('全部节点')}</Badge>
                              ) : (p.node_ids?.length ?? 0) === 0 ? (
                                <Badge tone="warning">{t('未分配节点')}</Badge>
                              ) : (
                                <span
                                  title={(p.node_ids ?? [])
                                    .map((nid) => nodes.find((n) => n.id === nid)?.name ?? nid)
                                    .join(', ')}
                                  className="inline-flex items-center gap-1.5 max-w-[200px]"
                                >
                                  <Badge tone="info" className="shrink-0">
                                    {tf('指定 {0} 台', p.node_ids?.length ?? 0)}
                                  </Badge>
                                  <span className="text-[11px] ph-text-3 truncate">
                                    {(p.node_ids ?? [])
                                      .map((nid) => nodes.find((n) => n.id === nid)?.name ?? nid)
                                      .join(' · ')}
                                  </span>
                                </span>
                              )}
                            </td>
                            <td className="py-3 px-4 text-xs ph-text-3 tabular">{p.interval_sec}s</td>
                            <td className="py-3 px-4">
                              <Badge tone={p.enabled ? 'success' : 'neutral'} dot>
                                {p.enabled ? t('启用') : t('停用')}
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
                                  {t('编辑')}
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
                  </div>
                  <TablePagination
                    total={probePager.total}
                    page={probePager.page}
                    pageSize={probePager.pageSize}
                    onPageChange={probePager.setPage}
                    onPageSizeChange={probePager.setPageSize}
                  />
                </>
              )}
            </div>
          ) : tab === 'alerts' ? (
            <AlertsPanel onChanged={() => void loadNodes()} onActiveCountChange={setAlertCount} />
          ) : tab === 'incidents' ? (
            <IncidentsPanel
              onChanged={() => void loadNodes()}
              createSignal={incidentCreateSignal}
            />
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
        probes={probes}
        groups={orderedGroupNames}
        onClose={() => setFormOpen(false)}
        onRequestResetCycle={(n) => requestResetCycleUsage(n)}
        onSaved={(saved, isNew) => {
          setFormOpen(false)
          if (isNew) setInspectNode(saved)
          void loadNodes()
          onNodesChanged()
        }}
      />

      {/* Node Groups Manager Modal */}
      <NodeGroupModal
        open={groupModalOpen}
        groups={nodeGroups}
        nodes={nodes}
        onClose={() => setGroupModalOpen(false)}
        onChanged={async () => {
          await loadNodes()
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
        nodes={nodes}
        onClose={() => setProbeModalOpen(false)}
        onSaved={() => {
          setProbeModalOpen(false)
          void loadNodes()
        }}
      />

      {/* Probe Preset Batch Import Modal */}
      <ProbePresetModal
        open={probePresetOpen}
        nodes={nodes}
        existingProbes={probes}
        onClose={() => setProbePresetOpen(false)}
        onImported={() => {
          setProbePresetOpen(false)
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
