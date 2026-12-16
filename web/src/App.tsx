import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  ArrowDown,
  ArrowUp,
  Bot,
  EyeOff,
  GitCompare,
  LayoutDashboard,
  LayoutGrid,
  List,
  LogIn,
  LogOut,
  Moon,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Server,
  Settings,
  ShieldCheck,
  Sun,
  Terminal,
} from 'lucide-react'
import {
  Badge,
  Button,
  Chip,
  CommandPalette,
  EmptyState,
  Kbd,
  Progress,
  Segmented,
  Select,
  toast,
  useOink,
  type CommandItem,
  type SelectOptions,
} from 'oink-ui'
import { api, setUnauthorizedHandler } from './api'
import { BandwidthBadge } from './components/BandwidthBadge'
import { DeployModal } from './components/DeployModal'
import { LangToggle } from './components/LangToggle'
import { LoginView } from './components/LoginView'
import { GithubIcon, Logo } from './components/Logo'
import { ConfirmModal } from './components/Modal'
import { NodeFormModal } from './components/NodeFormModal'
import { RegionBadge } from './components/RegionBadge'
import { SetupView } from './components/SetupView'
import { ThemeToggle } from './components/ThemeToggle'

const AdminView = lazy(() =>
  import('./components/AdminView').then((m) => ({ default: m.AdminView })),
)
const CompareModal = lazy(() =>
  import('./components/CompareModal').then((m) => ({ default: m.CompareModal })),
)
const NodeDetailView = lazy(() =>
  import('./components/NodeDetailView').then((m) => ({ default: m.NodeDetailView })),
)
import { useI18n } from './i18n'
import type { AdminNode, BootstrapStatus, Incident, NodeOverview, SiteSettings } from './types'
import {
  billingCycleLabel,
  currencySymbol,
  daysUntil,
  expiryDaysLeft,
  formatBytes,
  formatFullDate,
  formatPercent,
  formatSpeed,
  formatUptime,
  splitTags,
  trafficModeShort,
} from './utils/format'
import {
  parseRoute,
  pushRoute,
  type AdminTab,
  type AppRoute,
  type SettingsSection,
} from './utils/route'

const GITHUB_URL = 'https://github.com/xiaoxura/pharos'

type ViewMode = 'card' | 'table'
type SortKey = 'default' | 'cpu' | 'mem' | 'net_in' | 'net_out' | 'traffic'

const SORT_OPTIONS: SelectOptions = [
  { value: 'default', label: '默认排序' },
  { value: 'cpu', label: 'CPU 降序' },
  { value: 'mem', label: '内存降序' },
  { value: 'net_in', label: '下行速率' },
  { value: 'net_out', label: '上行速率' },
  { value: 'traffic', label: '月流量占比' },
]

function metricTone(pct: number): 'accent' | 'warning' | 'danger' {
  if (pct >= 90) return 'danger'
  if (pct >= 75) return 'warning'
  return 'accent'
}

