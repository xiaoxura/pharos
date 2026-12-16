import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  LayoutDashboard,
  LogIn,
  LogOut,
  Pencil,
  Plus,
  Terminal,
} from 'lucide-react'
import { api } from './api'
import { AdminView } from './components/AdminView'
import { DeployModal } from './components/DeployModal'
import { LoginView } from './components/LoginView'
import { Logo } from './components/Logo'
import { ConfirmModal } from './components/Modal'
import { NodeDetailView } from './components/NodeDetailView'
import { NodeFormModal } from './components/NodeFormModal'
import { SetupView } from './components/SetupView'
import type { AdminNode, BootstrapStatus, NodeOverview } from './types'
import {
  barTone,
  daysUntil,
  formatBytes,
  formatPercent,
  formatSpeed,
  formatUptime,
  trafficModeShort,
} from './utils/format'

type Page = 'dashboard' | 'detail' | 'admin'

export function App() {
  const [boot, setBoot] = useState<BootstrapStatus | null>(null)
  const [bootError, setBootError] = useState('')
  const [nodes, setNodes] = useState<NodeOverview[]>([])
  const [liveConnected, setLiveConnected] = useState(false)

  const [page, setPage] = useState<Page>('dashboard')
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)
  const [activeGroup, setActiveGroup] = useState<string>('ALL')
  const [showLoginModal, setShowLoginModal] = useState(false)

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
    } catch (err) {
      setBootError(err instanceof Error ? err.message : '无法连接主控服务')
    }
  }, [])

  useEffect(() => {
    void loadBootstrap()
  }, [loadBootstrap])

  const canView = Boolean(boot?.initialized && (boot.public_view || boot.authenticated))

  const refreshNodes = useCallback(async () => {
    if (!canView) return
    try {
      const res = await api.listNodes()
      setNodes(res.nodes ?? [])
    } catch {
      // Ignore transient errors
    }
  }, [canView])

  // Subscribe to SSE live updates
  useEffect(() => {
    if (!canView) return
    void refreshNodes()

    const es = new EventSource('/api/stream')
    es.addEventListener('nodes', (evt) => {
      try {
        const parsed = JSON.parse((evt as MessageEvent).data) as {
          nodes: NodeOverview[]
        }
        setNodes(parsed.nodes ?? [])
        setLiveConnected(true)
      } catch {
        // Ignore malformed frame
      }
    })
    es.onerror = () => {
      setLiveConnected(false)
    }

    return () => {
      es.close()
      setLiveConnected(false)
    }
  }, [canView, refreshNodes])

  const groups = useMemo(() => {
    const set = new Set<string>()
    for (const n of nodes) {
      if (n.group_name) set.add(n.group_name)
    }
    return Array.from(set)
  }, [nodes])

  const filteredNodes = useMemo(() => {
    if (activeGroup === 'ALL') return nodes
    return nodes.filter((n) => n.group_name === activeGroup)
  }, [nodes, activeGroup])

  const summary = useMemo(() => {
    const onlineNodes = nodes.filter((n) => n.online)
    const totalIn = onlineNodes.reduce((s, n) => s + (n.latest?.net_in_speed ?? 0), 0)
    const totalOut = onlineNodes.reduce((s, n) => s + (n.latest?.net_out_speed ?? 0), 0)
    const avgCpu =
      onlineNodes.length > 0
        ? onlineNodes.reduce((s, n) => s + (n.latest?.cpu_percent ?? 0), 0) / onlineNodes.length
        : 0
    const avgMem =
      onlineNodes.length > 0
        ? onlineNodes.reduce((s, n) => s + (n.latest?.mem_percent ?? 0), 0) / onlineNodes.length
        : 0
    return {
      total: nodes.length,
      online: onlineNodes.length,
      totalIn,
      totalOut,
      avgCpu,
      avgMem,
    }
  }, [nodes])

  const selectedNode = useMemo(
    () => nodes.find((n) => n.id === selectedNodeId) ?? null,
    [nodes, selectedNodeId],
  )

  async function handleLogout() {
    await api.logout()
    setBoot((prev) => (prev ? { ...prev, authenticated: false, username: undefined } : prev))
    if (page === 'admin') setPage('dashboard')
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
        note: resetConfirmNode.note,
        sort_order: resetConfirmNode.sort_order,
        traffic_limit_bytes: resetConfirmNode.traffic?.limit_bytes ?? 0,
        traffic_mode: resetConfirmNode.traffic?.mode || 'both',
        traffic_reset_day: resetConfirmNode.traffic?.reset_day || 1,
        reset_cycle_usage: true,
      })
      setResetConfirmNode(null)
      setQuickFormOpen(false)
      await refreshNodes()
    } finally {
      setResettingCycle(false)
    }
  }

  // Loading state
  if (!boot) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-zinc-50 text-sm text-zinc-500">
        {bootError ? bootError : '加载中...'}
      </div>
    )
  }

  // First-run Install Mode
  if (!boot.initialized) {
    return (
      <SetupView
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
        onSuccess={(username) =>
          setBoot((prev) => (prev ? { ...prev, authenticated: true, username } : prev))
        }
      />
    )
  }

  // Full-height Classic Left-Sidebar Admin Console (no double topbar!)
  if (page === 'admin' && boot.authenticated) {
    return (
      <AdminView
        settings={{
          site_name: boot.site_name,
          public_view: boot.public_view,
          retention_days: boot.retention_days,
        }}
        username={boot.username}
        version={boot.version}
        onBack={() => setPage('dashboard')}
        onLogout={() => void handleLogout()}
        onSettingsUpdated={(s) => {
          setBoot((prev) => (prev ? { ...prev, ...s } : prev))
          document.title = s.site_name || 'Pharos'
        }}
        onNodesChanged={() => void refreshNodes()}
      />
    )
  }

  // Public Monitoring Shell
  return (
    <div className="min-h-screen bg-zinc-50 text-zinc-900 flex flex-col">
      <header className="sticky top-0 z-30 bg-white/90 backdrop-blur border-b border-zinc-200/80">
        <div className="max-w-6xl mx-auto px-4 sm:px-6 h-14 flex items-center justify-between gap-4">
          <button
            type="button"
            onClick={() => {
              setPage('dashboard')
              setSelectedNodeId(null)
            }}
            className="flex items-center gap-2.5 text-left cursor-pointer"
          >
            <div className="w-7 h-7 rounded-lg bg-zinc-900 text-white flex items-center justify-center">
              <Logo className="w-4 h-4" />
            </div>
            <span className="font-semibold text-sm tracking-tight text-zinc-900">
              {boot.site_name}
            </span>
          </button>

          <div className="flex items-center gap-2.5">
            <span className="hidden sm:inline-flex items-center gap-1.5 text-xs text-zinc-500 px-2.5 py-1 rounded-full bg-zinc-100/80">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  liveConnected ? 'bg-emerald-500' : 'bg-zinc-400'
                }`}
              />
              {liveConnected ? '实时同步' : '连接中'}
            </span>

            {boot.authenticated ? (
              <>
                <button
                  type="button"
                  onClick={() => setPage('admin')}
                  className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium border bg-white text-zinc-700 border-zinc-200 hover:bg-zinc-50 transition-colors cursor-pointer"
                >
                  <LayoutDashboard className="w-3.5 h-3.5" />
                  控制台
                </button>
                <button
                  type="button"
                  onClick={() => void handleLogout()}
                  title={`退出登录 (${boot.username})`}
                  className="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-zinc-200 bg-white text-zinc-500 hover:text-zinc-900 hover:bg-zinc-50 transition-colors cursor-pointer"
                >
                  <LogOut className="w-3.5 h-3.5" />
                </button>
              </>
            ) : (
              <button
                type="button"
                onClick={() => setShowLoginModal(true)}
                className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg border border-zinc-200 bg-white text-xs font-medium text-zinc-700 hover:bg-zinc-50 transition-colors cursor-pointer"
              >
                <LogIn className="w-3.5 h-3.5" />
                登录
              </button>
            )}
          </div>
        </div>
      </header>

      <main className="flex-1 max-w-6xl w-full mx-auto px-4 sm:px-6 py-7">
        {page === 'detail' && selectedNode ? (
          <NodeDetailView
            node={selectedNode}
            isAdmin={boot.authenticated}
            onBack={() => {
              setPage('dashboard')
              setSelectedNodeId(null)
            }}
            onQuickEdit={(id) => void handleQuickEdit(id)}
            onQuickDeploy={(id) => void handleQuickDeploy(id)}
          />
        ) : (
          <div className="space-y-6">
            {/* Summary strip */}
            <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
              <div className="bg-white border border-zinc-200 rounded-xl p-4">
                <div className="text-xs text-zinc-500">在线节点</div>
                <div className="text-xl font-semibold text-zinc-900 tabular mt-1">
                  {summary.online}
                  <span className="text-sm font-normal text-zinc-400"> / {summary.total}</span>
                </div>
              </div>

              <div className="bg-white border border-zinc-200 rounded-xl p-4">
                <div className="text-xs text-zinc-500">平均 CPU / 内存</div>
                <div className="text-xl font-semibold text-zinc-900 tabular mt-1">
                  {summary.avgCpu.toFixed(1)}%
                  <span className="text-sm font-normal text-zinc-400">
                    {' '}
                    · {summary.avgMem.toFixed(1)}%
                  </span>
                </div>
              </div>

              <div className="bg-white border border-zinc-200 rounded-xl p-4">
                <div className="text-xs text-zinc-500">总实时下行</div>
                <div className="text-xl font-semibold text-zinc-900 tabular mt-1 flex items-center gap-1.5">
                  <ArrowDown className="w-4 h-4 text-emerald-600" />
                  {formatSpeed(summary.totalIn)}
                </div>
              </div>

              <div className="bg-white border border-zinc-200 rounded-xl p-4">
                <div className="text-xs text-zinc-500">总实时上行</div>
                <div className="text-xl font-semibold text-zinc-900 tabular mt-1 flex items-center gap-1.5">
                  <ArrowUp className="w-4 h-4 text-indigo-600" />
                  {formatSpeed(summary.totalOut)}
                </div>
              </div>
            </div>

            {/* Group filter tabs + in-place quick Add Node button */}
            {(groups.length > 0 || boot.authenticated) && (
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-1.5 flex-wrap">
                  {groups.length > 0 && (
                    <>
                      <button
                        type="button"
                        onClick={() => setActiveGroup('ALL')}
                        className={`px-3 py-1 rounded-lg text-xs transition-colors cursor-pointer ${
                          activeGroup === 'ALL'
                            ? 'bg-zinc-900 text-white font-medium'
                            : 'bg-white border border-zinc-200 text-zinc-600 hover:text-zinc-900'
                        }`}
                      >
                        全部 ({nodes.length})
                      </button>
                      {groups.map((g) => (
                        <button
                          key={g}
                          type="button"
                          onClick={() => setActiveGroup(g)}
                          className={`px-3 py-1 rounded-lg text-xs transition-colors cursor-pointer ${
                            activeGroup === g
                              ? 'bg-zinc-900 text-white font-medium'
                              : 'bg-white border border-zinc-200 text-zinc-600 hover:text-zinc-900'
                          }`}
                        >
                          {g}
                        </button>
                      ))}
                    </>
                  )}
                </div>

                {boot.authenticated && (
                  <button
                    type="button"
                    onClick={() => {
                      setQuickEditNode(null)
                      setQuickFormOpen(true)
                    }}
                    className="h-8 px-3 rounded-lg bg-zinc-900 text-white text-xs font-medium inline-flex items-center gap-1.5 hover:bg-zinc-800 transition-colors cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    添加节点
                  </button>
                )}
              </div>
            )}

            {/* Nodes grid */}
            {filteredNodes.length === 0 ? (
              <div className="bg-white border border-zinc-200 rounded-xl py-16 px-6 text-center">
                <p className="text-sm text-zinc-600">还没有接入任何服务器节点</p>
                <p className="text-xs text-zinc-400 mt-1">
                  添加节点后复制一键命令在目标服务器上执行即可实时上报
                </p>
                {boot.authenticated && (
                  <button
                    type="button"
                    onClick={() => {
                      setQuickEditNode(null)
                      setQuickFormOpen(true)
                    }}
                    className="mt-4 inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg bg-zinc-900 text-white text-xs font-medium hover:bg-zinc-800 transition-colors cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    添加第一个节点
                  </button>
                )}
              </div>
            ) : (
              <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
                {filteredNodes.map((n) => {
                  const m = n.latest
                  const hi = n.host_info
                  return (
                    <div
                      key={n.id}
                      role="button"
                      tabIndex={0}
                      onClick={() => {
                        setSelectedNodeId(n.id)
                        setPage('detail')
                      }}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          setSelectedNodeId(n.id)
                          setPage('detail')
                        }
                      }}
                      className="text-left bg-white border border-zinc-200 rounded-xl p-5 hover:border-zinc-400 transition-colors space-y-4 cursor-pointer group"
                    >
                      {/* Card header */}
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span
                              className={`w-2 h-2 rounded-full shrink-0 ${
                                n.online ? 'bg-emerald-500' : 'bg-zinc-300'
                              }`}
                            />
                            <span className="font-medium text-sm text-zinc-900 truncate">
                              {n.name}
                            </span>
                          </div>
                          <div className="text-[11px] text-zinc-400 mt-1 truncate">
                            {hi
                              ? `${hi.platform || hi.os} · ${hi.cpu_cores}C / ${formatBytes(hi.mem_total)}`
                              : '等待首次上报'}
                          </div>
                        </div>

                        <div className="flex items-center gap-1.5 shrink-0">
                          {boot.authenticated && (
                            <div
                              className="flex items-center gap-1 opacity-100 sm:opacity-0 sm:group-hover:opacity-100 transition-opacity"
                              onClick={(e) => e.stopPropagation()}
                            >
                              <button
                                type="button"
                                title="接入命令"
                                onClick={() => void handleQuickDeploy(n.id)}
                                className="h-6 w-6 rounded-md border border-zinc-200 bg-white text-zinc-500 hover:text-zinc-900 hover:bg-zinc-50 inline-flex items-center justify-center cursor-pointer"
                              >
                                <Terminal className="w-3 h-3" />
                              </button>
                              <button
                                type="button"
                                title="编辑节点与流量配额"
                                onClick={() => void handleQuickEdit(n.id)}
                                className="h-6 w-6 rounded-md border border-zinc-200 bg-white text-zinc-500 hover:text-zinc-900 hover:bg-zinc-50 inline-flex items-center justify-center cursor-pointer"
                              >
                                <Pencil className="w-3 h-3" />
                              </button>
                            </div>
                          )}
                          {n.region && (
                            <span className="text-[11px] px-1.5 py-0.5 rounded bg-zinc-100 text-zinc-600">
                              {n.region}
                            </span>
                          )}
                          <span className="text-[11px] text-zinc-400 tabular">
                            {n.online ? formatUptime(m?.uptime) : '离线'}
                          </span>
                        </div>
                      </div>

                      {/* Metric bars */}
                      <div className="space-y-2.5">
                        {[
                          { label: 'CPU', val: m?.cpu_percent ?? 0 },
                          { label: '内存', val: m?.mem_percent ?? 0 },
                          { label: '磁盘', val: m?.disk_percent ?? 0 },
                        ].map((item) => (
                          <div key={item.label} className="space-y-1">
                            <div className="flex items-center justify-between text-xs">
                              <span className="text-zinc-500">{item.label}</span>
                              <span className="text-zinc-900 font-medium tabular">
                                {n.online || m ? formatPercent(item.val) : '-'}
                              </span>
                            </div>
                            <div className="h-1.5 rounded-full bg-zinc-100 overflow-hidden">
                              <div
                                className={`h-full rounded-full transition-all duration-300 ${
                                  n.online ? barTone(item.val) : 'bg-zinc-300'
                                }`}
                                style={{ width: `${Math.min(100, Math.max(0, item.val))}%` }}
                              />
                            </div>
                          </div>
                        ))}

                        {n.traffic && n.traffic.limit_bytes > 0 ? (
                          <div className="space-y-1 pt-0.5">
                            <div className="flex items-center justify-between text-xs gap-2">
                              <span className="text-zinc-500 inline-flex items-center gap-1">
                                月流量
                                <span className="text-[10px] text-zinc-400">
                                  ({trafficModeShort(n.traffic.mode)})
                                </span>
                              </span>
                              <span className="text-zinc-900 font-medium tabular truncate">
                                {formatBytes(n.traffic.used_total)} /{' '}
                                {formatBytes(n.traffic.limit_bytes)}
                                <span className="text-zinc-400 font-normal ml-1">
                                  {n.traffic.used_percent.toFixed(1)}%
                                </span>
                              </span>
                            </div>
                            <div className="h-1.5 rounded-full bg-zinc-100 overflow-hidden">
                              <div
                                className={`h-full rounded-full transition-all duration-300 ${barTone(
                                  n.traffic.used_percent,
                                )}`}
                                style={{
                                  width: `${Math.min(
                                    100,
                                    Math.max(0, n.traffic.used_percent),
                                  )}%`,
                                }}
                              />
                            </div>
                            <div className="flex items-center justify-between text-[11px] text-zinc-400 tabular">
                              <span>剩余 {formatBytes(n.traffic.remaining_bytes)}</span>
                              <span>{daysUntil(n.traffic.next_reset_at)} 天后重置</span>
                            </div>
                          </div>
                        ) : (
                          <div className="flex items-center justify-between text-xs pt-0.5 text-zinc-500">
                            <span>周期流量</span>
                            <span className="tabular text-zinc-700">
                              {formatBytes(n.traffic?.used_total)}
                              <span className="text-zinc-400 ml-1">/ 不限</span>
                            </span>
                          </div>
                        )}
                      </div>

                      {/* Footer: speed & load */}
                      <div className="pt-2.5 border-t border-zinc-100 flex items-center justify-between text-xs text-zinc-500 tabular">
                        <div className="flex items-center gap-3">
                          <span>↓ {formatSpeed(m?.net_in_speed)}</span>
                          <span>↑ {formatSpeed(m?.net_out_speed)}</span>
                        </div>
                        <span>Load {m ? m.load1.toFixed(2) : '-'}</span>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}
      </main>

      <footer className="max-w-6xl w-full mx-auto px-4 sm:px-6 py-5 text-xs text-zinc-400 flex items-center justify-between">
        <span>Pharos v{boot.version}</span>
        <span>单二进制服务器探针</span>
      </footer>

      {/* Shared in-place modals */}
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

      <DeployModal node={quickDeployNode} onClose={() => setQuickDeployNode(null)} />

      <ConfirmModal
        open={Boolean(resetConfirmNode)}
        title="清零本周期流量"
        description={
          resetConfirmNode
            ? `确定将「${resetConfirmNode.name}」当前计费周期的已用流量统计归零吗？`
            : ''
        }
        confirmText="确认清零"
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
          onSuccess={(username) => {
            setBoot((prev) => (prev ? { ...prev, authenticated: true, username } : prev))
            setShowLoginModal(false)
          }}
        />
      )}
    </div>
  )
}
