import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { ArrowLeft, Copy, EyeOff, Lock, Pencil, RefreshCw, Terminal, Thermometer } from 'lucide-react'
import { Badge, Button, Progress, Segmented, toast, useOink } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { CustomRange, MetricSnapshot, NodeOverview, ProbeSeries, TimeRange } from '../types'
import {
  billingCycleLabel,
  currencySymbol,
  daysUntil,
  expiryDaysLeft,
  formatBytes,
  formatChartTime,
  formatDateShort,
  formatFullDate,
  formatPercent,
  formatSpeed,
  formatUptime,
  splitTags,
  trafficModeLabel,
} from '../utils/format'
import { BandwidthBadge } from './BandwidthBadge'
import { DistroIcon } from './DistroIcon'
import { MetricChart } from './MetricChart'
import { RegionBadge } from './RegionBadge'

const PROBE_COLORS = ['#4B6B8A', '#2FBF71', '#F5A524', '#3B82F6', '#9B6BFF', '#F04452']

interface Props {
  node: NodeOverview
  isAdmin?: boolean
  onBack: () => void
  onQuickEdit?: (nodeId: string) => void
  onQuickDeploy?: (nodeId: string) => void
}

function progressTone(pct: number): 'accent' | 'warning' | 'danger' {
  if (pct >= 90) return 'danger'
  if (pct >= 75) return 'warning'
  return 'accent'
}

