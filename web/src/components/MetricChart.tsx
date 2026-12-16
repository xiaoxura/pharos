import { useEffect, useRef } from 'react'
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
}: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const chartRef = useRef<echarts.ECharts | null>(null)
  const { resolvedTheme } = useOink()
  const { t } = useI18n()
  const isDark = resolvedTheme === 'dark'

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const chart = echarts.init(el)
    chartRef.current = chart

    const ro = new ResizeObserver(() => {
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
    const tooltipBg = isDark ? '#2A2926' : '#1B1C22'

    const option: ECOption = {
      animation: false,
      textStyle: {
        fontFamily: '"Maple Mono NF CN", ui-monospace, monospace',
      },
      grid: {
        top: 16,
        right: 14,
        bottom: 26,
        left: 52,
      },
      tooltip: {
        trigger: 'axis',
        backgroundColor: tooltipBg,
        borderColor: isDark ? 'rgba(255,255,255,0.12)' : 'transparent',
        borderWidth: isDark ? 1 : 0,
        textStyle: {
          color: '#F4F4F6',
          fontSize: 12,
        },
        formatter: (params: unknown) => {
          const items = Array.isArray(params) ? params : []
          if (items.length === 0) return ''
          const header = `<div style="color:#989AA4;margin-bottom:4px;font-size:11px">${escapeHTML(items[0].axisValue)}</div>`
          const lines = items
            .map((p: { color: string; seriesName: string; value: number | null }) => {
              const formatted =
                p.value === null || p.value === undefined || Number.isNaN(p.value)
                  ? '丢包'
                  : tooltipFormatter
                    ? tooltipFormatter(p.value)
                    : String(p.value)
              return `<div style="display:flex;align-items:center;justify-content:space-between;gap:14px">
                <span style="display:inline-flex;align-items:center;gap:6px">
                  <span style="width:7px;height:7px;border-radius:99px;background:${safeColor(p.color)};display:inline-block"></span>
                  <span>${escapeHTML(p.seriesName)}</span>
                </span>
                <strong style="font-variant-numeric:tabular-nums">${escapeHTML(formatted)}</strong>
              </div>`
            })
            .join('')
          return header + lines
        },
      },
      xAxis: {
        type: 'category',
        data: labels,
        boundaryGap: false,
        axisLine: { lineStyle: { color: axisLineColor } },
        axisTick: { show: false },
        axisLabel: { color: labelColor, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        min: 0,
        max: yMax,
        splitNumber: 4,
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { lineStyle: { color: splitLineColor } },
        axisLabel: {
          color: labelColor,
          fontSize: 11,
          formatter: (val: number) => (yFormatter ? yFormatter(val) : String(val)),
        },
      },
      series: series.map((s) => ({
        name: s.name,
        type: 'line',
        data: s.data,
        showSymbol: false,
        smooth: 0.25,
        lineStyle: { width: 1.75, color: s.color },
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
  }, [labels, series, yMax, yFormatter, tooltipFormatter, isDark])

  return (
    <div className="ph-card p-5">
      <div className="flex flex-wrap items-center justify-between gap-4 mb-3">
        <div>
          <h3 className="text-sm font-medium ph-text">{title}</h3>
          {subtitle && <p className="text-xs ph-text-3 mt-0.5">{subtitle}</p>}
        </div>
        <div className="flex flex-wrap items-center gap-3 text-xs ph-text-2">
          {series.map((s) => (
            <span key={s.name} className="inline-flex items-center gap-1.5">
              <span className="w-2 h-2 rounded-full" style={{ backgroundColor: s.color }} />
              {s.name}
            </span>
          ))}
        </div>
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
