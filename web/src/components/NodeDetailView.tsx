import { useCallback, useEffect, useMemo, useState } from 'react'
import { ArrowLeft, Copy, Lock, Pencil, RefreshCw, Terminal, Thermometer } from 'lucide-react'
import { Badge, Button, Progress, Segmented, toast, useOink } from 'oink-ui'
import { api } from '../api'
import type { MetricSnapshot, NodeOverview, ProbeSeries, TimeRange } from '../types'
import {
  daysUntil,
  expiryDaysLeft,
  formatBytes,
  formatChartTime,
  formatDateShort,
  formatFullDate,
  formatPercent,
  formatSpeed,
  formatUptime,
  trafficModeLabel,
} from '../utils/format'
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

export function NodeDetailView({
  node,
  isAdmin = false,
  onBack,
  onQuickEdit,
  onQuickDeploy,
}: Props) {
  const { resolvedTheme } = useOink()
  const isDark = resolvedTheme === 'dark'
  const [range, setRange] = useState<TimeRange>('1h')
  const [points, setPoints] = useState<MetricSnapshot[]>([])
  const [probes, setProbes] = useState<ProbeSeries[]>([])
  const [loading, setLoading] = useState(true)

  function copyIP(ip: string) {
    void navigator.clipboard.writeText(ip)
    toast.success(`已复制 IP：${ip}`)
  }

  const loadMetrics = useCallback(async () => {
    setLoading(true)
    try {
      const [mRes, pRes] = await Promise.all([
        api.getNodeMetrics(node.id, range),
        api.getNodeProbes(node.id, range).catch(() => ({ series: [] as ProbeSeries[] })),
      ])
      setPoints(mRes.points ?? [])
      setProbes(pRes.series ?? [])
    } catch {
      // Keep last known series
    } finally {
      setLoading(false)
    }
  }, [node.id, range])

  useEffect(() => {
    void loadMetrics()
    const timer = window.setInterval(() => {
      void loadMetrics()
    }, 15000)
    return () => window.clearInterval(timer)
  }, [loadMetrics])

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

  const hi = node.host_info
  const latest = node.latest
  const expDays = isAdmin ? expiryDaysLeft(node.billing?.expires_at) : null
  const primaryLine = isDark ? '#E4E4E7' : '#1B1C22'

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex items-start gap-3">
          <Button type="button" variant="outline" size="sm" onClick={onBack}>
            <ArrowLeft className="w-3.5 h-3.5" />
            返回
          </Button>
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <span
                className="w-2 h-2 rounded-full shrink-0"
                style={{
                  backgroundColor: node.online ? 'var(--ok-success)' : 'var(--ok-text-3)',
                }}
              />
              <h2 className="text-lg font-medium ph-text">{node.name}</h2>
              <RegionBadge code={node.region} showName />
              {node.group_name && <Badge tone="neutral">{node.group_name}</Badge>}
            </div>
            <p className="text-xs ph-text-2 mt-1">
              {hi
                ? [
                    isAdmin ? hi.hostname : '',
                    `${hi.platform || hi.os} ${hi.platform_version} (${hi.arch})`.trim(),
                  ]
                    .filter(Boolean)
                    .join(' · ')
                : '等待节点上报主机信息'}
            </p>
            {isAdmin && (hi?.public_ipv4 || hi?.public_ipv6 || expDays !== null) && (
              <div className="flex flex-wrap items-center gap-2 mt-2">
                {(hi?.public_ipv4 || hi?.public_ipv6) && (
                  <>
                    <span className="inline-flex items-center gap-1 text-[11px] ph-text-3">
                      <Lock className="w-3 h-3" />
                      公网 IP
                    </span>
                    {hi.public_ipv4 && (
                      <button
                        type="button"
                        onClick={() => copyIP(hi.public_ipv4!)}
                        className="inline-flex items-center gap-1.5 text-[11px] px-2.5 py-0.5 rounded-full bg-[var(--ok-fill)] hover:bg-[var(--ok-fill-hover)] ph-text-2 tabular transition-colors cursor-pointer"
                        title="点击复制 IPv4"
                      >
                        <span>{hi.public_ipv4}</span>
                        <Copy className="w-3 h-3 ph-text-3" />
                      </button>
                    )}
                    {hi.public_ipv6 && (
                      <button
                        type="button"
                        onClick={() => copyIP(hi.public_ipv6!)}
                        className="inline-flex items-center gap-1.5 text-[11px] px-2.5 py-0.5 rounded-full bg-[var(--ok-fill)] hover:bg-[var(--ok-fill-hover)] ph-text-2 tabular transition-colors cursor-pointer"
                        title="点击复制 IPv6"
                      >
                        <span>{hi.public_ipv6}</span>
                        <Copy className="w-3 h-3 ph-text-3" />
                      </button>
                    )}
                  </>
                )}
                {expDays !== null && (
                  <Badge
                    tone={expDays <= 0 ? 'danger' : expDays <= 7 ? 'warning' : 'neutral'}
                  >
                    {expDays <= 0
                      ? `已到期 (${formatFullDate(node.billing?.expires_at)})`
                      : `剩余 ${expDays} 天到期 (${formatFullDate(node.billing?.expires_at)})`}
                  </Badge>
                )}
              </div>
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {isAdmin && (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onQuickDeploy?.(node.id)}
              >
                <Terminal className="w-3.5 h-3.5" />
                接入
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onQuickEdit?.(node.id)}
              >
                <Pencil className="w-3.5 h-3.5" />
                编辑配额
              </Button>
            </>
          )}
          <Segmented
            size="sm"
            value={range}
            onChange={(v) => setRange(v)}
            options={[
              { value: '1h', label: '1 小时' },
              { value: '6h', label: '6 小时' },
              { value: '24h', label: '24 小时' },
              { value: '7d', label: '7 天' },
            ]}
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            iconOnly
            onClick={() => void loadMetrics()}
            aria-label="刷新"
            title="刷新"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </Button>
        </div>
      </div>

      {/* Hardware & live specs summary */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3.5">
        <div className="ph-card p-4">
          <div className="text-xs ph-text-3">CPU</div>
          <div className="text-lg font-medium ph-text tabular mt-1">
            {formatPercent(latest?.cpu_percent)}
          </div>
          <div className="text-[11px] ph-text-3 truncate mt-1" title={hi?.cpu_model}>
            {hi?.cpu_cores ? `${hi.cpu_cores} 核 · ${hi.cpu_model || '-'}` : '-'}
          </div>
        </div>

        <div className="ph-card p-4">
          <div className="text-xs ph-text-3">内存</div>
          <div className="text-lg font-medium ph-text tabular mt-1">
            {formatPercent(latest?.mem_percent)}
          </div>
          <div className="text-[11px] ph-text-3 tabular mt-1">
            {formatBytes(latest?.mem_used)} / {formatBytes(latest?.mem_total || hi?.mem_total)}
          </div>
        </div>

        <div className="ph-card p-4">
          <div className="text-xs ph-text-3">磁盘</div>
          <div className="text-lg font-medium ph-text tabular mt-1">
            {formatPercent(latest?.disk_percent)}
          </div>
          <div className="text-[11px] ph-text-3 tabular mt-1">
            {formatBytes(latest?.disk_used)} / {formatBytes(latest?.disk_total || hi?.disk_total)}
          </div>
        </div>

        <div className="ph-card p-4">
          <div className="text-xs ph-text-3">运行时间 / 负载</div>
          <div className="text-lg font-medium ph-text tabular mt-1">
            {formatUptime(latest?.uptime)}
          </div>
          <div className="text-[11px] ph-text-3 tabular mt-1">
            Load{' '}
            {latest
              ? `${latest.load1.toFixed(2)} / ${latest.load5.toFixed(2)} / ${latest.load15.toFixed(2)}`
              : '-'}
          </div>
        </div>
      </div>

      {/* Billing cycle traffic quota card */}
      {node.traffic && (
        <div className="ph-card p-5 space-y-3.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <h3 className="text-sm font-medium ph-text">周期流量统计</h3>
              <Badge tone="neutral">{trafficModeLabel(node.traffic.mode)}</Badge>
            </div>
            <div className="text-xs ph-text-2 tabular">
              每月 {node.traffic.reset_day} 日重置 · 下次 {formatDateShort(node.traffic.next_reset_at)}
              （剩余 {daysUntil(node.traffic.next_reset_at)} 天）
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
                  剩余{' '}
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
                label="月流量使用率"
              />
            </div>
          ) : (
            <div className="text-base font-medium ph-text tabular">
              {formatBytes(node.traffic.used_total)}
              <span className="text-xs font-normal ph-text-3 ml-1.5">不限流量</span>
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-3 pt-2.5 border-t ph-border text-xs ph-text-2 tabular">
            <div className="flex flex-wrap items-center gap-x-5 gap-y-1">
              <span>本周期入站 ↓ {formatBytes(node.traffic.used_in)}</span>
              <span>本周期出站 ↑ {formatBytes(node.traffic.used_out)}</span>
              {node.traffic.offset_bytes !== 0 && (
                <span className="ph-text-3">
                  含校准偏移 {node.traffic.offset_bytes > 0 ? '+' : '-'}
                  {formatBytes(Math.abs(node.traffic.offset_bytes))}
                </span>
              )}
            </div>
            <span className="ph-text-3">
              开机累计 ↓ {formatBytes(latest?.net_in_total)} / ↑ {formatBytes(latest?.net_out_total)}
            </span>
          </div>
        </div>
      )}

      {/* Live network, disk I/O & temperature bar */}
      <div className="ph-card px-5 py-3.5 flex flex-wrap items-center justify-between gap-4 text-xs">
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 tabular">
          <span>
            <span className="ph-text-3 mr-1.5">实时下行</span>
            <strong className="font-medium ph-text">{formatSpeed(latest?.net_in_speed)}</strong>
          </span>
          <span>
            <span className="ph-text-3 mr-1.5">实时上行</span>
            <strong className="font-medium ph-text">{formatSpeed(latest?.net_out_speed)}</strong>
          </span>
          <span>
            <span className="ph-text-3 mr-1.5">磁盘 I/O</span>
            <span className="ph-text-2">
              读 {formatSpeed(latest?.disk_read_speed)} / 写 {formatSpeed(latest?.disk_write_speed)}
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
          <span>进程 {latest?.process_count ?? 0}</span>
          {hi?.kernel_version && <span className="hidden sm:inline">Kernel {hi.kernel_version}</span>}
        </div>
      </div>

      {/* Network Latency & Packet Loss Probes */}
      {probes.length > 0 && (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            {probes.map((s, idx) => (
              <div
                key={s.target_id}
                className="ph-card px-3 py-1.5 flex items-center gap-2 text-xs tabular"
              >
                <span
                  className="w-2 h-2 rounded-full shrink-0"
                  style={{ backgroundColor: PROBE_COLORS[idx % PROBE_COLORS.length] }}
                />
                <span className="font-medium ph-text">{s.target_name}</span>
                <span className="ph-text-2">
                  {s.avg_latency > 0 ? `${s.avg_latency.toFixed(1)} ms` : '-'}
                </span>
                <span
                  style={{
                    color:
                      s.loss_percent > 5
                        ? 'var(--ok-danger-text)'
                        : s.loss_percent > 0
                          ? 'var(--ok-warning-text)'
                          : 'var(--ok-text-3)',
                  }}
                >
                  丢包 {s.loss_percent.toFixed(1)}%
                </span>
              </div>
            ))}
          </div>

          <MetricChart
            title="网络延迟与拨测趋势"
            subtitle="毫秒延迟（断点表示超时 / 丢包）"
            labels={probeChart.labels}
            yFormatter={(v) => `${v}ms`}
            tooltipFormatter={(v) => `${v.toFixed(1)} ms`}
            series={probeChart.series}
          />
        </div>
      )}

      {/* Historical charts */}
      <div className="grid grid-cols-1 gap-4">
        <MetricChart
          title="CPU 与内存趋势"
          subtitle="百分比使用率"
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
              name: '内存',
              color: '#4B6B8A',
              area: true,
              data: points.map((p) => Number(p.mem_percent.toFixed(2))),
            },
          ]}
        />

        <MetricChart
          title="网络实时速率"
          subtitle="入站 / 出站吞吐"
          labels={labels}
          yFormatter={(v) => formatSpeed(v)}
          tooltipFormatter={(v) => formatSpeed(v)}
          series={[
            {
              name: '下行 (Rx)',
              color: '#2FBF71',
              area: true,
              data: points.map((p) => p.net_in_speed),
            },
            {
              name: '上行 (Tx)',
              color: '#4B6B8A',
              area: true,
              data: points.map((p) => p.net_out_speed),
            },
          ]}
        />

        <MetricChart
          title="磁盘 I/O 读写速率"
          subtitle="物理磁盘吞吐"
          labels={labels}
          yFormatter={(v) => formatSpeed(v)}
          tooltipFormatter={(v) => formatSpeed(v)}
          series={[
            {
              name: '读取',
              color: '#3B82F6',
              area: true,
              data: points.map((p) => p.disk_read_speed),
            },
            {
              name: '写入',
              color: '#F5A524',
              area: true,
              data: points.map((p) => p.disk_write_speed),
            },
          ]}
        />

        <MetricChart
          title="系统负载"
          subtitle="1 / 5 / 15 分钟平均负载"
          labels={labels}
          yFormatter={(v) => v.toFixed(1)}
          tooltipFormatter={(v) => v.toFixed(2)}
          series={[
            {
              name: 'Load 1m',
              color: primaryLine,
              data: points.map((p) => Number(p.load1.toFixed(2))),
            },
            {
              name: 'Load 5m',
              color: '#71717A',
              data: points.map((p) => Number(p.load5.toFixed(2))),
            },
            {
              name: 'Load 15m',
              color: '#A1A1AA',
              data: points.map((p) => Number(p.load15.toFixed(2))),
            },
          ]}
        />
      </div>
    </div>
  )
}
