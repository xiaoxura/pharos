import { useEffect, useMemo, useRef, useState } from 'react'
import { Select } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { MetricSnapshot, NodeOverview, TimeRange } from '../types'
import { formatChartTime, formatSpeed } from '../utils/format'
import { MetricChart, type ChartSeries } from './MetricChart'
import { Modal } from './Modal'

type CompareMetric = 'cpu' | 'mem' | 'disk' | 'net_in' | 'net_out' | 'load1'

const COLORS = ['#4B6B8A', '#2FBF71', '#F5A524', '#3B82F6', '#9B6BFF', '#F04452', '#14B8A6', '#EC4899']

interface Props {
  open: boolean
  nodes: NodeOverview[]
  onClose: () => void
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

export function CompareModal({ open, nodes, onClose }: Props) {
  const { t } = useI18n()
  const [selected, setSelected] = useState<string[]>([])
  const [metric, setMetric] = useState<CompareMetric>('cpu')
  const [range, setRange] = useState<TimeRange>('24h')
  const [customFrom, setCustomFrom] = useState(() => toLocalInput(Date.now() - 24 * 3600 * 1000))
  const [customTo, setCustomTo] = useState(() => toLocalInput(Date.now()))
  const [data, setData] = useState<Record<string, MetricSnapshot[]>>({})
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const wasOpenRef = useRef(false)
  const nodeIdsKey = useMemo(() => nodes.map((n) => n.id).join(','), [nodes])

  useEffect(() => {
    if (!open) {
      wasOpenRef.current = false
      return
    }
    const idSet = new Set(nodeIdsKey ? nodeIdsKey.split(',') : [])
    const justOpened = !wasOpenRef.current
    wasOpenRef.current = true
    setSelected((prev) => {
      const valid = prev.filter((id) => idSet.has(id))
      if (justOpened && valid.length === 0) {
        return nodes.slice(0, 3).map((n) => n.id)
      }
      // Return previous reference unchanged when no selected node was removed,
      // preventing SSE node updates from re-triggering history fetches every 2s.
      if (valid.length === prev.length) return prev
      return valid
    })
    if (justOpened) {
      setError('')
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, nodeIdsKey])

  const customRange = useMemo(() => {
    if (range !== 'custom') return undefined
    const from = toSec(customFrom) * 1000
    const to = toSec(customTo) * 1000
    if (!from || !to || to <= from) return undefined
    return { from, to }
  }, [range, customFrom, customTo])

  useEffect(() => {
    if (!open || selected.length === 0) {
      setData({})
      return
    }
    if (range === 'custom' && !customRange) {
      setError(t('请选择有效的时间范围'))
      return
    }
    let cancelled = false
    setLoading(true)
    setError('')
    Promise.all(
      selected.map(async (id) => {
        try {
          const res = await api.getNodeMetrics(id, range, customRange)
          return [id, res.points ?? []] as const
        } catch {
          return [id, [] as MetricSnapshot[]] as const
        }
      }),
    )
      .then((pairs) => {
        if (cancelled) return
        const next: Record<string, MetricSnapshot[]> = {}
        for (const [id, pts] of pairs) next[id] = pts
        setData(next)
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, selected, range, customRange, t])

  function toggleNode(id: string) {
    setSelected((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const chart = useMemo(() => {
    const tsSet = new Set<number>()
    for (const id of selected) {
      for (const p of data[id] ?? []) tsSet.add(p.ts)
    }
    const sortedTs = Array.from(tsSet).sort((a, b) => a - b)
    const nodeMap = new Map(nodes.map((n) => [n.id, n]))
    const series: ChartSeries[] = selected.map((id, idx) => {
      const map = new Map<number, number>()
      for (const p of data[id] ?? []) {
        const val =
          metric === 'cpu'
            ? p.cpu_percent
            : metric === 'mem'
              ? p.mem_percent
              : metric === 'disk'
                ? p.disk_percent
                : metric === 'net_in'
                  ? p.net_in_speed
                  : metric === 'net_out'
                    ? p.net_out_speed
                    : p.load1
        map.set(p.ts, Number(val.toFixed(2)))
      }
      return {
        name: nodeMap.get(id)?.name ?? id,
        color: COLORS[idx % COLORS.length],
        data: sortedTs.map((ts) => (map.has(ts) ? (map.get(ts) ?? null) : null)),
      }
    })
    const labelRange = range === 'custom' ? 'custom' : range
    return {
      labels: sortedTs.map((ts) => formatChartTime(ts, labelRange)),
      series,
    }
  }, [selected, data, metric, nodes, range])

  const isPercent = metric === 'cpu' || metric === 'mem' || metric === 'disk'
  const isSpeed = metric === 'net_in' || metric === 'net_out'
  const metricTitle =
    metric === 'cpu'
      ? t('CPU 使用率')
      : metric === 'mem'
        ? t('内存使用率')
        : metric === 'disk'
          ? t('磁盘使用率')
          : metric === 'net_in'
            ? t('下行速率')
            : metric === 'net_out'
              ? t('上行速率')
              : t('负载 1m')

  return (
    <Modal open={open} title={t('节点对比与趋势')} subtitle={t('选择多个节点同图对比历史指标')} maxWidth="xl" onClose={onClose}>
      <div className="space-y-4">
        <div className="space-y-1.5">
          <div className="text-xs ph-text-3">{t('选择节点')}</div>
          <div className="flex flex-wrap gap-1.5 max-h-28 overflow-y-auto">
            {nodes.map((n) => {
              const active = selected.includes(n.id)
              return (
                <button
                  key={n.id}
                  type="button"
                  onClick={() => toggleNode(n.id)}
                  className={`inline-flex items-center gap-1.5 px-2.5 h-7 rounded-full text-xs border transition-colors cursor-pointer ${
                    active
                      ? 'bg-[var(--ok-inverse)] text-[var(--ok-on-inverse)] border-transparent'
                      : 'ph-border ph-text-2 hover:bg-[var(--ok-hover)]'
                  }`}
                >
                  <span
                    className="w-1.5 h-1.5 rounded-full"
                    style={{ backgroundColor: n.online ? 'var(--ok-success)' : 'var(--ok-text-3)' }}
                  />
                  {n.name}
                </button>
              )
            })}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <Select
            size="sm"
            value={metric}
            onChange={(v) => setMetric(v as CompareMetric)}
            options={[
              { value: 'cpu', label: t('CPU 使用率') },
              { value: 'mem', label: t('内存使用率') },
              { value: 'disk', label: t('磁盘使用率') },
              { value: 'net_in', label: t('下行速率') },
              { value: 'net_out', label: t('上行速率') },
              { value: 'load1', label: t('负载 1m') },
            ]}
          />
          <div className="overflow-x-auto">
            <div className="inline-flex rounded-full border ph-border p-0.5 gap-0.5">
              {(
                [
                  ['1h', t('1 小时')],
                  ['6h', t('6 小时')],
                  ['24h', t('24 小时')],
                  ['7d', t('7 天')],
                  ['30d', t('30 天')],
                  ['custom', t('自定义')],
                ] as [TimeRange, string][]
              ).map(([val, label]) => (
                <button
                  key={val}
                  type="button"
                  onClick={() => setRange(val)}
                  className={`px-2.5 h-7 rounded-full text-xs whitespace-nowrap transition-colors cursor-pointer ${
                    range === val
                      ? 'bg-[var(--ok-inverse)] text-[var(--ok-on-inverse)] font-medium'
                      : 'ph-text-2 hover:bg-[var(--ok-hover)]'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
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
          </div>
        )}

        {selected.length === 0 ? (
          <div className="py-10 text-center text-xs ph-text-3">{t('请选择至少一个节点')}</div>
        ) : error ? (
          <div className="py-6 text-center text-xs" style={{ color: 'var(--ok-danger-text)' }}>{error}</div>
        ) : (
          <MetricChart
            title={metricTitle}
            subtitle={loading ? t('加载中...') : t('多节点历史趋势对比')}
            labels={chart.labels}
            height={280}
            series={chart.series}
            yMax={isPercent ? 100 : undefined}
            yFormatter={(v) => (isPercent ? `${v}%` : isSpeed ? formatSpeed(v) : v.toFixed(1))}
            tooltipFormatter={(v) => (isPercent ? `${v.toFixed(1)}%` : isSpeed ? formatSpeed(v) : v.toFixed(2))}
          />
        )}
      </div>
    </Modal>
  )
}
