import { useCallback, useEffect, useMemo, useState } from 'react'
import { ArrowLeft, Pencil, RefreshCw, Terminal } from 'lucide-react'
import { api } from '../api'
import type { MetricSnapshot, NodeOverview, TimeRange } from '../types'
import {
  barTone,
  daysUntil,
  formatBytes,
  formatChartTime,
  formatDateShort,
  formatPercent,
  formatSpeed,
  formatUptime,
  trafficModeLabel,
} from '../utils/format'
import { MetricChart } from './MetricChart'

interface Props {
  node: NodeOverview
  isAdmin?: boolean
  onBack: () => void
  onQuickEdit?: (nodeId: string) => void
  onQuickDeploy?: (nodeId: string) => void
}

const RANGES: { value: TimeRange; label: string }[] = [
  { value: '1h', label: '1 小时' },
  { value: '6h', label: '6 小时' },
  { value: '24h', label: '24 小时' },
  { value: '7d', label: '7 天' },
]

export function NodeDetailView({
  node,
  isAdmin = false,
  onBack,
  onQuickEdit,
  onQuickDeploy,
}: Props) {
  const [range, setRange] = useState<TimeRange>('1h')
  const [points, setPoints] = useState<MetricSnapshot[]>([])
  const [loading, setLoading] = useState(true)

  const loadMetrics = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.getNodeMetrics(node.id, range)
      setPoints(res.points ?? [])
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

  const hi = node.host_info
  const latest = node.latest

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-lg border border-zinc-200 bg-white text-xs font-medium text-zinc-700 hover:bg-zinc-50 transition-colors cursor-pointer"
          >
            <ArrowLeft className="w-3.5 h-3.5" />
            返回
          </button>
          <div>
            <div className="flex items-center gap-2">
              <span
                className={`w-2 h-2 rounded-full ${
                  node.online ? 'bg-emerald-500' : 'bg-zinc-300'
                }`}
              />
              <h2 className="text-lg font-semibold text-zinc-900">{node.name}</h2>
              {node.region && (
                <span className="text-[11px] px-2 py-0.5 rounded-md bg-zinc-100 text-zinc-600">
                  {node.region}
                </span>
              )}
              {node.group_name && (
                <span className="text-[11px] px-2 py-0.5 rounded-md border border-zinc-200 text-zinc-500">
                  {node.group_name}
                </span>
              )}
            </div>
            <p className="text-xs text-zinc-500 mt-0.5">
              {hi
                ? `${hi.hostname} · ${hi.platform || hi.os} ${hi.platform_version} (${hi.arch})`
                : '等待节点上报主机信息'}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {isAdmin && (
            <>
              <button
                type="button"
                onClick={() => onQuickDeploy?.(node.id)}
                className="h-8 px-2.5 inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white text-xs font-medium text-zinc-700 hover:bg-zinc-50 transition-colors cursor-pointer"
              >
                <Terminal className="w-3.5 h-3.5" />
                接入
              </button>
              <button
                type="button"
                onClick={() => onQuickEdit?.(node.id)}
                className="h-8 px-2.5 inline-flex items-center gap-1.5 rounded-lg border border-zinc-200 bg-white text-xs font-medium text-zinc-700 hover:bg-zinc-50 transition-colors cursor-pointer"
              >
                <Pencil className="w-3.5 h-3.5" />
                编辑配额
              </button>
            </>
          )}
          <div className="inline-flex rounded-lg border border-zinc-200 bg-white p-0.5">
            {RANGES.map((r) => (
              <button
                key={r.value}
                type="button"
                onClick={() => setRange(r.value)}
                className={`px-2.5 py-1 text-xs rounded-md transition-colors cursor-pointer ${
                  range === r.value
                    ? 'bg-zinc-900 text-white font-medium'
                    : 'text-zinc-600 hover:text-zinc-900'
                }`}
              >
                {r.label}
              </button>
            ))}
          </div>
          <button
            type="button"
            onClick={() => void loadMetrics()}
            className="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-zinc-200 bg-white text-zinc-600 hover:text-zinc-900 transition-colors cursor-pointer"
            title="刷新"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Hardware & live specs summary */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div className="bg-white border border-zinc-200 rounded-xl p-4">
          <div className="text-xs text-zinc-500">CPU</div>
          <div className="text-lg font-semibold text-zinc-900 tabular mt-1">
            {formatPercent(latest?.cpu_percent)}
          </div>
          <div className="text-[11px] text-zinc-400 truncate mt-1" title={hi?.cpu_model}>
            {hi?.cpu_cores ? `${hi.cpu_cores} 核 · ${hi.cpu_model || '-'}` : '-'}
          </div>
        </div>

        <div className="bg-white border border-zinc-200 rounded-xl p-4">
          <div className="text-xs text-zinc-500">内存</div>
          <div className="text-lg font-semibold text-zinc-900 tabular mt-1">
            {formatPercent(latest?.mem_percent)}
          </div>
          <div className="text-[11px] text-zinc-400 tabular mt-1">
            {formatBytes(latest?.mem_used)} / {formatBytes(latest?.mem_total || hi?.mem_total)}
          </div>
        </div>

        <div className="bg-white border border-zinc-200 rounded-xl p-4">
          <div className="text-xs text-zinc-500">磁盘</div>
          <div className="text-lg font-semibold text-zinc-900 tabular mt-1">
            {formatPercent(latest?.disk_percent)}
          </div>
          <div className="text-[11px] text-zinc-400 tabular mt-1">
            {formatBytes(latest?.disk_used)} / {formatBytes(latest?.disk_total || hi?.disk_total)}
          </div>
        </div>

        <div className="bg-white border border-zinc-200 rounded-xl p-4">
          <div className="text-xs text-zinc-500">运行时间 / 负载</div>
          <div className="text-lg font-semibold text-zinc-900 tabular mt-1">
            {formatUptime(latest?.uptime)}
          </div>
          <div className="text-[11px] text-zinc-400 tabular mt-1">
            Load {latest ? `${latest.load1.toFixed(2)} / ${latest.load5.toFixed(2)} / ${latest.load15.toFixed(2)}` : '-'}
          </div>
        </div>
      </div>

      {/* Billing cycle traffic quota card */}
      {node.traffic && (
        <div className="bg-white border border-zinc-200 rounded-xl p-5 space-y-3.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <h3 className="text-sm font-medium text-zinc-900">周期流量统计</h3>
              <span className="text-[11px] px-2 py-0.5 rounded-md bg-zinc-100 text-zinc-600">
                {trafficModeLabel(node.traffic.mode)}
              </span>
            </div>
            <div className="text-xs text-zinc-500 tabular">
              每月 {node.traffic.reset_day} 日重置 · 下次 {formatDateShort(node.traffic.next_reset_at)}
              （剩余 {daysUntil(node.traffic.next_reset_at)} 天）
            </div>
          </div>

          {node.traffic.limit_bytes > 0 ? (
            <div className="space-y-2">
              <div className="flex flex-wrap items-baseline justify-between gap-2 tabular">
                <div className="text-base font-semibold text-zinc-900">
                  {formatBytes(node.traffic.used_total)}
                  <span className="text-sm font-normal text-zinc-400">
                    {' '}
                    / {formatBytes(node.traffic.limit_bytes)}
                  </span>
                </div>
                <div className="text-xs text-zinc-500">
                  剩余 <strong className="text-zinc-900 font-medium">{formatBytes(node.traffic.remaining_bytes)}</strong>
                  <span className="ml-2 font-medium text-zinc-900">
                    {node.traffic.used_percent.toFixed(1)}%
                  </span>
                </div>
              </div>
              <div className="h-2 rounded-full bg-zinc-100 overflow-hidden">
                <div
                  className={`h-full rounded-full transition-all duration-300 ${barTone(
                    node.traffic.used_percent,
                  )}`}
                  style={{
                    width: `${Math.min(100, Math.max(0, node.traffic.used_percent))}%`,
                  }}
                />
              </div>
            </div>
          ) : (
            <div className="text-base font-semibold text-zinc-900 tabular">
              {formatBytes(node.traffic.used_total)}
              <span className="text-xs font-normal text-zinc-400 ml-1.5">不限流量</span>
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1 border-t border-zinc-100 text-xs text-zinc-500 tabular">
            <div className="flex flex-wrap items-center gap-x-5 gap-y-1">
              <span>本周期入站 ↓ {formatBytes(node.traffic.used_in)}</span>
              <span>本周期出站 ↑ {formatBytes(node.traffic.used_out)}</span>
              {node.traffic.offset_bytes !== 0 && (
                <span className="text-zinc-400">
                  含校准偏移 {node.traffic.offset_bytes > 0 ? '+' : '-'}
                  {formatBytes(Math.abs(node.traffic.offset_bytes))}
                </span>
              )}
            </div>
            <span className="text-zinc-400">
              开机累计 ↓ {formatBytes(latest?.net_in_total)} / ↑ {formatBytes(latest?.net_out_total)}
            </span>
          </div>
        </div>
      )}

      {/* Live network & connection bar */}
      <div className="bg-white border border-zinc-200 rounded-xl px-5 py-3.5 flex flex-wrap items-center justify-between gap-4 text-xs">
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 tabular">
          <span>
            <span className="text-zinc-400 mr-1.5">实时下行</span>
            <strong className="font-medium text-zinc-900">{formatSpeed(latest?.net_in_speed)}</strong>
          </span>
          <span>
            <span className="text-zinc-400 mr-1.5">实时上行</span>
            <strong className="font-medium text-zinc-900">{formatSpeed(latest?.net_out_speed)}</strong>
          </span>
          <span>
            <span className="text-zinc-400 mr-1.5">累计流量</span>
            <span className="text-zinc-700">
              ↓ {formatBytes(latest?.net_in_total)} / ↑ {formatBytes(latest?.net_out_total)}
            </span>
          </span>
        </div>
        <div className="flex items-center gap-4 text-zinc-500 tabular">
          <span>TCP {latest?.tcp_conn_count ?? 0}</span>
          <span>UDP {latest?.udp_conn_count ?? 0}</span>
          <span>进程 {latest?.process_count ?? 0}</span>
          {hi?.kernel_version && <span className="hidden sm:inline">Kernel {hi.kernel_version}</span>}
        </div>
      </div>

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
              color: '#18181b',
              area: true,
              data: points.map((p) => Number(p.cpu_percent.toFixed(2))),
            },
            {
              name: '内存',
              color: '#0ea5e9',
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
              color: '#10b981',
              area: true,
              data: points.map((p) => p.net_in_speed),
            },
            {
              name: '上行 (Tx)',
              color: '#6366f1',
              area: true,
              data: points.map((p) => p.net_out_speed),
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
              color: '#18181b',
              data: points.map((p) => Number(p.load1.toFixed(2))),
            },
            {
              name: 'Load 5m',
              color: '#71717a',
              data: points.map((p) => Number(p.load5.toFixed(2))),
            },
            {
              name: 'Load 15m',
              color: '#a1a1aa',
              data: points.map((p) => Number(p.load15.toFixed(2))),
            },
          ]}
        />
      </div>
    </div>
  )
}
