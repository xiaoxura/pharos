import { useEffect, useMemo, useRef, useState } from 'react'
import * as echarts from 'echarts/core'
import { LineChart, type LineSeriesOption } from 'echarts/charts'
import {
  GridComponent,
  TooltipComponent,
  type GridComponentOption,
  type TooltipComponentOption,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { useOink } from 'oink-ui'
import { useI18n } from '../i18n'

echarts.use([LineChart, GridComponent, TooltipComponent, CanvasRenderer])

type ECOption = echarts.ComposeOption<
  LineSeriesOption | GridComponentOption | TooltipComponentOption
>

function escapeHTML(raw: unknown): string {
  return String(raw ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}

function safeColor(raw: unknown): string {
  const s = String(raw ?? '').trim()
  return /^#[0-9a-fA-F]{3,8}$/.test(s) ? s : '#4B6B8A'
}

export interface ChartSeries {
  name: string
  data: (number | null)[]
  color: string
  area?: boolean
}

interface Props {
  title: string
  subtitle?: string
  labels: string[]
  series: ChartSeries[]
  yMax?: number
  yFormatter?: (val: number) => string
  tooltipFormatter?: (val: number) => string
  height?: number
  hideLegend?: boolean
}

export function MetricChart({
  title,
  subtitle,
  labels,
  series,
  yMax,
  yFormatter,
  tooltipFormatter,
  height = 220,
  hideLegend = false,
}: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const chartRef = useRef<echarts.ECharts | null>(null)
  const { resolvedTheme } = useOink()
  const { t } = useI18n()
  const isDark = resolvedTheme === 'dark'
  const [isCompact, setIsCompact] = useState(false)
  const [hiddenNames, setHiddenNames] = useState<string[]>([])

  // Drop stale hidden names when series list changes
  const seriesNamesKey = series.map((s) => s.name).join('\0')
  useEffect(() => {
    const valid = new Set(series.map((s) => s.name))
    setHiddenNames((prev) => {
      const next = prev.filter((n) => valid.has(n))
      return next.length === prev.length ? prev : next
    })
  }, [seriesNamesKey, series])

  const hiddenSet = useMemo(() => new Set(hiddenNames), [hiddenNames])
  const visibleSeries = useMemo(() => {
    const kept = series.filter((s) => !hiddenSet.has(s.name))
    return kept.length > 0 ? kept : series
  }, [series, hiddenSet])

  function toggleSeries(name: string) {
    if (series.length <= 1) return
    setHiddenNames((prev) => {
      if (prev.includes(name)) {
        return prev.filter((n) => n !== name)
      }
      // Keep at least one series visible
      if (prev.length + 1 >= series.length) {
        return prev
      }
      return [...prev, name]
    })
  }

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const chart = echarts.init(el)
    chartRef.current = chart
    setIsCompact(el.clientWidth > 0 && el.clientWidth < 520)

    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width ?? el.clientWidth
      setIsCompact(w > 0 && w < 520)
      chart.resize()
    })
    ro.observe(el)

    return () => {
      ro.disconnect()
      chart.dispose()
      chartRef.current = null
    }
  }, [])

  useEffect(() => {
    const chart = chartRef.current
    if (!chart) return

    const axisLineColor = isDark ? 'rgba(244,244,246,0.12)' : 'rgba(27,28,34,0.09)'
    const splitLineColor = isDark ? 'rgba(244,244,246,0.07)' : 'rgba(27,28,34,0.055)'
    const labelColor = isDark ? '#989AA4' : '#5F606A'
    const tooltipBg = isDark ? 'rgba(34,33,30,0.95)' : 'rgba(27,28,34,0.94)'
    const lossLabel = t('丢包')
    const sparsePoints = labels.length > 0 && labels.length <= 16

    const option: ECOption = {
      animation: false,
      textStyle: {
        fontFamily: '"Maple Mono NF CN", ui-monospace, monospace',
      },
      grid: {
        top: 12,
        right: isCompact ? 8 : 14,
        bottom: 6,
        left: isCompact ? 4 : 8,
        containLabel: true,
      },
      tooltip: {
        trigger: 'axis',
        confine: true,
        backgroundColor: tooltipBg,
        borderColor: isDark ? 'rgba(255,255,255,0.12)' : 'transparent',
        borderWidth: isDark ? 1 : 0,
        padding: isCompact ? [6, 8] : [8, 10],
        textStyle: {
          color: '#F4F4F6',
          fontSize: isCompact ? 11 : 12,
        },
        formatter: (params: unknown) => {
          const items = Array.isArray(params) ? params : []
          if (items.length === 0) return ''
          const header = `<div style="color:#989AA4;margin-bottom:4px;font-size:10px">${escapeHTML(items[0].axisValue)}</div>`
          const useTwoCols = !isCompact && items.length >= 7
          const rows = items
            .map((p: { color: string; seriesName: string; value: number | null }) => {
              const formatted =
                p.value === null || p.value === undefined || Number.isNaN(p.value)
                  ? lossLabel
                  : tooltipFormatter
                    ? tooltipFormatter(p.value)
                    : String(p.value)
              return `<div style="display:flex;align-items:center;justify-content:space-between;gap:${isCompact ? 10 : 14}px;line-height:1.45">
                <span style="display:inline-flex;align-items:center;gap:5px;min-width:0">
                  <span style="width:6px;height:6px;border-radius:99px;background:${safeColor(p.color)};display:inline-block;flex-shrink:0"></span>
                  <span style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:${isCompact ? 110 : 140}px">${escapeHTML(p.seriesName)}</span>
                </span>
                <strong style="font-variant-numeric:tabular-nums;white-space:nowrap">${escapeHTML(formatted)}</strong>
              </div>`
            })
            .join('')
          const body = useTwoCols
            ? `<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));column-gap:16px;row-gap:2px">${rows}</div>`
            : rows
          return header + body
        },
      },
      xAxis: {
        type: 'category',
        data: labels,
        boundaryGap: false,
        axisLine: { lineStyle: { color: axisLineColor } },
        axisTick: { show: false },
        axisLabel: {
          color: labelColor,
          fontSize: isCompact ? 10 : 11,
          hideOverlap: true,
          showMinLabel: true,
          showMaxLabel: true,
          margin: 8,
        },
      },
      yAxis: {
        type: 'value',
        min: 0,
        max: yMax,
        splitNumber: isCompact ? 3 : 4,
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { lineStyle: { color: splitLineColor } },
        axisLabel: {
          color: labelColor,
          fontSize: isCompact ? 10 : 11,
          formatter: (val: number) => (yFormatter ? yFormatter(val) : String(val)),
        },
      },
      series: visibleSeries.map((s) => ({
        name: s.name,
        type: 'line',
        data: s.data,
        showSymbol: sparsePoints,
        symbol: 'circle',
        symbolSize: isCompact ? 4 : 5,
        smooth: false,
        connectNulls: false,
        lineStyle: { width: isCompact ? 1.5 : 1.75, color: s.color },
        itemStyle: { color: s.color },
        areaStyle: s.area
          ? {
              color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
                { offset: 0, color: `${s.color}${isDark ? '33' : '22'}` },
                { offset: 1, color: `${s.color}02` },
              ]),
            }
          : undefined,
      })),
    }

    chart.setOption(option, true)
  }, [labels, visibleSeries, yMax, yFormatter, tooltipFormatter, isDark, isCompact, t])

  const scrollableLegend = series.length > 4

  return (
    <div className="ph-card p-3.5 sm:p-5">
      <div className="flex flex-col sm:flex-row sm:flex-wrap sm:items-center sm:justify-between gap-2 sm:gap-3 mb-2.5 sm:mb-3">
        <div className="min-w-0">
          <h3 className="text-sm font-medium ph-text">{title}</h3>
          {subtitle && <p className="text-xs ph-text-3 mt-0.5">{subtitle}</p>}
        </div>
        {!hideLegend && series.length > 0 && (
          <div
            className={`flex items-center gap-x-3 gap-y-1.5 text-xs ph-text-2 ${
              scrollableLegend
                ? 'flex-nowrap overflow-x-auto pb-1 -mx-0.5 px-0.5 sm:flex-wrap sm:overflow-visible sm:pb-0'
                : 'flex-wrap'
            }`}
          >
            {series.map((s) => {
              const isHidden = hiddenSet.has(s.name)
              const canToggle = series.length > 1
              return (
                <button
                  key={s.name}
                  type="button"
                  disabled={!canToggle}
                  onClick={() => toggleSeries(s.name)}
                  aria-pressed={!isHidden}
                  className={`inline-flex items-center gap-1.5 shrink-0 transition-opacity ${
                    canToggle ? 'cursor-pointer hover:text-[var(--ok-text)]' : 'cursor-default'
                  } ${isHidden ? 'opacity-40 line-through' : ''}`}
                >
                  <span
                    className="w-2 h-2 rounded-full shrink-0"
                    style={{ backgroundColor: s.color }}
                  />
                  <span className="whitespace-nowrap">{s.name}</span>
                </button>
              )
            })}
            {hiddenNames.length > 0 && (
              <button
                type="button"
                onClick={() => setHiddenNames([])}
                className="text-[11px] text-[var(--ok-accent-deep)] hover:underline shrink-0 whitespace-nowrap cursor-pointer"
              >
                {t('全部显示')}
              </button>
            )}
          </div>
        )}
      </div>

      <div className="relative w-full" style={{ height }}>
        <div
          ref={containerRef}
          style={{ height }}
          className={`w-full ${labels.length === 0 ? 'invisible' : ''}`}
        />
        {labels.length === 0 && (
          <div className="absolute inset-0 flex items-center justify-center text-xs ph-text-3">
            {t('暂无历史数据，等待探针上报...')}
          </div>
        )}
      </div>
    </div>
  )
}
