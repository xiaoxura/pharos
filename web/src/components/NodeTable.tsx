import { useMemo } from 'react'
import { ArrowUpDown, ChevronDown, ChevronUp, Cpu, EyeOff, Server, Star } from 'lucide-react'
import { useI18n } from '../i18n'
import type { NodeOverview, ProbeCardLine } from '../types'
import {
  daysUntil,
  formatBytes,
  formatPercent,
  formatSpeed,
  trafficModeLabel,
} from '../utils/format'
import { normalizeRegionCode, regionName } from '../utils/regions'
import { DistroIcon } from './DistroIcon'
import { FlagSvg } from './RegionBadge'
import { UsageBar } from './UsageBar'

const FALLBACK_DOT_COLORS = ['#f43f5e', '#3b82f6', '#10b981']

const CARRIER_DEFS = [
  { key: 'cu', name: '联通', color: '#f43f5e' },
  { key: 'ct', name: '电信', color: '#3b82f6' },
  { key: 'cm', name: '移动', color: '#10b981' },
] as const

interface ProbeColumnDef {
  key: string
  name: string
  color: string
  matchByKey: boolean
  slotIndex: number
}

interface Props {
  items: NodeOverview[]
  allNodes: NodeOverview[]
  favoriteSet: Set<string>
  onToggleFavorite: (nodeId: string) => void
  onSelect: (nodeId: string) => void
}

function RamChipIcon({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.4"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
    >
      <path d="M4 2.2h6.2L12.5 4.5v9.3H4a1 1 0 0 1-1-1V3.2a1 1 0 0 1 1-1Z" />
      <rect x="5.4" y= "5.2" width="4.8" height="5.6" rx="0.7" />
      <path d="M5.4 7.1h4.8M5.4 8.9h4.8" />
    </svg>
  )
}

function probeColorForKey(key: string, idx: number): string {
  switch (key) {
    case 'cu':
      return '#f43f5e'
    case 'ct':
      return '#3b82f6'
    case 'cm':
      return '#10b981'
    default:
      return FALLBACK_DOT_COLORS[idx % FALLBACK_DOT_COLORS.length]
  }
}

function latencyValueColor(ms: number): string | undefined {
  if (ms < 0) return 'var(--ok-danger-text)'
  if (ms >= 220) return 'var(--ok-warning-text)'
  return undefined
}

function lossValueColor(loss: number): string | undefined {
  if (loss >= 20) return 'var(--ok-danger-text)'
  if (loss > 0) return 'var(--ok-warning-text)'
  return undefined
}

function probeColSpacingClass(idx: number, total: number, isThreeNet: boolean): string {
  const padL = 'pl-1.5'
  const padR = idx === total - 1 ? 'pr-4' : 'pr-1.5'
  if (isThreeNet) {
    const w = idx === total - 1 ? 'w-[90px]' : 'w-[80px]'
    return `${padL} ${padR} ${w}`
  }
  const w = idx === total - 1 ? 'w-[106px]' : 'w-[96px]'
  return `${padL} ${padR} ${w}`
}