export function App() {
  const { resolvedTheme, setTheme } = useOink()
  const { t, tf } = useI18n()
  const [boot, setBoot] = useState<BootstrapStatus | null>(null)
  const [bootError, setBootError] = useState('')
  const [nodes, setNodes] = useState<NodeOverview[]>([])
  const [incidents, setIncidents] = useState<Incident[]>([])
  const [liveConnected, setLiveConnected] = useState(false)
  const [compareOpen, setCompareOpen] = useState(false)

  const [route, setRoute] = useState<AppRoute>(() => parseRoute())
  const page = route.page
  const selectedNodeId = route.page === 'detail' ? route.nodeId : null
  const [activeGroup, setActiveGroup] = useState<string>('ALL')
  const [viewMode, setViewMode] = useState<ViewMode>(() => {
    const saved = window.localStorage.getItem('pharos_view_mode')
    return saved === 'table' ? 'table' : 'card'
  })
  const [sortBy, setSortBy] = useState<SortKey>('default')
  const [showLoginModal, setShowLoginModal] = useState(false)
  const [paletteOpen, setPaletteOpen] = useState(false)

  const navigate = useCallback((next: AppRoute, replace = false) => {
    pushRoute(next, replace)
    setRoute(next)
  }, [])

  useEffect(() => {
    function onPopState() {
      setRoute(parseRoute())
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [])

  // Global Ctrl+K / Cmd+K shortcut for CommandPalette
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPaletteOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  function changeViewMode(m: ViewMode) {
    setViewMode(m)
    window.localStorage.setItem('pharos_view_mode', m)
  }

  // In-place quick modals for Monitoring Dashboard & Node Detail
  const [quickFormOpen, setQuickFormOpen] = useState(false)
  const [quickEditNode, setQuickEditNode] = useState<AdminNode | null>(null)
  const [quickDeployNode, setQuickDeployNode] = useState<AdminNode | null>(null)
  const [resetConfirmNode, setResetConfirmNode] = useState<AdminNode | null>(null)
  const [resettingCycle, setResettingCycle] = useState(false)

  const loadBootstrap = useCallback(async () => {
    try {
      const status = await api.bootstrap()
      setBoot(status)
      document.title = status.site_name || 'Pharos'
      if (!window.localStorage.getItem('pharos_view_mode') && status.default_view_mode) {
        setViewMode(status.default_view_mode === 'table' ? 'table' : 'card')
      }
    } catch (err) {
      setBootError(err instanceof Error ? err.message : '无法连接主控服务')
    }
  }, [])

  useEffect(() => {
    void loadBootstrap()
  }, [loadBootstrap])

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setBoot((prev) => {
        if (!prev || !prev.authenticated) return prev
        toast.error(t('登录会话已过期，请重新登录'))
        return { ...prev, authenticated: false, username: undefined }
      })
      setRoute((cur) => {
        if (cur.page === 'admin') {
          const next: AppRoute = { page: 'dashboard' }
          pushRoute(next, true)
          return next
        }
        return cur
      })
    })
    return () => setUnauthorizedHandler(null)
  }, [t])

  const canWatchNodes = Boolean(boot?.initialized && (boot.public_view || boot.authenticated))

  const refreshNodes = useCallback(async () => {
    if (!canWatchNodes) return
    try {
      const res = await api.listNodes()
      setNodes(res.nodes ?? [])
    } catch {
      // Handled by SSE retry
    }
  }, [canWatchNodes])

  useEffect(() => {
    if (!canWatchNodes) return
    let cancelled = false
    const loadIncidents = async () => {
      try {
        const res = await api.listIncidents()
        if (!cancelled) setIncidents(res.incidents ?? [])
      } catch {
        // non-fatal
      }
    }
    void loadIncidents()
    const timer = window.setInterval(() => void loadIncidents(), 30000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [canWatchNodes])

  useEffect(() => {
    if (!canWatchNodes) return
    let es: EventSource | null = null
    let closed = false
    let lastEventAt = Date.now()
    let retryTimer: number | null = null
    let retryDelay = 1500

    const clearRetry = () => {
      if (retryTimer !== null) {
        window.clearTimeout(retryTimer)
        retryTimer = null
      }
    }

    const scheduleReconnect = () => {
      if (closed || retryTimer !== null) return
      if (document.visibilityState === 'hidden') return
      const delay = retryDelay
      retryDelay = Math.min(15000, Math.round(retryDelay * 1.8))
      retryTimer = window.setTimeout(() => {
        retryTimer = null
        if (!closed && document.visibilityState !== 'hidden') {
          connect()
        }
      }, delay)
    }

    const connect = () => {
      if (closed) return
      clearRetry()
      if (es) {
        es.close()
        es = null
      }
      lastEventAt = Date.now()
      const next = new EventSource('/api/stream')
      es = next

      next.addEventListener('nodes', (e) => {
        if (closed || es !== next) return
        lastEventAt = Date.now()
        retryDelay = 1500
        try {
          const parsed = JSON.parse((e as MessageEvent).data) as { nodes: NodeOverview[] }
          setNodes(parsed.nodes ?? [])
          setLiveConnected(true)
        } catch {
          // Ignore malformed frame
        }
      })

      next.onerror = () => {
        if (closed || es !== next) return
        setLiveConnected(false)
        // Mobile browsers frequently freeze/kill SSE sockets on backgrounding and
        // leave EventSource stuck in CLOSED or half-open state; manage reconnect explicitly.
        next.close()
        es = null
        scheduleReconnect()
      }
    }

    const resumeIfNeeded = () => {
      if (closed || document.visibilityState === 'hidden') return
      void refreshNodes()
      const stale = Date.now() - lastEventAt > 6000
      if (!es || es.readyState !== EventSource.OPEN || stale) {
        retryDelay = 1500
        connect()
      }
    }

    const onVisibilityChange = () => {
      if (document.visibilityState === 'hidden') {
        clearRetry()
      } else {
        resumeIfNeeded()
      }
    }

    const onPageShow = () => resumeIfNeeded()
    const onOnline = () => resumeIfNeeded()

    // Watchdog: server pushes every 2s, so >10s silence while visible indicates a zombie TCP socket.
    const watchdog = window.setInterval(() => {
      if (closed || document.visibilityState === 'hidden') return
      if (!es || es.readyState !== EventSource.OPEN || Date.now() - lastEventAt > 10000) {
        setLiveConnected(false)
        void refreshNodes()
        connect()
      }
    }, 4000)

    document.addEventListener('visibilitychange', onVisibilityChange)
    window.addEventListener('pageshow', onPageShow)
    window.addEventListener('online', onOnline)

    void refreshNodes()
    connect()

    return () => {
      closed = true
      clearRetry()
      window.clearInterval(watchdog)
      document.removeEventListener('visibilitychange', onVisibilityChange)
      window.removeEventListener('pageshow', onPageShow)
      window.removeEventListener('online', onOnline)
      es?.close()
      es = null
    }
  }, [canWatchNodes, refreshNodes])

  const groups = useMemo(() => {
    const set = new Set<string>()
    for (const n of nodes) {
      if (n.group_name) set.add(n.group_name)
    }
    return Array.from(set)
  }, [nodes])

  const filteredNodes = useMemo(() => {
    const base =
      activeGroup === 'ALL' ? nodes : nodes.filter((n) => n.group_name === activeGroup)
    if (sortBy === 'default') return base
    const copy = [...base]
    copy.sort((a, b) => {
      if (a.online !== b.online) return a.online ? -1 : 1
      switch (sortBy) {
        case 'cpu':
          return (b.latest?.cpu_percent ?? -1) - (a.latest?.cpu_percent ?? -1)
        case 'mem':
          return (b.latest?.mem_percent ?? -1) - (a.latest?.mem_percent ?? -1)
        case 'net_in':
          return (b.latest?.net_in_speed ?? 0) - (a.latest?.net_in_speed ?? 0)
        case 'net_out':
          return (b.latest?.net_out_speed ?? 0) - (a.latest?.net_out_speed ?? 0)
        case 'traffic':
          return (b.traffic?.used_percent ?? -1) - (a.traffic?.used_percent ?? -1)
        default:
          return 0
      }
    })
    return copy
  }, [nodes, activeGroup, sortBy])

  const summary = useMemo(() => {
    let online = 0
    let cpuSum = 0
    let memSum = 0
    let metricCount = 0
    let totalIn = 0
    let totalOut = 0

    for (const n of nodes) {
      if (n.online) {
        online++
        if (n.latest) {
          cpuSum += n.latest.cpu_percent
          memSum += n.latest.mem_percent
          totalIn += n.latest.net_in_speed
          totalOut += n.latest.net_out_speed
          metricCount++
        }
      }
    }
    return {
      total: nodes.length,
      online,
      avgCpu: metricCount > 0 ? cpuSum / metricCount : 0,
      avgMem: metricCount > 0 ? memSum / metricCount : 0,
      totalIn,
      totalOut,
    }
  }, [nodes])

  const selectedNode = useMemo(
    () => nodes.find((n) => n.id === selectedNodeId) ?? null,
    [nodes, selectedNodeId],
  )

  async function handleLogout() {
    try {
      await api.logout()
    } catch {
      // Even if logout request fails (e.g. session already expired), clear local auth state.
    }
    setBoot((prev) => (prev ? { ...prev, authenticated: false, username: undefined } : prev))
    if (page === 'admin') navigate({ page: 'dashboard' }, true)
    toast(t('已退出管理员登录'))
    void refreshNodes()
  }

  async function fetchAdminNode(nodeId: string): Promise<AdminNode | null> {
    try {
      const res = await api.adminListNodes()
      return (res.nodes ?? []).find((n) => n.id === nodeId) ?? null
    } catch {
      return null
    }
  }

  async function handleQuickEdit(nodeId: string) {
    const target = await fetchAdminNode(nodeId)
    if (target) {
      setQuickEditNode(target)
      setQuickFormOpen(true)
    }
  }

  async function handleQuickDeploy(nodeId: string) {
    const target = await fetchAdminNode(nodeId)
    if (target) {
      setQuickDeployNode(target)
    }
  }

  async function confirmQuickResetCycle() {
    if (!resetConfirmNode) return
    setResettingCycle(true)
    try {
      await api.adminUpdateNode(resetConfirmNode.id, {
        name: resetConfirmNode.name,
        group_name: resetConfirmNode.group_name,
        region: resetConfirmNode.region,
        tags: resetConfirmNode.tags ?? '',
        note: resetConfirmNode.note,
        hide_for_guest: Boolean(resetConfirmNode.hide_for_guest),
        bandwidth_in_mbps: resetConfirmNode.bandwidth_in_mbps ?? 0,
        bandwidth_out_mbps: resetConfirmNode.bandwidth_out_mbps ?? 0,
        sort_order: resetConfirmNode.sort_order,
        traffic_limit_bytes: resetConfirmNode.traffic?.limit_bytes ?? 0,
        traffic_mode: resetConfirmNode.traffic?.mode || 'both',
        traffic_reset_day: resetConfirmNode.traffic?.reset_day ?? 1,
        billing_price: resetConfirmNode.billing?.price ?? 0,
        billing_currency: resetConfirmNode.billing?.currency || 'CNY',
        billing_cycle: resetConfirmNode.billing?.cycle || '',
        billing_auto_renew: Boolean(resetConfirmNode.billing?.auto_renew),
        expires_at: resetConfirmNode.billing?.expires_at ?? 0,
        reset_cycle_usage: true,
      })
      toast.success(`已清零「${resetConfirmNode.name}」本周期流量`)
      setResetConfirmNode(null)
      setQuickFormOpen(false)
      await refreshNodes()
    } finally {
      setResettingCycle(false)
    }
  }

  // Global CommandPalette items
  const commandItems = useMemo<CommandItem[]>(() => {
    const items: CommandItem[] = []
    for (const n of nodes) {
      items.push({
        id: `node-${n.id}`,
        group: t('服务器节点'),
        label: n.name,
        description: `${n.online ? t('在线') : t('离线')}${n.region ? ` · ${n.region}` : ''}${n.group_name ? ` · ${n.group_name}` : ''}`,
        icon: <Server className="w-4 h-4" />,
        keywords: [n.id, n.region, n.group_name],
        onSelect: () => navigate({ page: 'detail', nodeId: n.id }),
      })
    }
    items.push({
      id: 'nav-dashboard',
      group: t('导航'),
      label: t('监控首页'),
      description: t('查看全部服务器实时状态'),
      icon: <LayoutGrid className="w-4 h-4" />,
      onSelect: () => navigate({ page: 'dashboard' }),
    })
    if (boot?.authenticated) {
      items.push(
        {
          id: 'admin-nodes',
          group: t('管理后台'),
          label: t('节点管理'),
          icon: <Server className="w-4 h-4" />,
          onSelect: () =>
            navigate({ page: 'admin', adminTab: 'nodes', settingsSection: 'general' }),
        },
        {
          id: 'admin-probes',
          group: t('管理后台'),
          label: t('网络拨测'),
          icon: <Activity className="w-4 h-4" />,
          onSelect: () =>
            navigate({ page: 'admin', adminTab: 'probes', settingsSection: 'general' }),
        },
        {
          id: 'admin-alerts',
          group: t('管理后台'),
          label: t('告警'),
          icon: <Activity className="w-4 h-4" />,
          onSelect: () =>
            navigate({ page: 'admin', adminTab: 'alerts', settingsSection: 'general' }),
        },
        {
          id: 'admin-incidents',
          group: t('管理后台'),
          label: t('事件公告'),
          icon: <ShieldCheck className="w-4 h-4" />,
          onSelect: () =>
            navigate({ page: 'admin', adminTab: 'incidents', settingsSection: 'general' }),
        },
        {
          id: 'admin-mcp',
          group: t('管理后台'),
          label: t('MCP 接入'),
          icon: <Bot className="w-4 h-4" />,
          onSelect: () =>
            navigate({ page: 'admin', adminTab: 'mcp', settingsSection: 'general' }),
        },
        {
          id: 'admin-settings',
          group: t('管理后台'),
          label: t('系统设置'),
          icon: <Settings className="w-4 h-4" />,
          onSelect: () =>
            navigate({ page: 'admin', adminTab: 'settings', settingsSection: 'general' }),
        },
      )
    }
    items.push({
      id: 'toggle-theme',
      group: t('外观'),
      label: resolvedTheme === 'dark' ? t('切换到浅色模式') : t('切换到深色模式'),
      icon: resolvedTheme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />,
      onSelect: () => setTheme(resolvedTheme === 'dark' ? 'light' : 'dark'),
    })
    return items
  }, [nodes, boot?.authenticated, navigate, resolvedTheme, setTheme, t])

  // Stable settings object: avoids re-creating it on every render, which used
  // to reset unsaved edits in the SettingsPanel. Kept above every early
  // return so the hook order stays consistent between renders.
  const adminSettings = useMemo<SiteSettings | null>(
    () =>
      boot
        ? {
            site_name: boot.site_name,
            site_subtitle: boot.site_subtitle,
            public_url: boot.public_url,
            public_view: boot.public_view,
            default_view_mode: boot.default_view_mode,
            offline_threshold_sec: boot.offline_threshold_sec,
            retention_days: boot.retention_days,
            mcp_enabled: boot.mcp_enabled,
          }
        : null,
    [boot],
  )

  // Loading state
  if (!boot) {
    return (
      <div className="min-h-screen flex items-center justify-center ph-canvas text-sm ph-text-3">
        {bootError ? bootError : t('加载中...')}
      </div>
    )
  }

  // First-run Install Mode
  if (!boot.initialized) {
    return (
      <SetupView
        setupTokenRequired={Boolean(boot.setup_token_required)}
        onCompleted={(status) => {
          setBoot(status)
          document.title = status.site_name || 'Pharos'
        }}
      />
    )
  }

  // Private mode gate
  if (!boot.public_view && !boot.authenticated) {
    return (
      <LoginView
        siteName={boot.site_name}
        fullPage
        onSuccess={() => {
          void loadBootstrap()
        }}
      />
    )
  }

  // Unauthenticated visitor landing directly on /admin/* -> prompt full-page login
  if (page === 'admin' && !boot.authenticated) {
    return (
      <LoginView
        siteName={boot.site_name}
        fullPage
        onSuccess={() => {
          void loadBootstrap()
        }}
      />
    )
  }

  const palette = (
    <CommandPalette
      open={paletteOpen}
      onOpenChange={setPaletteOpen}
      items={commandItems}
      placeholder={t('搜索节点、跳转控制台或切换主题...')}
      emptyText={t('没有匹配的结果')}
    />
  )

  const lazyFallback = (
    <div className="min-h-[40vh] flex items-center justify-center text-xs ph-text-3">
      {t('加载中...')}
    </div>
  )

  // Full-height Classic Left-Sidebar Admin Console
  if (route.page === 'admin' && boot.authenticated) {
    return (
      <>
        <Suspense
          fallback={
            <div className="min-h-screen flex items-center justify-center ph-canvas text-xs ph-text-3">
              {t('加载中...')}
            </div>
          }
        >
          <AdminView
          settings={adminSettings!}
          username={boot.username}
          version={boot.version}
          tab={route.adminTab}
          settingsSection={route.settingsSection}
          onTabChange={(nextTab: AdminTab) =>
            navigate({
              page: 'admin',
              adminTab: nextTab,
              settingsSection: nextTab === 'settings' ? route.settingsSection : 'general',
            })
          }
          onSettingsSectionChange={(nextSec: SettingsSection) =>
            navigate({ page: 'admin', adminTab: 'settings', settingsSection: nextSec }, true)
          }
          onBack={() => navigate({ page: 'dashboard' })}
          onLogout={() => void handleLogout()}
          onSettingsUpdated={(s) => {
            setBoot((prev) => (prev ? { ...prev, ...s } : prev))
            document.title = s.site_name || 'Pharos'
            if (!window.localStorage.getItem('pharos_view_mode') && s.default_view_mode) {
              setViewMode(s.default_view_mode === 'table' ? 'table' : 'card')
            }
          }}
            onUsernameUpdated={(nextUser) => {
              setBoot((prev) => (prev ? { ...prev, username: nextUser } : prev))
            }}
            onNodesChanged={() => void refreshNodes()}
          />
        </Suspense>
        {palette}
      </>
    )
  }

  // Public Monitoring Shell
  return (
    <div className="min-h-screen ph-canvas flex flex-col">
      <header className="sticky top-0 z-30 ph-surface border-b ph-border pt-[env(safe-area-inset-top)]">
        <div className="max-w-6xl mx-auto px-3 sm:px-6 h-13 sm:h-14 flex items-center justify-between gap-2 sm:gap-4">
          <div className="flex items-center gap-2 sm:gap-3 min-w-0">
            <button
              type="button"
              onClick={() => navigate({ page: 'dashboard' })}
              className="flex items-center gap-2 sm:gap-2.5 text-left cursor-pointer min-w-0"
            >
              <Logo className="w-7 h-7 rounded-[var(--ok-r-1)] shrink-0" />
              <span className="font-medium text-sm tracking-tight ph-text truncate">
                {boot.site_name}
              </span>
            </button>
            <span
              className="sm:hidden relative inline-flex h-2 w-2 shrink-0"
              title={liveConnected ? t('实时同步') : t('连接中')}
              aria-label={liveConnected ? t('实时同步') : t('连接中')}
            >
              {liveConnected && (
                <span
                  className="animate-ping absolute inline-flex h-full w-full rounded-full opacity-60"
                  style={{ backgroundColor: 'var(--ok-success)' }}
                />
              )}
              <span
                className="relative inline-flex rounded-full h-2 w-2"
                style={{
                  backgroundColor: liveConnected ? 'var(--ok-success)' : 'var(--ok-text-3)',
                }}
              />
            </span>
            <div className="hidden sm:inline-flex shrink-0">
              <Badge tone={liveConnected ? 'success' : 'neutral'} dot ping={liveConnected}>
                {liveConnected ? t('实时同步') : t('连接中')}
              </Badge>
            </div>
          </div>

          <div className="flex items-center gap-0.5 sm:gap-1.5 shrink-0">
            <div className="md:hidden">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                iconOnly
                onClick={() => setPaletteOpen(true)}
                title={t('搜索')}
                aria-label={t('搜索')}
              >
                <Search className="w-4 h-4" />
              </Button>
            </div>
            <button
              type="button"
              onClick={() => setPaletteOpen(true)}
              className="hidden md:inline-flex items-center gap-2 h-8 px-2.5 rounded-full bg-[var(--ok-fill)] hover:bg-[var(--ok-fill-hover)] text-xs ph-text-2 transition-colors cursor-pointer"
              title={`${t('搜索')} (Ctrl+K)`}
            >
              <Search className="w-3.5 h-3.5 ph-text-3" />
              <span>{t('搜索')}</span>
              <Kbd>Ctrl K</Kbd>
            </button>

            <LangToggle />
            <ThemeToggle />

            <a
              href={GITHUB_URL}
              target="_blank"
              rel="noopener noreferrer"
              title="GitHub 仓库"
              aria-label="GitHub 仓库"
              className="hidden sm:inline-flex items-center justify-center h-8 w-8 rounded-[var(--ok-r-1)] ph-text-2 hover:bg-[var(--ok-hover)] hover:text-[var(--ok-text)] transition-colors"
            >
              <GithubIcon className="w-4 h-4" />
            </a>

            {boot.authenticated ? (
              <>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    navigate({ page: 'admin', adminTab: 'nodes', settingsSection: 'general' })
                  }
                >
                  <LayoutDashboard className="w-3.5 h-3.5" />
                  {t('控制台')}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  iconOnly
                  onClick={() => void handleLogout()}
                  title={`${t('退出登录')} (${boot.username})`}
                  aria-label={`${t('退出登录')} (${boot.username})`}
                >
                  <LogOut className="w-3.5 h-3.5" />
                </Button>
              </>
            ) : (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setShowLoginModal(true)}
              >
                <LogIn className="w-3.5 h-3.5" />
                {t('登录')}
              </Button>
            )}
          </div>
        </div>
      </header>

      <main className="flex-1 max-w-6xl w-full mx-auto px-3.5 sm:px-6 py-4 sm:py-7">
        {page === 'detail' && selectedNode ? (
          <Suspense fallback={lazyFallback}>
            <NodeDetailView
              node={selectedNode}
              isAdmin={boot.authenticated}
              onBack={() => navigate({ page: 'dashboard' })}
              onQuickEdit={(id) => void handleQuickEdit(id)}
              onQuickDeploy={(id) => void handleQuickDeploy(id)}
            />
          </Suspense>
        ) : (
          <div className="space-y-4 sm:space-y-6">
            {boot.site_subtitle && (
              <div className="ph-card px-4 py-2.5 text-xs ph-text-2 flex items-center gap-2.5">
                <span
                  className="w-1.5 h-1.5 rounded-full shrink-0"
                  style={{ backgroundColor: 'var(--ok-accent)' }}
                />
                <span>{boot.site_subtitle}</span>
              </div>
            )}

            {incidents.map((inc) => (
              <div key={inc.id} className="ph-card px-4 py-3 text-xs flex items-start gap-2.5">
                <span
                  className="w-1.5 h-1.5 rounded-full shrink-0 mt-1.5"
                  style={{
                    backgroundColor:
                      inc.kind === 'maintenance'
                        ? 'var(--ok-warning)'
                        : inc.level === 'critical'
                          ? 'var(--ok-danger)'
                          : 'var(--ok-accent)',
                  }}
                />
                <div className="min-w-0">
                  <div className="font-medium ph-text">
                    {inc.kind === 'maintenance' ? `${t('维护')} · ` : ''}
                    {inc.title}
                  </div>
                  {inc.message && <div className="ph-text-2 mt-0.5 whitespace-pre-wrap break-words">{inc.message}</div>}
                </div>
              </div>
            ))}

            {/* Summary KPI Strip */}
            <div className="grid grid-cols-2 lg:grid-cols-4 gap-2.5 sm:gap-3.5">
              <div className="ph-card p-3.5 sm:p-4 min-w-0">
                <div className="text-[11px] sm:text-xs ph-text-3 truncate">{t('在线节点')}</div>
                <div className="text-base sm:text-xl font-medium ph-text tabular mt-1 whitespace-nowrap">
                  {summary.online}
                  <span className="text-xs sm:text-sm font-normal ph-text-3"> / {summary.total}</span>
                </div>
              </div>

              <div className="ph-card p-3.5 sm:p-4 min-w-0">
                <div className="text-[11px] sm:text-xs ph-text-3 truncate">{t('平均 CPU / 内存')}</div>
                <div className="text-base sm:text-xl font-medium ph-text tabular mt-1 whitespace-nowrap truncate">
                  {summary.avgCpu.toFixed(1)}%
                  <span className="text-xs sm:text-sm font-normal ph-text-3">
                    {' '}
                    · {summary.avgMem.toFixed(1)}%
                  </span>
                </div>
              </div>

              <div className="ph-card p-3.5 sm:p-4 min-w-0">
                <div className="text-[11px] sm:text-xs ph-text-3 truncate">{t('总实时下行')}</div>
                <div className="text-base sm:text-xl font-medium ph-text tabular mt-1 flex items-center gap-1 sm:gap-1.5 whitespace-nowrap">
                  <ArrowDown className="w-3.5 h-3.5 sm:w-4 sm:h-4 text-[var(--ok-success)] shrink-0" />
                  <span className="truncate">{formatSpeed(summary.totalIn)}</span>
                </div>
              </div>

              <div className="ph-card p-3.5 sm:p-4 min-w-0">
                <div className="text-[11px] sm:text-xs ph-text-3 truncate">{t('总实时上行')}</div>
                <div className="text-base sm:text-xl font-medium ph-text tabular mt-1 flex items-center gap-1 sm:gap-1.5 whitespace-nowrap">
                  <ArrowUp className="w-3.5 h-3.5 sm:w-4 sm:h-4 text-[var(--ok-accent)] shrink-0" />
                  <span className="truncate">{formatSpeed(summary.totalOut)}</span>
                </div>
              </div>
            </div>

            {/* Toolbar: group filter + sort + card/table switch + add node */}
            <div className="flex flex-col sm:flex-row sm:flex-wrap sm:items-center sm:justify-between gap-2.5 sm:gap-3">
              {groups.length > 0 && (
                <div className="flex items-center gap-1.5 overflow-x-auto sm:flex-wrap pb-0.5 sm:pb-0 -mx-0.5 px-0.5">
                  <Chip
                    selected={activeGroup === 'ALL'}
                    onClick={() => setActiveGroup('ALL')}
                  >
                    {t('全部')} ({nodes.length})
                  </Chip>
                  {groups.map((g) => (
                    <Chip
                      key={g}
                      selected={activeGroup === g}
                      onClick={() => setActiveGroup(g)}
                    >
                      {g}
                    </Chip>
                  ))}
                </div>
              )}

              <div className="flex items-center justify-between sm:justify-end gap-2 w-full sm:w-auto sm:ml-auto">
                {nodes.length > 0 && (
                  <div className="flex items-center gap-2 min-w-0">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setCompareOpen(true)}
                      title={t('节点对比')}
                      aria-label={t('节点对比')}
                    >
                      <GitCompare className="w-3.5 h-3.5" />
                      <span className="hidden sm:inline">{t('节点对比')}</span>
                    </Button>
                    <Select
                      size="sm"
                      value={sortBy}
                      onChange={(v) => setSortBy(v as SortKey)}
                      options={SORT_OPTIONS.map((o) =>
                        'label' in o ? { ...o, label: t(String(o.label)) } : o,
                      )}
                      aria-label={t('排序方式')}
                    />
                  </div>
                )}

                <div className="flex items-center gap-2 shrink-0">
                  {nodes.length > 0 && (
                    <Segmented
                      size="sm"
                      value={viewMode}
                      onChange={(v) => changeViewMode(v)}
                      options={[
                        {
                          value: 'card',
                          label: <LayoutGrid className="w-3.5 h-3.5" />,
                          'aria-label': t('卡片视图'),
                        },
                        {
                          value: 'table',
                          label: <List className="w-3.5 h-3.5" />,
                          'aria-label': t('紧凑表格'),
                        },
                      ]}
                    />
                  )}

                  {boot.authenticated && (
                    <Button
                      type="button"
                      variant="primary"
                      size="sm"
                      title={t('添加节点')}
                      aria-label={t('添加节点')}
                      onClick={() => {
                        setQuickEditNode(null)
                        setQuickFormOpen(true)
                      }}
                    >
                      <Plus className="w-3.5 h-3.5" />
                      <span className="hidden sm:inline">{t('添加节点')}</span>
                    </Button>
                  )}
                </div>
              </div>
            </div>

            {/* Nodes: Empty / Table / Card */}
            {filteredNodes.length === 0 ? (
              <div className="ph-card py-12 px-6">
                <EmptyState
                  icon={<Server className="w-5 h-5" />}
                  title={t('还没有接入任何服务器节点')}
                  description={t('添加节点后复制一键命令在目标服务器上执行即可实时上报')}
                  actions={
                    boot.authenticated ? (
                      <Button
                        type="button"
                        variant="primary"
                        size="sm"
                        onClick={() => {
                          setQuickEditNode(null)
                          setQuickFormOpen(true)
                        }}
                      >
                        <Plus className="w-3.5 h-3.5" />
                        {t('添加第一个节点')}
                      </Button>
                    ) : undefined
                  }
                />
              </div>
            ) : viewMode === 'table' ? (
              <div className="ph-card overflow-hidden">
                <div className="overflow-x-auto">
                  <table className="w-full min-w-[680px] text-left text-xs ph-table">
                    <thead>
                      <tr>
                        <th className="py-3 px-4">{t('节点')}</th>
                        <th className="py-3 px-3">CPU</th>
                        <th className="py-3 px-3">{t('内存')}</th>
                        <th className="py-3 px-3">{t('磁盘')}</th>
                        <th className="py-3 px-3">{t('月流量')}</th>
                        <th className="py-3 px-3">{t('实时网速')}</th>
                        <th className="py-3 px-3">{t('负载 / 在线')}</th>
                        {boot.authenticated && <th className="py-3 px-4 text-right">{t('快捷')}</th>}
                      </tr>
                    </thead>
                    <tbody>
                      {filteredNodes.map((n) => {
                        const m = n.latest
                        const hi = n.host_info
                        return (
                          <tr
                            key={n.id}
                            onClick={() => navigate({ page: 'detail', nodeId: n.id })}
                            className="ph-row-hover transition-colors cursor-pointer"
                          >
                            <td className="py-3 px-4">
                              <div className="flex items-center gap-2">
                                <span
                                  className="w-2 h-2 rounded-full shrink-0"
                                  style={{
                                    backgroundColor: n.online
                                      ? 'var(--ok-success)'
                                      : 'var(--ok-text-3)',
                                  }}
                                />
                                <RegionBadge code={n.region} />
                                <span className="font-medium ph-text">{n.name}</span>
                                {n.hide_for_guest && (
                                  <span
                                    title={t('对游客隐藏')}
                                    className="inline-flex items-center ph-text-3"
                                  >
                                    <EyeOff className="w-3 h-3" />
                                  </span>
                                )}
                              </div>
                              <div className="text-[11px] ph-text-3 pl-4 mt-0.5">
                                {hi
                                  ? `${hi.platform || hi.os} · ${hi.cpu_cores}C / ${formatBytes(hi.mem_total)}`
                                  : t('等待上报')}
                              </div>
                              {(() => {
                                const tagList = splitTags(n.tags)
                                const expDays = expiryDaysLeft(n.billing?.expires_at)
                                const hasPrice = (n.billing?.price ?? 0) > 0
                                const hasBw = (n.bandwidth_in_mbps ?? 0) > 0 || (n.bandwidth_out_mbps ?? 0) > 0
                                if (!hasBw && tagList.length === 0 && expDays === null && !hasPrice) return null
                                return (
                                  <div className="pl-4 mt-1 flex flex-wrap items-center gap-1">
                                    <BandwidthBadge
                                      inMbps={n.bandwidth_in_mbps}
                                      outMbps={n.bandwidth_out_mbps}
                                    />
                                    {tagList.map((tag) => (
                                      <span
                                        key={tag}
                                        className="px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 leading-none"
                                      >
                                        {tag}
                                      </span>
                                    ))}
                                    {hasPrice && n.billing && (
                                      <span className="px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 tabular leading-none">
                                        {currencySymbol(n.billing.currency)}
                                        {n.billing.price}
                                        {n.billing.cycle ? `/${t(billingCycleLabel(n.billing.cycle))}` : ''}
                                      </span>
                                    )}
                                    {expDays !== null && (
                                      <span
                                        title={`${formatFullDate(n.billing?.expires_at)}${n.billing?.auto_renew ? ` · ${t('自动续费')}` : ''}`}
                                        className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] tabular leading-none"
                                        style={{
                                          color:
                                            expDays <= 0
                                              ? 'var(--ok-danger-text)'
                                              : expDays <= 7
                                                ? 'var(--ok-warning-text)'
                                                : 'var(--ok-text-2)',
                                        }}
                                      >
                                        {n.billing?.auto_renew && <RefreshCw className="w-2.5 h-2.5" />}
                                        <span>{expDays <= 0 ? t('已到期') : tf('剩余 {0} 天', expDays)}</span>
                                      </span>
                                    )}
                                  </div>
                                )
                              })()}
                            </td>
                            <td className="py-3 px-3 tabular">
                              <div className="font-medium ph-text mb-1">
                                {n.online || m ? formatPercent(m?.cpu_percent) : '-'}
                              </div>
                              <div className="w-16">
                                <Progress
                                  size="sm"
                                  value={n.online ? Math.min(100, m?.cpu_percent ?? 0) : 0}
                                  tone={metricTone(m?.cpu_percent ?? 0)}
                                  noDoneState
                                  label="CPU"
                                />
                              </div>
                            </td>
                            <td className="py-3 px-3 tabular">
                              <div className="font-medium ph-text mb-1">
                                {n.online || m ? formatPercent(m?.mem_percent) : '-'}
                              </div>
                              <div className="w-16">
                                <Progress
                                  size="sm"
                                  value={n.online ? Math.min(100, m?.mem_percent ?? 0) : 0}
                                  tone={metricTone(m?.mem_percent ?? 0)}
                                  noDoneState
                                  label="内存"
                                />
                              </div>
                            </td>
                            <td className="py-3 px-3 tabular">
                              <div className="font-medium ph-text mb-1">
                                {n.online || m ? formatPercent(m?.disk_percent) : '-'}
                              </div>
                              <div className="w-16">
                                <Progress
                                  size="sm"
                                  value={n.online ? Math.min(100, m?.disk_percent ?? 0) : 0}
                                  tone={metricTone(m?.disk_percent ?? 0)}
                                  noDoneState
                                  label="磁盘"
                                />
                              </div>
                            </td>
                            <td className="py-3 px-3 tabular">
                              {n.traffic && n.traffic.limit_bytes > 0 ? (
                                <div className="min-w-28 space-y-1">
                                  <div className="ph-text">
                                    {formatBytes(n.traffic.used_total)} /{' '}
                                    {formatBytes(n.traffic.limit_bytes)}
                                  </div>
                                  <Progress
                                    size="sm"
                                    value={Math.min(100, n.traffic.used_percent)}
                                    tone={metricTone(n.traffic.used_percent)}
                                    noDoneState
                                    label="月流量"
                                  />
                                </div>
                              ) : (
                                <span className="ph-text-2">
                                  {formatBytes(n.traffic?.used_total)} / {t('不限')}
                                </span>
                              )}
                            </td>
                            <td className="py-3 px-3 tabular ph-text-2 whitespace-nowrap">
                              <div>↓ {formatSpeed(m?.net_in_speed)}</div>
                              <div className="ph-text-3">↑ {formatSpeed(m?.net_out_speed)}</div>
                            </td>
                            <td className="py-3 px-3 tabular ph-text-2 whitespace-nowrap">
                              <div>Load {m ? m.load1.toFixed(2) : '-'}</div>
                              <div className="ph-text-3">
                                {n.online ? formatUptime(m?.uptime) : t('离线')}
                              </div>
                            </td>
                            {boot.authenticated && (
                              <td
                                className="py-3 px-4 text-right"
                                onClick={(e) => e.stopPropagation()}
                              >
                                <div className="inline-flex items-center gap-1">
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    iconOnly
                                    title={t('接入命令')}
                                    aria-label={t('接入命令')}
                                    onClick={() => void handleQuickDeploy(n.id)}
                                  >
                                    <Terminal className="w-3.5 h-3.5" />
                                  </Button>
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    iconOnly
                                    title={t('编辑节点')}
                                    aria-label={t('编辑节点')}
                                    onClick={() => void handleQuickEdit(n.id)}
                                  >
                                    <Pencil className="w-3.5 h-3.5" />
                                  </Button>
                                </div>
                              </td>
                            )}
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              </div>
            ) : (
              <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3 sm:gap-4">
                {filteredNodes.map((n) => {
                  const m = n.latest
                  const hi = n.host_info
                  return (
                    <div
                      key={n.id}
                      role="button"
                      tabIndex={0}
                      onClick={() => navigate({ page: 'detail', nodeId: n.id })}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          navigate({ page: 'detail', nodeId: n.id })
                        }
                      }}
                      className="text-left ph-card-interactive p-4 sm:p-5 space-y-3.5 sm:space-y-4 cursor-pointer group"
                    >
                      {/* Card header */}
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex-1 min-w-0">
                          <div className="flex items-center gap-2">
                            <span
                              className="w-2 h-2 rounded-full shrink-0"
                              style={{
                                backgroundColor: n.online
                                  ? 'var(--ok-success)'
                                  : 'var(--ok-text-3)',
                              }}
                            />
                            <span className="font-medium text-sm ph-text truncate">{n.name}</span>
                            {n.hide_for_guest && (
                              <span
                                title={t('对游客隐藏')}
                                className="inline-flex items-center ph-text-3 shrink-0"
                              >
                                <EyeOff className="w-3 h-3" />
                              </span>
                            )}
                          </div>
                          <div className="text-[11px] ph-text-3 mt-1 truncate">
                            {hi
                              ? `${hi.platform || hi.os} · ${hi.cpu_cores}C / ${formatBytes(hi.mem_total)}`
                              : t('等待首次上报')}
                          </div>
                        </div>

                        <div className="flex items-center gap-1.5 shrink-0">
                          {boot.authenticated && (
                            <div
                              className="flex items-center gap-0.5 opacity-100 sm:opacity-0 sm:group-hover:opacity-100 transition-opacity"
                              onClick={(e) => e.stopPropagation()}
                            >
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                iconOnly
                                title={t('接入命令')}
                                aria-label={t('接入命令')}
                                onClick={() => void handleQuickDeploy(n.id)}
                              >
                                <Terminal className="w-3.5 h-3.5" />
                              </Button>
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                iconOnly
                                title={t('编辑节点与流量配额')}
                                aria-label={t('编辑节点与流量配额')}
                                onClick={() => void handleQuickEdit(n.id)}
                              >
                                <Pencil className="w-3.5 h-3.5" />
                              </Button>
                            </div>
                          )}
                          <RegionBadge code={n.region} />
                          <span className="text-[11px] ph-text-3 tabular">
                            {n.online ? formatUptime(m?.uptime) : t('离线')}
                          </span>
                        </div>
                      </div>

                      {/* Public tags & billing pills */}
                      {(() => {
                        const tagList = splitTags(n.tags)
                        const expDays = expiryDaysLeft(n.billing?.expires_at)
                        const hasPrice = (n.billing?.price ?? 0) > 0
                        const hasBw = (n.bandwidth_in_mbps ?? 0) > 0 || (n.bandwidth_out_mbps ?? 0) > 0
                        if (!hasBw && tagList.length === 0 && expDays === null && !hasPrice) return null
                        return (
                          <div className="flex flex-wrap items-center gap-1.5 -mt-1">
                            <BandwidthBadge
                              inMbps={n.bandwidth_in_mbps}
                              outMbps={n.bandwidth_out_mbps}
                            />
                            {tagList.map((tag) => (
                              <span
                                key={tag}
                                className="px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 leading-tight"
                              >
                                {tag}
                              </span>
                            ))}
                            {hasPrice && n.billing && (
                              <span className="px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 tabular leading-tight">
                                {currencySymbol(n.billing.currency)}
                                {n.billing.price}
                                {n.billing.cycle ? `/${t(billingCycleLabel(n.billing.cycle))}` : ''}
                              </span>
                            )}
                            {expDays !== null && (
                              <span
                                title={`${formatFullDate(n.billing?.expires_at)}${n.billing?.auto_renew ? ` · ${t('自动续费')}` : ''}`}
                                className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] tabular leading-tight"
                                style={{
                                  color:
                                    expDays <= 0
                                      ? 'var(--ok-danger-text)'
                                      : expDays <= 7
                                        ? 'var(--ok-warning-text)'
                                        : 'var(--ok-text-2)',
                                }}
                              >
                                {n.billing?.auto_renew && <RefreshCw className="w-2.5 h-2.5" />}
                                <span>{expDays <= 0 ? t('已到期') : tf('剩余 {0} 天', expDays)}</span>
                              </span>
                            )}
                          </div>
                        )
                      })()}

                      {/* Metric bars */}
                      <div className="space-y-2.5">
                        {[
                          { label: t('CPU'), val: m?.cpu_percent ?? 0 },
                          { label: t('内存'), val: m?.mem_percent ?? 0 },
                          { label: t('磁盘'), val: m?.disk_percent ?? 0 },
                        ].map((item) => (
                          <div key={item.label} className="space-y-1.5">
                            <div className="flex items-center justify-between text-xs">
                              <span className="ph-text-2">{item.label}</span>
                              <span className="ph-text font-medium tabular">
                                {n.online || m ? formatPercent(item.val) : '-'}
                              </span>
                            </div>
                            <Progress
                              size="sm"
                              value={n.online ? Math.min(100, Math.max(0, item.val)) : 0}
                              tone={metricTone(item.val)}
                              noDoneState
                              label={item.label}
                            />
                          </div>
                        ))}

                        {n.traffic && n.traffic.limit_bytes > 0 ? (
                          <div className="space-y-1.5 pt-0.5">
                            <div className="flex items-center justify-between text-xs gap-2">
                              <span className="ph-text-2 inline-flex items-center gap-1">
                                {n.traffic.reset_day === 0 ? t('累计流量') : t('月流量')}
                                <span className="text-[10px] ph-text-3">
                                  ({trafficModeShort(n.traffic.mode)})
                                </span>
                              </span>
                              <span className="ph-text font-medium tabular truncate">
                                {formatBytes(n.traffic.used_total)} /{' '}
                                {formatBytes(n.traffic.limit_bytes)}
                                <span className="ph-text-3 font-normal ml-1">
                                  {n.traffic.used_percent.toFixed(1)}%
                                </span>
                              </span>
                            </div>
                            <Progress
                              size="sm"
                              value={Math.min(100, Math.max(0, n.traffic.used_percent))}
                              tone={metricTone(n.traffic.used_percent)}
                              noDoneState
                              label="月流量"
                            />
                            <div className="flex items-center justify-between text-[11px] ph-text-3 tabular">
                              <span>{t('剩余')} {formatBytes(n.traffic.remaining_bytes)}</span>
                              <span>
                                {n.traffic.reset_day === 0
                                  ? t('不清零')
                                  : tf('{0} 天后重置', daysUntil(n.traffic.next_reset_at))}
                              </span>
                            </div>
                          </div>
                        ) : (
                          <div className="flex items-center justify-between text-xs pt-0.5 ph-text-2">
                            <span>{n.traffic?.reset_day === 0 ? t('累计流量') : t('周期流量')}</span>
                            <span className="tabular ph-text">
                              {formatBytes(n.traffic?.used_total)}
                              <span className="ph-text-3 ml-1">/ {t('不限')}</span>
                            </span>
                          </div>
                        )}
                      </div>

                      {/* Footer: speed & load */}
                      <div className="pt-2.5 border-t ph-border flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs ph-text-2 tabular">
                        <div className="flex items-center gap-2.5 sm:gap-3 whitespace-nowrap">
                          <span>↓ {formatSpeed(m?.net_in_speed)}</span>
                          <span>↑ {formatSpeed(m?.net_out_speed)}</span>
                        </div>
                        <span className="whitespace-nowrap">Load {m ? m.load1.toFixed(2) : '-'}</span>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}
      </main>

      <footer className="max-w-6xl w-full mx-auto px-4 sm:px-6 pt-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))] text-xs ph-text-3 flex flex-wrap items-center justify-between gap-2">
        <span>Pharos v{boot.version}</span>
        <a
          href={GITHUB_URL}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex items-center gap-1.5 ph-text-3 hover:text-[var(--ok-text)] transition-colors"
        >
          <GithubIcon className="w-3.5 h-3.5" />
          <span>xiaoxura/pharos</span>
        </a>
      </footer>

      {/* Shared in-place modals */}
      {compareOpen && (
        <Suspense fallback={null}>
          <CompareModal open={compareOpen} nodes={nodes} onClose={() => setCompareOpen(false)} />
        </Suspense>
      )}

      <NodeFormModal
        open={quickFormOpen}
        node={quickEditNode}
        onClose={() => setQuickFormOpen(false)}
        onRequestResetCycle={(n) => setResetConfirmNode(n)}
        onSaved={(saved, isNew) => {
          setQuickFormOpen(false)
          if (isNew) setQuickDeployNode(saved)
          void refreshNodes()
        }}
      />

      <DeployModal
        node={quickDeployNode}
        publicUrl={boot.public_url}
        onClose={() => setQuickDeployNode(null)}
      />

      <ConfirmModal
        open={Boolean(resetConfirmNode)}
        title={t('清零本周期流量')}
        description={
          resetConfirmNode
            ? tf('确定将「{0}」当前计费周期的已用流量和校准偏移归零吗？后续将从当前网卡读数重新累计。', resetConfirmNode.name)
            : ''
        }
        confirmText={t('确认清零')}
        danger
        loading={resettingCycle}
        onConfirm={() => void confirmQuickResetCycle()}
        onClose={() => {
          if (!resettingCycle) setResetConfirmNode(null)
        }}
      />

      {showLoginModal && (
        <LoginView
          siteName={boot.site_name}
          onClose={() => setShowLoginModal(false)}
          onSuccess={() => {
            setShowLoginModal(false)
            void loadBootstrap()
          }}
        />
      )}

      {palette}
    </div>
  )
}