function toLocalInput(tsMs: number): string {
  const d = new Date(tsMs)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function toSec(v: string): number {
  const ms = new Date(v).getTime()
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : 0
}

function DetailCard({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="ph-card p-4 sm:p-5 space-y-3 min-w-0">
      <h3 className="text-sm font-medium ph-text">{title}</h3>
      {children}
    </div>
  )
}

export function NodeDetailView({
  node,
  isAdmin = false,
  onBack,
  onQuickEdit,
  onQuickDeploy,
}: Props) {
  const { resolvedTheme } = useOink()
  const { t, tf } = useI18n()
  const isDark = resolvedTheme === 'dark'
  const [range, setRange] = useState<TimeRange>('1h')
  const [customFrom, setCustomFrom] = useState(() => toLocalInput(Date.now() - 24 * 3600 * 1000))
  const [customTo, setCustomTo] = useState(() => toLocalInput(Date.now()))
  const [points, setPoints] = useState<MetricSnapshot[]>([])
  const [probes, setProbes] = useState<ProbeSeries[]>([])
  const [hiddenProbeIds, setHiddenProbeIds] = useState<string[]>([])
  const [detailNode, setDetailNode] = useState<NodeOverview | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    setDetailNode(null)
    if (!isAdmin) return
    let cancelled = false
    const fetchDetail = async () => {
      try {
        const full = await api.getNode(node.id)
        if (!cancelled) setDetailNode(full)
      } catch {
        // non-fatal; keep last known detail
      }
    }
    void fetchDetail()
    const timer = window.setInterval(() => void fetchDetail(), 10000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [node.id, isAdmin])

  const customRange = useMemo<CustomRange | undefined>(() => {
    if (range !== 'custom') return undefined
    const from = toSec(customFrom) * 1000
    const to = toSec(customTo) * 1000
    if (!from || !to || to <= from) return undefined
    return { from, to }
  }, [range, customFrom, customTo])

  function copyIP(ip: string) {
    void navigator.clipboard.writeText(ip)
    toast.success(tf('已复制 IP：{0}', ip))
  }

  const loadMetrics = useCallback(async () => {
    if (range === 'custom' && !customRange) return
    setLoading(true)
    try {
      const [mRes, pRes] = await Promise.all([
        api.getNodeMetrics(node.id, range, customRange),
        api.getNodeProbes(node.id, range, customRange).catch(() => ({ series: [] as ProbeSeries[] })),
      ])
      setPoints(mRes.points ?? [])
      setProbes(pRes.series ?? [])
    } catch {
      // Keep last known series
    } finally {
      setLoading(false)
    }
  }, [node.id, range, customRange])

  useEffect(() => {
    void loadMetrics()
    if (range === 'custom') return
    const timer = window.setInterval(() => {
      if (document.visibilityState !== 'hidden') {
        void loadMetrics()
      }
    }, 15000)
    const onResume = () => {
      if (document.visibilityState !== 'hidden') {
        void loadMetrics()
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
  }, [loadMetrics, range])

  const labels = useMemo(
    () => points.map((p) => formatChartTime(p.ts, range)),
    [points, range],
  )

  const probeChart = useMemo(() => {
    if (probes.length === 0) return { labels: [] as string[], series: [] }
    const tsSet = new Set<number>()
    for (const s of probes) {
      for (const pt of s.points) tsSet.add(pt.ts)
    }
    const sortedTs = Array.from(tsSet).sort((a, b) => a - b)
    const series = probes.map((s, idx) => {
      const map = new Map<number, number | null>()
      for (const pt of s.points) {
        map.set(pt.ts, pt.success && pt.latency_ms >= 0 ? pt.latency_ms : null)
      }
      return {
        name: s.target_name,
        color: PROBE_COLORS[idx % PROBE_COLORS.length],
        data: sortedTs.map((ts) => (map.has(ts) ? (map.get(ts) ?? null) : null)),
      }
    })
    return {
      labels: sortedTs.map((ts) => formatChartTime(ts, range)),
      series,
    }
  }, [probes, range])

  useEffect(() => {
    const valid = new Set(probes.map((p) => p.target_id))
    setHiddenProbeIds((prev) => {
      const next = prev.filter((id) => valid.has(id))
      return next.length === prev.length ? prev : next
    })
  }, [probes])

  const hiddenProbeSet = useMemo(() => new Set(hiddenProbeIds), [hiddenProbeIds])

  const visibleProbeSeries = useMemo(() => {
    const kept = probeChart.series.filter((_, idx) => {
      const targetId = probes[idx]?.target_id
      return !targetId || !hiddenProbeSet.has(targetId)
    })
    return kept.length > 0 ? kept : probeChart.series
  }, [probeChart.series, probes, hiddenProbeSet])

  function toggleProbeVisibility(targetId: string) {
    if (probes.length <= 1) return
    setHiddenProbeIds((prev) => {
      if (prev.includes(targetId)) {
        return prev.filter((id) => id !== targetId)
      }
      // Keep at least one probe visible in the chart
      if (prev.length + 1 >= probes.length) {
        return prev
      }
      return [...prev, targetId]
    })
  }

  const hi = node.host_info
  const latest = node.latest
  const detail = detailNode?.latest?.detail ?? latest?.detail
  const expDays = expiryDaysLeft(node.billing?.expires_at)
  const hasPrice = (node.billing?.price ?? 0) > 0
  const primaryLine = isDark ? '#E4E4E7' : '#1B1C22'

  return (
    <div className="space-y-4 sm:space-y-5">
      {/* Top Action Bar: Back + Admin Actions + Time Range + Refresh */}
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5 sm:gap-3">
        <div className="flex items-center justify-between gap-2 shrink-0">
          <Button type="button" variant="outline" size="sm" onClick={onBack}>
            <ArrowLeft className="w-3.5 h-3.5" />
            {t('返回')}
          </Button>
          {isAdmin && (
            <div className="flex items-center gap-1.5 sm:hidden">
              <Button type="button" variant="outline" size="sm" onClick={() => onQuickDeploy?.(node.id)}>
                <Terminal className="w-3.5 h-3.5" />
                {t('接入')}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => onQuickEdit?.(node.id)}>
                <Pencil className="w-3.5 h-3.5" />
                {t('编辑')}
              </Button>
            </div>
          )}
        </div>

        <div className="flex items-center justify-between sm:justify-end gap-2 w-full sm:w-auto min-w-0">
          {isAdmin && (
            <div className="hidden sm:flex items-center gap-2 shrink-0">
              <Button type="button" variant="outline" size="sm" onClick={() => onQuickDeploy?.(node.id)}>
                <Terminal className="w-3.5 h-3.5" />
                {t('接入')}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => onQuickEdit?.(node.id)}>
                <Pencil className="w-3.5 h-3.5" />
                {t('编辑')}
              </Button>
            </div>
          )}
          <div className="overflow-x-auto max-w-full min-w-0">
            <Segmented
              size="sm"
              value={range}
              onChange={(v) => setRange(v as TimeRange)}
              options={[
                {
                  value: '1h',
                  label: (
                    <>
                      <span className="sm:hidden">1h</span>
                      <span className="hidden sm:inline">{t('1 小时')}</span>
                    </>
                  ),
                },
                {
                  value: '6h',
                  label: (
                    <>
                      <span className="sm:hidden">6h</span>
                      <span className="hidden sm:inline">{t('6 小时')}</span>
                    </>
                  ),
                },
                {
                  value: '24h',
                  label: (
                    <>
                      <span className="sm:hidden">24h</span>
                      <span className="hidden sm:inline">{t('24 小时')}</span>
                    </>
                  ),
                },
                {
                  value: '7d',
                  label: (
                    <>
                      <span className="sm:hidden">7d</span>
                      <span className="hidden sm:inline">{t('7 天')}</span>
                    </>
                  ),
                },
                {
                  value: '30d',
                  label: (
                    <>
                      <span className="sm:hidden">30d</span>
                      <span className="hidden sm:inline">{t('30 天')}</span>
                    </>
                  ),
                },
                { value: 'custom', label: t('自定义') },
              ]}
            />
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            iconOnly
            onClick={() => void loadMetrics()}
            aria-label={t('刷新')}
            title={t('刷新')}
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </Button>
        </div>
      </div>

      {/* Full-Width Node Identity Card */}
      <div className="ph-card p-4 sm:p-5 space-y-3">
        <div className="flex flex-col md:flex-row md:items-center md:justify-between gap-2.5">
          <div className="flex flex-wrap items-center gap-1.5 sm:gap-2 min-w-0">
            <span
              className="w-2.5 h-2.5 rounded-full shrink-0"
              style={{
                backgroundColor: node.online ? 'var(--ok-success)' : 'var(--ok-text-3)',
              }}
            />
            <h2 className="text-base sm:text-lg font-medium ph-text break-words">{node.name}</h2>
            <DistroIcon hostInfo={hi} className="w-4 h-4 shrink-0" />
            <RegionBadge code={node.region} showName />
            {node.group_name && <Badge tone="neutral">{node.group_name}</Badge>}
            <BandwidthBadge
              inMbps={node.bandwidth_in_mbps}
              outMbps={node.bandwidth_out_mbps}
              variant="badge"
            />
            {node.hide_for_guest && (
              <Badge tone="warning">
                <EyeOff className="w-3 h-3" />
                {t('对游客隐藏')}
              </Badge>
            )}
            {splitTags(node.tags).map((tag) => (
              <Badge key={tag} tone="neutral">
                {tag}
              </Badge>
            ))}
          </div>

          {(hasPrice || expDays !== null || (node.uptime_30d ?? 0) > 0) && (
            <div className="flex flex-wrap items-center gap-1.5 sm:gap-2 md:justify-end shrink-0">
              {hasPrice && node.billing && (
                <Badge tone="neutral">
                  {`${currencySymbol(node.billing.currency)}${node.billing.price}${node.billing.cycle ? `/${t(billingCycleLabel(node.billing.cycle))}` : ''}`}
                </Badge>
              )}
              {expDays !== null && (
                <Badge
                  tone={expDays <= 0 ? 'danger' : expDays <= 7 ? 'warning' : 'neutral'}
                  title={`${formatFullDate(node.billing?.expires_at)}${node.billing?.auto_renew ? ` · ${t('自动续费')}` : ''}`}
                >
                  {node.billing?.auto_renew && <RefreshCw className="w-3 h-3 shrink-0" />}
                  <span className="sm:hidden">
                    {expDays <= 0
                      ? `${t('已到期')} · ${formatDateShort(node.billing?.expires_at)}`
                      : `${tf('剩余 {0} 天', expDays)} · ${formatDateShort(node.billing?.expires_at)}`}
                  </span>
                  <span className="hidden sm:inline">
                    {expDays <= 0
                      ? `${t('已到期')} (${formatFullDate(node.billing?.expires_at)})`
                      : `${tf('剩余 {0} 天', expDays)} (${formatFullDate(node.billing?.expires_at)})${node.billing?.auto_renew ? ` · ${t('自动续费')}` : ''}`}
                  </span>
                </Badge>
              )}
              {(node.uptime_30d ?? 0) > 0 && (
                <Badge tone="success">{`${t('30 天可用率')} ${node.uptime_30d!.toFixed(2)}%`}</Badge>
              )}
            </div>
          )}
        </div>

        <div className="pt-2.5 border-t ph-border flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2 text-xs">
          <div className="ph-text-2 break-words min-w-0">
            {hi
              ? [
                  isAdmin ? hi.hostname : '',
                  `${hi.platform || hi.os} ${hi.platform_version} (${hi.arch})`.trim(),
                ]
                  .filter(Boolean)
                  .join(' · ')
              : t('等待节点上报主机信息')}
          </div>

          {isAdmin && (hi?.public_ipv4 || hi?.public_ipv6) && (
            <div className="flex flex-wrap items-center gap-1.5 sm:justify-end min-w-0">
              <span className="inline-flex items-center gap-1 text-[11px] ph-text-3 shrink-0">
                <Lock className="w-3 h-3" />
                {t('公网 IP')}
              </span>
              {hi.public_ipv4 && (
                <button
                  type="button"
                  onClick={() => copyIP(hi.public_ipv4!)}
                  className="inline-flex items-center gap-1.5 text-[11px] px-2.5 py-0.5 rounded-full bg-[var(--ok-fill)] hover:bg-[var(--ok-fill-hover)] ph-text-2 tabular transition-colors cursor-pointer max-w-full"
                  title={t('点击复制 IPv4')}
                >
                  <span className="truncate">{hi.public_ipv4}</span>
                  <Copy className="w-3 h-3 ph-text-3 shrink-0" />
                </button>
              )}
              {hi.public_ipv6 && (
                <button
                  type="button"
                  onClick={() => copyIP(hi.public_ipv6!)}
                  className="inline-flex items-center gap-1.5 text-[11px] px-2.5 py-0.5 rounded-full bg-[var(--ok-fill)] hover:bg-[var(--ok-fill-hover)] ph-text-2 tabular transition-colors cursor-pointer max-w-full"
                  title={t('点击复制 IPv6')}
                >
                  <span className="truncate">{hi.public_ipv6}</span>
                  <Copy className="w-3 h-3 ph-text-3 shrink-0" />
                </button>
              )}
            </div>
          )}
        </div>
      </div>

      {range === 'custom' && (
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="ph-text-3">{t('开始时间')}</span>
          <input
            type="datetime-local"
            value={customFrom}
            onChange={(e) => setCustomFrom(e.target.value)}
            className="h-8 px-2 rounded-[var(--ok-r-2)] border ph-border bg-transparent ph-text text-xs"
          />
          <span className="ph-text-3">{t('结束时间')}</span>
          <input
            type="datetime-local"
            value={customTo}
            onChange={(e) => setCustomTo(e.target.value)}
            className="h-8 px-2 rounded-[var(--ok-r-2)] border ph-border bg-transparent ph-text text-xs"
          />
          {!customRange && <span style={{ color: 'var(--ok-danger-text)' }}>{t('请选择有效的时间范围')}</span>}
        </div>
      )}

      {/* Hardware & live specs summary */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5 sm:gap-3.5">
        <div className="ph-card p-3.5 sm:p-4 min-w-0">
          <div className="text-[11px] sm:text-xs ph-text-3">CPU</div>
          <div className="text-base sm:text-lg font-medium ph-text tabular mt-1 whitespace-nowrap">
            {formatPercent(latest?.cpu_percent)}
          </div>
          <div className="text-[11px] ph-text-3 truncate mt-1" title={hi?.cpu_model}>
            {hi?.cpu_cores ? `${hi.cpu_cores} ${t('核')} · ${hi.cpu_model || '-'}` : '-'}
          </div>
        </div>

        <div className="ph-card p-3.5 sm:p-4 min-w-0">
          <div className="text-[11px] sm:text-xs ph-text-3">{t('内存')}</div>
          <div className="text-base sm:text-lg font-medium ph-text tabular mt-1 whitespace-nowrap">
            {formatPercent(latest?.mem_percent)}
          </div>
          <div className="text-[11px] ph-text-3 tabular truncate mt-1">
            {formatBytes(latest?.mem_used)} / {formatBytes(latest?.mem_total || hi?.mem_total)}
          </div>
        </div>

        <div className="ph-card p-3.5 sm:p-4 min-w-0">
          <div className="text-[11px] sm:text-xs ph-text-3">{t('磁盘')}</div>
          <div className="text-base sm:text-lg font-medium ph-text tabular mt-1 whitespace-nowrap">
            {formatPercent(latest?.disk_percent)}
          </div>
          <div className="text-[11px] ph-text-3 tabular truncate mt-1">
            {formatBytes(latest?.disk_used)} / {formatBytes(latest?.disk_total || hi?.disk_total)}
          </div>
        </div>

        <div className="ph-card p-3.5 sm:p-4 min-w-0">
          <div className="text-[11px] sm:text-xs ph-text-3 truncate">{t('运行时间 / 负载')}</div>
          <div className="text-base sm:text-lg font-medium ph-text tabular mt-1 whitespace-nowrap">
            {formatUptime(latest?.uptime)}
          </div>
          <div
            className="text-[11px] ph-text-3 tabular truncate mt-1"
            title={
              latest
                ? `Load ${latest.load1.toFixed(2)} / ${latest.load5.toFixed(2)} / ${latest.load15.toFixed(2)}`
                : undefined
            }
          >
            Load{' '}
            {latest
              ? `${latest.load1.toFixed(2)} · ${latest.load5.toFixed(2)} · ${latest.load15.toFixed(2)}`
              : '-'}
          </div>
        </div>
      </div>

      {/* Billing cycle traffic quota card */}
      {node.traffic && (
        <div className="ph-card p-4 sm:p-5 space-y-3.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <h3 className="text-sm font-medium ph-text">
                {node.traffic.reset_day === 0 || (node.traffic.monthly_add_bytes ?? 0) > 0
                  ? t('累计流量统计')
                  : t('周期流量统计')}
              </h3>
              <Badge tone="neutral">{t(trafficModeLabel(node.traffic.mode))}</Badge>
            </div>
            <div className="text-xs ph-text-2 tabular">
              {node.traffic.reset_day === 0 ? (
                t('跨月不清零 · 持续累加')
              ) : (node.traffic.monthly_add_bytes ?? 0) > 0 ? (
                <>
                  {tf(
                    '每月 {0} 日 +{1}',
                    node.traffic.reset_day,
                    formatBytes(node.traffic.monthly_add_bytes),
                  )}{' '}
                  · {t('下次')} {formatDateShort(node.traffic.next_reset_at)}
                  （{t('剩余')} {daysUntil(node.traffic.next_reset_at)} {t('天')}）
                </>
              ) : (
                <>
                  {tf('每月 {0} 日重置', node.traffic.reset_day)} · {t('下次')}{' '}
                  {formatDateShort(node.traffic.next_reset_at)}
                  （{t('剩余')} {daysUntil(node.traffic.next_reset_at)} {t('天')}）
                </>
              )}
            </div>
          </div>

          {node.traffic.limit_bytes > 0 ? (
            <div className="space-y-2">
              <div className="flex flex-wrap items-baseline justify-between gap-2 tabular">
                <div className="text-base font-medium ph-text">
                  {formatBytes(node.traffic.used_total)}
                  <span className="text-sm font-normal ph-text-3">
                    {' '}
                    / {formatBytes(node.traffic.limit_bytes)}
                  </span>
                </div>
                <div className="text-xs ph-text-2">
                  {t('剩余')}{' '}
                  <strong className="ph-text font-medium">
                    {formatBytes(node.traffic.remaining_bytes)}
                  </strong>
                  <span className="ml-2 font-medium ph-text">
                    {node.traffic.used_percent.toFixed(1)}%
                  </span>
                </div>
              </div>
              <Progress
                size="md"
                value={Math.min(100, Math.max(0, node.traffic.used_percent))}
                tone={progressTone(node.traffic.used_percent)}
                noDoneState
                label={t('月流量使用率')}
              />
            </div>
          ) : (
            <div className="text-base font-medium ph-text tabular">
              {formatBytes(node.traffic.used_total)}
              <span className="text-xs font-normal ph-text-3 ml-1.5">{t('不限流量')}</span>
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-3 pt-2.5 border-t ph-border text-xs ph-text-2 tabular">
            <div className="flex flex-wrap items-center gap-x-5 gap-y-1">
              <span>
                {node.traffic.reset_day === 0 || (node.traffic.monthly_add_bytes ?? 0) > 0
                  ? t('累计入站')
                  : t('本周期入站')}{' '}
                ↓ {formatBytes(node.traffic.used_in)}
              </span>
              <span>
                {node.traffic.reset_day === 0 || (node.traffic.monthly_add_bytes ?? 0) > 0
                  ? t('累计出站')
                  : t('本周期出站')}{' '}
                ↑ {formatBytes(node.traffic.used_out)}
              </span>
              {node.traffic.offset_bytes !== 0 && (
                <span className="ph-text-3">
                  {t('含校准偏移')} {node.traffic.offset_bytes > 0 ? '+' : '-'}
                  {formatBytes(Math.abs(node.traffic.offset_bytes))}
                </span>
              )}
            </div>
            <span className="ph-text-3">
              {t('开机累计')} ↓ {formatBytes(latest?.net_in_total)} / ↑ {formatBytes(latest?.net_out_total)}
            </span>
          </div>
        </div>
      )}

      {/* Live network, disk I/O & temperature bar */}
      <div className="ph-card px-5 py-3.5 flex flex-wrap items-center justify-between gap-4 text-xs">
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 tabular">
          <span>
            <span className="ph-text-3 mr-1.5">{t('实时下行')}</span>
            <strong className="font-medium ph-text">{formatSpeed(latest?.net_in_speed)}</strong>
          </span>
          <span>
            <span className="ph-text-3 mr-1.5">{t('实时上行')}</span>
            <strong className="font-medium ph-text">{formatSpeed(latest?.net_out_speed)}</strong>
          </span>
          <span>
            <span className="ph-text-3 mr-1.5">{t('磁盘 I/O')}</span>
            <span className="ph-text-2">
              {t('读取')} {formatSpeed(latest?.disk_read_speed)} / {t('写入')} {formatSpeed(latest?.disk_write_speed)}
            </span>
          </span>
          {latest && latest.temperature > 0 && (
            <span className="inline-flex items-center gap-1 ph-text-2">
              <Thermometer className="w-3.5 h-3.5 ph-text-3" />
              <strong
                className="font-medium"
                style={{
                  color:
                    latest.temperature >= 80
                      ? 'var(--ok-danger-text)'
                      : latest.temperature >= 65
                        ? 'var(--ok-warning-text)'
                        : 'var(--ok-text)',
                }}
              >
                {latest.temperature.toFixed(1)}°C
              </strong>
            </span>
          )}
        </div>
        <div className="flex items-center gap-4 ph-text-3 tabular">
          <span>TCP {latest?.tcp_conn_count ?? 0}</span>
          <span>UDP {latest?.udp_conn_count ?? 0}</span>
          <span>{t('进程')} {latest?.process_count ?? 0}</span>
          {hi?.kernel_version && <span className="hidden sm:inline">Kernel {hi.kernel_version}</span>}
        </div>
      </div>

      {/* Fine-grained live inspection (admin only, redacted for public overviews) */}
      {isAdmin && detail && (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {detail.cpu_per_core && detail.cpu_per_core.length > 0 && (
            <DetailCard title={t('每核 CPU')}>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
                {detail.cpu_per_core.map((pct, idx) => (
                  <div key={idx} className="space-y-1">
                    <div className="flex justify-between text-[11px] ph-text-3 tabular">
                      <span>#{idx}</span>
                      <span className="ph-text-2">{pct.toFixed(1)}%</span>
                    </div>
                    <div className="h-1.5 rounded-full bg-[var(--ok-fill)] overflow-hidden">
                      <div
                        className="h-full rounded-full"
                        style={{
                          width: `${Math.min(100, Math.max(0, pct))}%`,
                          backgroundColor:
                            pct >= 90 ? 'var(--ok-danger)' : pct >= 75 ? 'var(--ok-warning)' : 'var(--ok-accent)',
                        }}
                      />
                    </div>
                  </div>
                ))}
              </div>
            </DetailCard>
          )}

          {detail.disks && detail.disks.length > 0 && (
            <DetailCard title={t('磁盘使用')}>
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs ph-table">
                  <thead>
                    <tr>
                      <th className="py-2 pr-3">{t('挂载点')}</th>
                      <th className="py-2 pr-3">{t('设备')}</th>
                      <th className="py-2 pr-3">{t('已用 / 总量')}</th>
                      <th className="py-2">{t('使用率')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.disks.map((d) => (
                      <tr key={`${d.mount}-${d.device}`}>
                        <td className="py-2 pr-3 ph-text">{d.mount}</td>
                        <td className="py-2 pr-3 ph-text-2">{d.device || '-'}</td>
                        <td className="py-2 pr-3 ph-text-2 tabular whitespace-nowrap">
                          {formatBytes(d.used)} / {formatBytes(d.total)}
                        </td>
                        <td className="py-2 min-w-24">
                          <div className="flex items-center gap-2">
                            <span className="tabular ph-text-2 w-12">{d.percent.toFixed(1)}%</span>
                            <div className="flex-1 h-1.5 rounded-full bg-[var(--ok-fill)] overflow-hidden min-w-10">
                              <div
                                className="h-full rounded-full"
                                style={{
                                  width: `${Math.min(100, d.percent)}%`,
                                  backgroundColor:
                                    d.percent >= 90 ? 'var(--ok-danger)' : d.percent >= 75 ? 'var(--ok-warning)' : 'var(--ok-accent)',
                                }}
                              />
                            </div>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </DetailCard>
          )}

          {detail.nets && detail.nets.length > 0 && (
            <DetailCard title={t('网络接口')}>
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs ph-table">
                  <thead>
                    <tr>
                      <th className="py-2 pr-3">{t('网卡')}</th>
                      <th className="py-2 pr-3">{t('下行')}</th>
                      <th className="py-2 pr-3">{t('上行')}</th>
                      <th className="py-2">{t('累计下行')} / {t('累计上行')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.nets.map((n) => (
                      <tr key={n.name}>
                        <td className="py-2 pr-3 ph-text">{n.name}</td>
                        <td className="py-2 pr-3 tabular ph-text-2">{formatSpeed(n.in_speed)}</td>
                        <td className="py-2 pr-3 tabular ph-text-2">{formatSpeed(n.out_speed)}</td>
                        <td className="py-2 tabular ph-text-3 whitespace-nowrap">
                          {formatBytes(n.in_total)} / {formatBytes(n.out_total)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </DetailCard>
          )}

          {detail.processes && detail.processes.length > 0 && (
            <DetailCard title={t('Top 进程')}>
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs ph-table">
                  <thead>
                    <tr>
                      <th className="py-2 pr-3">PID</th>
                      <th className="py-2 pr-3">{t('名称')}</th>
                      <th className="py-2 pr-3">CPU</th>
                      <th className="py-2 pr-3">{t('内存占比')}</th>
                      <th className="py-2">RSS</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.processes.map((p) => (
                      <tr key={p.pid}>
                        <td className="py-2 pr-3 tabular ph-text-3">{p.pid}</td>
                        <td className="py-2 pr-3 ph-text truncate max-w-40">{p.name || '-'}</td>
                        <td className="py-2 pr-3 tabular ph-text-2">{p.cpu_percent.toFixed(1)}%</td>
                        <td className="py-2 pr-3 tabular ph-text-2">{p.mem_percent.toFixed(1)}%</td>
                        <td className="py-2 tabular ph-text-2 whitespace-nowrap">{formatBytes(p.rss)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </DetailCard>
          )}

          {detail.ports && detail.ports.length > 0 && (
            <DetailCard title={t('监听端口')}>
              <div className="overflow-x-auto max-h-64 overflow-y-auto">
                <table className="w-full text-left text-xs ph-table">
                  <thead>
                    <tr>
                      <th className="py-2 pr-3">{t('协议')}</th>
                      <th className="py-2 pr-3">{t('端口')}</th>
                      <th className="py-2 pr-3">{t('地址')}</th>
                      <th className="py-2">{t('进程')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.ports.map((p, idx) => (
                      <tr key={`${p.proto}-${p.addr}-${p.port}-${idx}`}>
                        <td className="py-2 pr-3 uppercase ph-text-3">{p.proto}</td>
                        <td className="py-2 pr-3 tabular ph-text">{p.port}</td>
                        <td className="py-2 pr-3 tabular ph-text-2">{p.addr || '*'}</td>
                        <td className="py-2 ph-text-2 truncate max-w-40">
                          {p.process || '-'}
                          {p.pid > 0 ? ` (${p.pid})` : ''}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </DetailCard>
          )}

          {detail.containers && detail.containers.length > 0 && (
            <DetailCard title={t('容器')}>
              <div className="overflow-x-auto max-h-64 overflow-y-auto">
                <table className="w-full text-left text-xs ph-table">
                  <thead>
                    <tr>
                      <th className="py-2 pr-3">{t('容器名')}</th>
                      <th className="py-2 pr-3">{t('镜像')}</th>
                      <th className="py-2 pr-3">{t('状态')}</th>
                      <th className="py-2">{t('描述')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.containers.map((c) => (
                      <tr key={c.id}>
                        <td className="py-2 pr-3 ph-text">{c.name || c.id}</td>
                        <td className="py-2 pr-3 ph-text-2 truncate max-w-40">{c.image}</td>
                        <td className="py-2 pr-3">
                          <Badge tone={c.state === 'running' ? 'success' : 'neutral'}>{c.state}</Badge>
                        </td>
                        <td className="py-2 ph-text-3 truncate max-w-44">{c.status}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </DetailCard>
          )}

          {detail.failed_services && detail.failed_services.length > 0 && (
            <DetailCard title={t('异常服务')}>
              <div className="overflow-x-auto max-h-64 overflow-y-auto">
                <table className="w-full text-left text-xs ph-table">
                  <thead>
                    <tr>
                      <th className="py-2 pr-3">{t('单元')}</th>
                      <th className="py-2 pr-3">{t('状态')}</th>
                      <th className="py-2">{t('描述')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.failed_services.map((svc) => (
                      <tr key={svc.unit}>
                        <td className="py-2 pr-3 ph-text">{svc.unit}</td>
                        <td className="py-2 pr-3">
                          <Badge tone="danger">{svc.sub || svc.state}</Badge>
                        </td>
                        <td className="py-2 ph-text-3 truncate max-w-56">{svc.description}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </DetailCard>
          )}

          {detail.raid && detail.raid.length > 0 && (
            <DetailCard title={t('RAID 状态')}>
              <div className="space-y-2">
                {detail.raid.map((r) => (
                  <div key={r.device} className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="ph-text font-medium">{r.device}</span>
                    <span className="ph-text-2 break-all">{r.status}</span>
                    <Badge tone={r.degraded ? 'danger' : 'success'}>
                      {r.degraded ? t('降级') : t('正常')}
                    </Badge>
                  </div>
                ))}
              </div>
            </DetailCard>
          )}

          {detail.smart && detail.smart.length > 0 && (
            <DetailCard title={t('磁盘健康 (SMART)')}>
              <div className="space-y-2">
                {detail.smart.map((s) => (
                  <div key={s.device} className="flex items-center justify-between gap-2 text-xs">
                    <span className="ph-text font-medium">{s.device}</span>
                    <span className="ph-text-2 flex-1 truncate">{s.health}</span>
                    <Badge tone={s.healthy ? 'success' : 'danger'}>{s.healthy ? t('正常') : t('异常')}</Badge>
                  </div>
                ))}
              </div>
            </DetailCard>
          )}
        </div>
      )}

      {/* Network Latency & Packet Loss Probes */}
      {probes.length > 0 && (
        <div className="space-y-2.5 sm:space-y-3">
          <div className="grid grid-cols-2 sm:flex sm:flex-wrap sm:items-center gap-1.5 sm:gap-2">
            {probes.map((s, idx) => {
              const isHidden = hiddenProbeSet.has(s.target_id)
              const canToggle = probes.length > 1
              const color = PROBE_COLORS[idx % PROBE_COLORS.length]
              return (
                <button
                  key={s.target_id}
                  type="button"
                  disabled={!canToggle}
                  onClick={() => toggleProbeVisibility(s.target_id)}
                  aria-pressed={!isHidden}
                  title={canToggle ? t('点击切换在图表中的显示状态') : undefined}
                  className={`ph-card px-2.5 py-2 sm:px-3 sm:py-1.5 text-left flex flex-col sm:flex-row sm:items-center gap-1 sm:gap-2 text-xs tabular transition-all min-w-0 ${
                    canToggle ? 'cursor-pointer hover:border-[var(--ok-line-2)]' : 'cursor-default'
                  } ${isHidden ? 'opacity-45' : ''}`}
                >
                  <div className="flex items-center gap-1.5 min-w-0">
                    <span
                      className="w-2 h-2 rounded-full shrink-0"
                      style={{ backgroundColor: color }}
                    />
                    <span
                      className={`font-medium ph-text truncate ${isHidden ? 'line-through' : ''}`}
                    >
                      {s.target_name}
                    </span>
                  </div>
                  <div className="flex items-center gap-1.5 sm:gap-2 text-[11px] sm:text-xs pl-3.5 sm:pl-0 min-w-0">
                    <span className="ph-text-2 whitespace-nowrap">
                      {s.avg_latency > 0 ? `${s.avg_latency.toFixed(1)} ms` : '-'}
                    </span>
                    <span
                      className="whitespace-nowrap"
                      style={{
                        color:
                          s.loss_percent > 5
                            ? 'var(--ok-danger-text)'
                            : s.loss_percent > 0
                              ? 'var(--ok-warning-text)'
                              : 'var(--ok-text-3)',
                      }}
                    >
                      {t('丢包')} {s.loss_percent.toFixed(1)}%
                    </span>
                    {s.latest_detail && (
                      <span
                        className="hidden sm:inline ph-text-3 max-w-40 truncate"
                        title={s.latest_detail}
                      >
                        {s.latest_detail}
                      </span>
                    )}
                  </div>
                </button>
              )
            })}
            {hiddenProbeIds.length > 0 && (
              <button
                type="button"
                onClick={() => setHiddenProbeIds([])}
                className="col-span-2 sm:col-span-1 px-2.5 py-1.5 rounded-[var(--ok-r-2)] text-xs text-[var(--ok-accent-deep)] hover:bg-[var(--ok-hover)] transition-colors cursor-pointer whitespace-nowrap text-center"
              >
                {t('全部显示')}
              </button>
            )}
          </div>

          <MetricChart
            title={t('网络延迟与拨测趋势')}
            subtitle={t('毫秒延迟（点击上方地址可切换显隐，断点表示超时 / 丢包）')}
            labels={probeChart.labels}
            yFormatter={(v) => `${v}ms`}
            tooltipFormatter={(v) => `${v.toFixed(1)} ms`}
            series={visibleProbeSeries}
            hideLegend
          />
        </div>
      )}

      {/* Historical charts */}
      <div className="grid grid-cols-1 gap-4">
        <MetricChart
          title={t('CPU 与内存趋势')}
          subtitle={t('百分比使用率')}
          labels={labels}
          yMax={100}
          yFormatter={(v) => `${v}%`}
          tooltipFormatter={(v) => `${v.toFixed(1)}%`}
          series={[
            {
              name: 'CPU',
              color: primaryLine,
              area: true,
              data: points.map((p) => Number(p.cpu_percent.toFixed(2))),
            },
            {
              name: t('内存'),
              color: '#4B6B8A',
              area: true,
              data: points.map((p) => Number(p.mem_percent.toFixed(2))),
            },
          ]}
        />

        <MetricChart
          title={t('网络实时速率')}
          subtitle={t('入站 / 出站吞吐')}
          labels={labels}
          yFormatter={(v) => formatSpeed(v)}
          tooltipFormatter={(v) => formatSpeed(v)}
          series={[
            {
              name: t('下行 (Rx)'),
              color: '#2FBF71',
              area: true,
              data: points.map((p) => p.net_in_speed),
            },
            {
              name: t('上行 (Tx)'),
              color: '#4B6B8A',
              area: true,
              data: points.map((p) => p.net_out_speed),
            },
          ]}
        />

        <MetricChart
          title={t('磁盘 I/O 读写速率')}
          subtitle={t('物理磁盘吞吐')}
          labels={labels}
          yFormatter={(v) => formatSpeed(v)}
          tooltipFormatter={(v) => formatSpeed(v)}
          series={[
            {
              name: t('读取'),
              color: '#3B82F6',
              area: true,
              data: points.map((p) => p.disk_read_speed),
            },
            {
              name: t('写入'),
              color: '#F5A524',
              area: true,
              data: points.map((p) => p.disk_write_speed),
            },
          ]}
        />

        <MetricChart
          title={t('系统负载')}
          subtitle={t('1 / 5 / 15 分钟平均负载')}
          labels={labels}
          yFormatter={(v) => v.toFixed(1)}
          tooltipFormatter={(v) => v.toFixed(2)}
          series={[
            {
              name: t('Load 1m'),
              color: primaryLine,
              data: points.map((p) => Number(p.load1.toFixed(2))),
            },
            {
              name: t('Load 5m'),
              color: '#71717A',
              data: points.map((p) => Number(p.load5.toFixed(2))),
            },
            {
              name: t('Load 15m'),
              color: '#A1A1AA',
              data: points.map((p) => Number(p.load15.toFixed(2))),
            },
          ]}
        />
      </div>
    </div>
  )
}