export function NodeTable({ items, allNodes, favoriteSet, onToggleFavorite, onSelect }: Props) {
  const { lang, t, tf } = useI18n()

  const { probeCols, isThreeNet } = useMemo(() => {
    const nodesWithProbes = allNodes.filter((n) => (n.probes?.lines?.length ?? 0) > 0)
    if (nodesWithProbes.length === 0) {
      return { probeCols: [] as ProbeColumnDef[], isThreeNet: false }
    }

    const threeNet = nodesWithProbes.every((n) => n.probes?.mode === 'three_net')
    if (threeNet) {
      const presentKeys = new Set<string>()
      for (const n of nodesWithProbes) {
        for (const l of n.probes?.lines ?? []) presentKeys.add(l.key)
      }
      const cols = CARRIER_DEFS.filter((c) => presentKeys.has(c.key)).map((c, idx) => ({
        key: c.key,
        name: t(c.name),
        color: c.color,
        matchByKey: true,
        slotIndex: idx,
      }))
      return { probeCols: cols, isThreeNet: true }
    }

    const unique = new Map<string, string>()
    let maxLen = 0
    for (const n of nodesWithProbes) {
      const lines = n.probes?.lines ?? []
      if (lines.length > maxLen) maxLen = lines.length
      for (const l of lines) {
        if (!unique.has(l.key)) unique.set(l.key, l.name)
      }
    }

    if (unique.size <= 3) {
      const cols = Array.from(unique.entries()).map(([key, name], idx) => ({
        key,
        name: t(name),
        color: probeColorForKey(key, idx),
        matchByKey: true,
        slotIndex: idx,
      }))
      return { probeCols: cols, isThreeNet: false }
    }

    const count = Math.min(3, maxLen)
    const cols: ProbeColumnDef[] = Array.from({ length: count }, (_, idx) => ({
      key: `slot-${idx}`,
      name: tf('拨测 {0}', idx + 1),
      color: FALLBACK_DOT_COLORS[idx % FALLBACK_DOT_COLORS.length],
      matchByKey: false,
      slotIndex: idx,
    }))
    return { probeCols: cols, isThreeNet: false }
  }, [allNodes, t, tf])

  const memLabel = lang === 'en' ? 'Mem' : t('内存')
  const lossRowLabel = lang === 'en' ? t('丢包率') : '丢包'
  const col2LabelWidth = 'w-[46px]'
  const col3LabelWidth = lang === 'en' ? 'w-[66px]' : 'w-[46px]'
  const col3ThWidth = lang === 'en' ? 'w-[224px]' : 'w-[208px]'
  const probeLabelColWidth = lang === 'en' ? 'w-[58px]' : 'w-[40px]'

  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[840px] text-left text-xs ph-table">
        <thead>
          <tr>
            <th className="py-2.5 pl-4 pr-3">{t('节点')}</th>
            <th className="py-2.5 px-3 w-[208px] whitespace-nowrap">{t('CPU / 内存')}</th>
            <th className={`py-2.5 px-3 ${col3ThWidth} whitespace-nowrap`}>{t('硬盘 / 流量')}</th>
            <th className="py-2.5 pl-3 pr-2 w-[112px] whitespace-nowrap">{t('实时网速')}</th>
            {probeCols.length > 0 && (
              <th className={`py-2.5 pl-2 pr-1 ${probeLabelColWidth}`}>
                <span className="sr-only">{t('延迟')} / {lossRowLabel}</span>
              </th>
            )}
            {probeCols.map((col, idx) => (
              <th
                key={col.key}
                title={`${col.name} (${t('延迟')} / ${t('丢包率')})`}
                className={`py-2.5 text-center whitespace-nowrap ${probeColSpacingClass(
                  idx,
                  probeCols.length,
                  isThreeNet,
                )}`}
              >
                <span className="inline-flex items-center justify-center gap-1.5 max-w-full">
                  <span
                    className="w-1.5 h-1.5 rounded-full shrink-0"
                    style={{ backgroundColor: col.color }}
                  />
                  <span className="truncate">{col.name}</span>
                </span>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {items.map((n) => {
            const m = n.latest
            const hi = n.host_info
            const isFav = favoriteSet.has(n.id)
            const hasMetric = Boolean(n.online || m)
            const regionCode = normalizeRegionCode(n.region || hi?.geo_country_code)
            const memTotal = m?.mem_total || hi?.mem_total || 0
            const diskTotal = m?.disk_total || hi?.disk_total || 0

            const limitBytes = n.traffic?.limit_bytes ?? 0
            const hasQuota = limitBytes > 0

            const memTooltip =
              memTotal > 0
                ? `${t('内存')}: ${formatBytes(m?.mem_used)} / ${formatBytes(memTotal)}`
                : undefined
            const diskTooltip =
              diskTotal > 0
                ? `${t('硬盘')}: ${formatBytes(m?.disk_used)} / ${formatBytes(diskTotal)}`
                : undefined
            const trafficTooltip = hasQuota
              ? [
                  `${formatBytes(n.traffic.used_total)} / ${formatBytes(limitBytes)}`,
                  t(trafficModeLabel(n.traffic.mode)),
                  `${t('剩余')} ${formatBytes(n.traffic.remaining_bytes)}`,
                  n.traffic.reset_day === 0
                    ? t('不清零')
                    : (n.traffic.monthly_add_bytes ?? 0) > 0
                      ? tf(
                          '{0} 天后 +{1}',
                          daysUntil(n.traffic.next_reset_at),
                          formatBytes(n.traffic.monthly_add_bytes),
                        )
                      : tf('{0} 天后重置', daysUntil(n.traffic.next_reset_at)),
                ].join(' · ')
              : `${formatBytes(n.traffic?.used_total)} / ∞ · ${t(trafficModeLabel(n.traffic?.mode))}`

            return (
              <tr
                key={n.id}
                onClick={() => onSelect(n.id)}
                className="ph-row-hover transition-colors cursor-pointer"
              >
                {/* 1. Stacked 2-Row Node Identity: Row 1 (Dot + Name), Row 2 (Star + Distro + Flag) */}
                <td className="py-2.5 pl-4 pr-3 align-middle">
                  <div className="space-y-1.5 min-w-[170px]">
                    <div className="h-[22px] flex items-center gap-2 min-w-0">
                      <span
                        title={n.online ? t('在线') : t('离线')}
                        aria-hidden="true"
                        className={`inline-flex items-center justify-center w-4 h-4 rounded-full shrink-0 ${
                          n.online ? 'bg-emerald-500/20' : 'bg-zinc-500/15'
                        }`}
                      >
                        <span
                          className={`w-2.5 h-2.5 rounded-full ${
                            n.online ? 'bg-[#10b981]' : 'bg-zinc-400 dark:bg-zinc-500'
                          }`}
                        />
                      </span>

                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          onSelect(n.id)
                        }}
                        title={n.name}
                        className="font-semibold text-[13.5px] leading-none ph-text truncate text-left cursor-pointer focus:outline-none focus-visible:underline"
                      >
                        {n.name}
                      </button>

                      {n.hide_for_guest && (
                        <span
                          title={t('对游客隐藏')}
                          className="inline-flex items-center ph-text-3 shrink-0"
                        >
                          <EyeOff className="w-3.5 h-3.5" />
                        </span>
                      )}
                    </div>

                    <div className="h-[22px] flex items-center gap-2">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          onToggleFavorite(n.id)
                        }}
                        title={isFav ? t('取消收藏置顶') : t('收藏置顶')}
                        aria-label={isFav ? t('取消收藏置顶') : t('收藏置顶')}
                        aria-pressed={isFav}
                        className={`relative inline-flex items-center justify-center w-4 h-4 rounded transition-colors cursor-pointer shrink-0 before:content-[''] before:absolute before:-inset-1 ${
                          isFav
                            ? 'text-amber-400 hover:text-amber-300'
                            : 'ph-text-3 hover:text-[var(--ok-text)]'
                        }`}
                      >
                        <Star className={`w-3.5 h-3.5 ${isFav ? 'fill-amber-400' : ''}`} />
                      </button>

                      <DistroIcon hostInfo={hi} className="w-3.5 h-3.5 shrink-0" />

                      {regionCode && (
                        <span
                          title={regionName(regionCode)}
                          className="inline-flex items-center shrink-0"
                        >
                          <FlagSvg
                            code={regionCode}
                            className="w-[17px] h-[12px] rounded-[2px] shrink-0 ring-1 ring-black/10 dark:ring-white/15"
                          />
                        </span>
                      )}
                    </div>
                  </div>
                </td>

                {/* 2. Stacked 2-Row Bars: CPU + Memory */}
                <td className="py-2.5 px-3 align-middle tabular">
                  <div className="space-y-1.5 min-w-[176px]">
                    <div className="h-[22px] flex items-center gap-2">
                      <span
                        className={`inline-flex items-center gap-1.5 text-[11px] ph-text-2 ${col2LabelWidth} shrink-0 whitespace-nowrap`}
                      >
                        <Cpu className="w-3 h-3 text-sky-500 dark:text-sky-400 shrink-0" />
                        <span>CPU</span>
                      </span>
                      <UsageBar
                        value={m?.cpu_percent ?? 0}
                        active={n.online}
                        minFillWidth={5}
                        className="flex-1 min-w-[56px]"
                      />
                      <span className="w-[42px] text-right font-semibold text-[11.5px] ph-text shrink-0 whitespace-nowrap">
                        {hasMetric ? formatPercent(m?.cpu_percent) : '-'}
                      </span>
                    </div>

                    <div className="h-[22px] flex items-center gap-2" title={memTooltip}>
                      <span
                        className={`inline-flex items-center gap-1.5 text-[11px] ph-text-2 ${col2LabelWidth} shrink-0 whitespace-nowrap`}
                      >
                        <RamChipIcon className="w-3 h-3 text-emerald-500 dark:text-emerald-400 shrink-0" />
                        <span>{memLabel}</span>
                      </span>
                      <UsageBar
                        value={m?.mem_percent ?? 0}
                        active={n.online}
                        minFillWidth={5}
                        className="flex-1 min-w-[56px]"
                      />
                      <span className="w-[42px] text-right font-semibold text-[11.5px] ph-text shrink-0 whitespace-nowrap">
                        {hasMetric ? formatPercent(m?.mem_percent) : '-'}
                      </span>
                    </div>
                  </div>
                </td>

                {/* 3. Stacked 2-Row Bars: Disk + Traffic */}
                <td className="py-2.5 px-3 align-middle tabular">
                  <div className="space-y-1.5 min-w-[176px]">
                    <div className="h-[22px] flex items-center gap-2" title={diskTooltip}>
                      <span
                        className={`inline-flex items-center gap-1.5 text-[11px] ph-text-2 ${col3LabelWidth} shrink-0 whitespace-nowrap`}
                      >
                        <Server className="w-3 h-3 text-orange-500 dark:text-orange-400 shrink-0" />
                        <span>{t('硬盘')}</span>
                      </span>
                      <UsageBar
                        value={m?.disk_percent ?? 0}
                        active={n.online}
                        minFillWidth={5}
                        className="flex-1 min-w-[56px]"
                      />
                      <span className="w-[42px] text-right font-semibold text-[11.5px] ph-text shrink-0 whitespace-nowrap">
                        {hasMetric ? formatPercent(m?.disk_percent) : '-'}
                      </span>
                    </div>

                    <div className="h-[22px] flex items-center gap-2" title={trafficTooltip}>
                      <span
                        className={`inline-flex items-center gap-1.5 text-[11px] ph-text-2 ${col3LabelWidth} shrink-0 whitespace-nowrap`}
                      >
                        <ArrowUpDown className="w-3 h-3 text-violet-500 dark:text-violet-400 shrink-0" />
                        <span>{t('流量')}</span>
                      </span>
                      <UsageBar
                        value={hasQuota ? n.traffic.used_percent : 0}
                        active={hasQuota}
                        minFillWidth={5}
                        className="flex-1 min-w-[56px]"
                      />
                      <span className="w-[42px] text-right font-semibold text-[11.5px] ph-text shrink-0 whitespace-nowrap">
                        {hasQuota ? formatPercent(n.traffic.used_percent) : '∞'}
                      </span>
                    </div>
                  </div>
                </td>

                {/* 4. Stacked 2-Row Live Network Speed */}
                <td className="py-2.5 pl-3 pr-2 align-middle tabular whitespace-nowrap">
                  <div className="space-y-1.5 text-[11.5px] font-medium">
                    <div className="h-[22px] flex items-center gap-1 text-emerald-600 dark:text-emerald-400">
                      <ChevronUp className="w-3 h-3 shrink-0 stroke-[2.4]" />
                      <span>{formatSpeed(m?.net_out_speed)}</span>
                    </div>
                    <div className="h-[22px] flex items-center gap-1 text-blue-600 dark:text-blue-400">
                      <ChevronDown className="w-3 h-3 shrink-0 stroke-[2.4]" />
                      <span>{formatSpeed(m?.net_in_speed)}</span>
                    </div>
                  </div>
                </td>

                {/* 5. Row Labels for Latency & Packet Loss */}
                {probeCols.length > 0 && (
                  <td className={`py-2.5 pl-2 pr-1 align-middle whitespace-nowrap ${probeLabelColWidth}`}>
                    <div className="space-y-1.5 text-[11px] ph-text-3">
                      <div className="h-[22px] flex items-center justify-end">{t('延迟')}</div>
                      <div className="h-[22px] flex items-center justify-end">{lossRowLabel}</div>
                    </div>
                  </td>
                )}

                {/* 6..8. Carrier / Probe Columns (Row 1: Latency ms, Row 2: Packet Loss %) */}
                {probeCols.map((col, idx) => {
                  const lines = n.probes?.lines ?? []
                  const line: ProbeCardLine | null = col.matchByKey
                    ? (lines.find((l) => l.key === col.key) ?? null)
                    : (lines[col.slotIndex] ?? null)

                  const hasLatency = Boolean(line?.has_data && line.latency_ms >= 0)
                  const latencyText = hasLatency ? `${Math.round(line!.latency_ms)} ms` : '-'
                  const hasLoss = Boolean(line?.has_data)
                  const lossText = hasLoss ? `${line!.loss_percent.toFixed(1)}%` : '-'
                  const labelName = line ? t(line.name) : col.name

                  return (
                    <td
                      key={col.key}
                      className={`py-2.5 align-middle tabular whitespace-nowrap ${probeColSpacingClass(
                        idx,
                        probeCols.length,
                        isThreeNet,
                      )}`}
                    >
                      <div className="space-y-1.5 text-[11px]">
                        <div
                          title={`${labelName} · ${t('延迟')}: ${latencyText}`}
                          className="h-[22px] flex items-center justify-center ph-subcard px-1.5 font-semibold ph-text"
                          style={{
                            color: line?.has_data
                              ? latencyValueColor(line.latency_ms)
                              : 'var(--ok-text-3)',
                          }}
                        >
                          {latencyText}
                        </div>

                        <div
                          title={`${labelName} · ${t('丢包率')}: ${lossText}`}
                          className={`h-[22px] flex items-center justify-center ph-subcard px-1.5 ${
                            hasLoss && line!.loss_percent > 0
                              ? 'font-semibold'
                              : 'font-medium ph-text-2'
                          }`}
                          style={{
                            color: hasLoss ? lossValueColor(line!.loss_percent) : 'var(--ok-text-3)',
                          }}
                        >
                          {lossText}
                        </div>
                      </div>
                    </td>
                  )
                })}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
