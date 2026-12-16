import { useCallback, useEffect, useMemo, useState } from 'react'
import { AlertTriangle, CheckCircle2, Clock, Wrench } from 'lucide-react'
import { Badge, Progress } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { Incident, NodeOverview } from '../types'
import { formatBytes, formatPercent, formatSpeed } from '../utils/format'
import { RegionBadge } from './RegionBadge'

interface Props {
  nodes: NodeOverview[]
  onOpenNode: (id: string) => void
}

function kindLabel(kind: string, t: (s: string) => string): string {
  if (kind === 'maintenance') return t('维护')
  if (kind === 'incident') return t('事件')
  return t('公告')
}

function fmtDateTime(ts: number): string {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function StatusView({ nodes, onOpenNode }: Props) {
  const { t, tf } = useI18n()
  const [incidents, setIncidents] = useState<Incident[]>([])

  const loadIncidents = useCallback(async () => {
    try {
      const res = await api.listIncidents()
      setIncidents(res.incidents ?? [])
    } catch {
      // non-fatal
    }
  }, [])

  useEffect(() => {
    void loadIncidents()
    const timer = window.setInterval(() => void loadIncidents(), 30000)
    return () => window.clearInterval(timer)
  }, [loadIncidents])

  const onlineCount = nodes.filter((n) => n.online).length
  const maintenance = incidents.find((i) => i.kind === 'maintenance')
  const degraded = maintenance || onlineCount < nodes.length

  const groups = useMemo(() => {
    const map = new Map<string, NodeOverview[]>()
    for (const n of nodes) {
      const key = n.group_name || t('默认分组')
      const list = map.get(key) ?? []
      list.push(n)
      map.set(key, list)
    }
    return Array.from(map.entries())
  }, [nodes, t])

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-xl font-medium ph-text">{t('系统状态')}</h1>
          <p className="text-xs ph-text-3 mt-1">{t('实时节点可用性与近期事件 / 维护公告')}</p>
        </div>
        <Badge tone={degraded ? 'warning' : 'success'} dot>
          {onlineCount} / {nodes.length} {t('在线')}
        </Badge>
      </div>

      <div
        className="ph-card p-5 flex items-center gap-3"
        style={{
          borderColor: degraded ? 'var(--ok-warning)' : 'var(--ok-success)',
        }}
      >
        {degraded ? (
          <AlertTriangle className="w-6 h-6 shrink-0" style={{ color: 'var(--ok-warning-text)' }} />
        ) : (
          <CheckCircle2 className="w-6 h-6 shrink-0" style={{ color: 'var(--ok-success-text)' }} />
        )}
        <div>
          <div className="text-base font-medium ph-text">
            {maintenance
              ? t('正在维护')
              : onlineCount === nodes.length
                ? t('全部系统运行正常')
                : t('部分服务异常')}
          </div>
          <div className="text-xs ph-text-3 mt-0.5">
            {onlineCount === nodes.length
              ? t('所有节点均在线并正常上报指标')
              : tf('当前有 {0} 个节点离线', nodes.length - onlineCount)}
          </div>
        </div>
      </div>

      {incidents.length > 0 && (
        <div className="space-y-3">
          <h2 className="text-sm font-medium ph-text">{t('近期事件与维护')}</h2>
          <div className="space-y-2.5">
            {incidents.map((inc) => (
              <div key={inc.id} className="ph-card p-4 space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                  {inc.kind === 'maintenance' ? (
                    <Wrench className="w-4 h-4 ph-text-3" />
                  ) : (
                    <Clock className="w-4 h-4 ph-text-3" />
                  )}
                  <span className="text-sm font-medium ph-text">{inc.title}</span>
                  <Badge tone={inc.kind === 'maintenance' ? 'warning' : inc.kind === 'incident' ? 'danger' : 'neutral'}>
                    {kindLabel(inc.kind, t)}
                  </Badge>
                  <Badge tone={inc.level === 'critical' ? 'danger' : inc.level === 'warning' ? 'warning' : 'info'}>
                    {inc.level === 'critical' ? t('严重') : inc.level === 'warning' ? t('警告') : t('信息')}
                  </Badge>
                  <span className="text-[11px] ph-text-3 tabular ml-auto">
                    {fmtDateTime(inc.starts_at)}
                    {inc.ends_at ? ` ~ ${fmtDateTime(inc.ends_at)}` : ''}
                  </span>
                </div>
                {inc.message && <p className="text-xs ph-text-2 whitespace-pre-wrap break-words">{inc.message}</p>}
              </div>
            ))}
          </div>
        </div>
      )}

      {groups.length === 0 ? (
        <div className="ph-card py-10 text-center text-xs ph-text-3">{t('还没有接入任何服务器节点')}</div>
      ) : (
        groups.map(([group, list]) => (
          <div key={group} className="space-y-2.5">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-medium ph-text">{group}</h2>
              <span className="text-[11px] ph-text-3 tabular">
                {list.filter((n) => n.online).length} / {list.length} {t('在线')}
              </span>
            </div>
            <div className="ph-card overflow-hidden divide-y" style={{ borderColor: 'var(--ok-line)' }}>
              {list.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  onClick={() => onOpenNode(n.id)}
                  className="w-full text-left p-4 ph-row-hover transition-colors cursor-pointer block"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <span
                        className="w-2 h-2 rounded-full shrink-0"
                        style={{ backgroundColor: n.online ? 'var(--ok-success)' : 'var(--ok-text-3)' }}
                      />
                      <RegionBadge code={n.region} />
                      <span className="text-sm font-medium ph-text truncate">{n.name}</span>
                      <Badge tone={n.online ? 'success' : 'neutral'}>{n.online ? t('在线') : t('离线')}</Badge>
                    </div>
                    <div className="text-[11px] ph-text-3 tabular">
                      {n.uptime_30d && n.uptime_30d > 0 ? `${t('30 天可用率')} ${n.uptime_30d.toFixed(2)}%` : ''}
                    </div>
                  </div>
                  {n.online && n.latest && (
                    <div className="mt-2.5 grid grid-cols-2 sm:grid-cols-4 gap-3 text-[11px] tabular">
                      <div>
                        <div className="flex justify-between ph-text-3 mb-1">
                          <span>CPU</span>
                          <span className="ph-text-2">{formatPercent(n.latest.cpu_percent)}</span>
                        </div>
                        <Progress size="sm" value={Math.min(100, n.latest.cpu_percent)} noDoneState label="CPU" />
                      </div>
                      <div>
                        <div className="flex justify-between ph-text-3 mb-1">
                          <span>{t('内存')}</span>
                          <span className="ph-text-2">{formatPercent(n.latest.mem_percent)}</span>
                        </div>
                        <Progress size="sm" value={Math.min(100, n.latest.mem_percent)} noDoneState label={t('内存')} />
                      </div>
                      <div className="ph-text-3">
                        {t('实时网速')} ↓ {formatSpeed(n.latest.net_in_speed)} ↑ {formatSpeed(n.latest.net_out_speed)}
                      </div>
                      <div className="ph-text-3">
                        {t('内存')} {formatBytes(n.latest.mem_used)} / {formatBytes(n.latest.mem_total)}
                      </div>
                    </div>
                  )}
                </button>
              ))}
            </div>
          </div>
        ))
      )}
    </div>
  )
}
