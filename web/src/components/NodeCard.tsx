import {
  ArrowUpDown,
  ChevronDown,
  ChevronUp,
  Cpu,
  Download,
  EyeOff,
  RefreshCw,
  Server,
  Star,
  Upload,
} from 'lucide-react'
import { useI18n } from '../i18n'
import type { NodeOverview, ProbeBarSlot, ProbeCardLine } from '../types'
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
  trafficModeLabel,
} from '../utils/format'
import { normalizeRegionCode, regionName } from '../utils/regions'
import { BandwidthBadge } from './BandwidthBadge'
import { DistroIcon } from './DistroIcon'
import { FlagSvg } from './RegionBadge'

const PROBE_BAR_SLOTS = 18
const FALLBACK_DOT_COLORS = ['#f43f5e', '#3b82f6', '#10b981']

interface Props {
  node: NodeOverview
  isFavorite: boolean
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
      <rect x="5.4" y="5.2" width="4.8" height="5.6" rx="0.7" />
      <path d="M5.4 7.1h4.8M5.4 8.9h4.8" />
    </svg>
  )
}

function MetricBar({ value, active }: { value: number; active: boolean }) {
  const clamped = active ? Math.min(100, Math.max(0, value)) : 0
  const color = clamped >= 90 ? '#ef4444' : clamped >= 75 ? '#f59e0b' : '#10b981'

  return (
    <div className="h-1.5 w-full rounded-full ph-bar-track overflow-hidden">
      {active && clamped > 0 && (
        <div
          className="h-full rounded-full transition-[width] duration-300"
          style={{
            width: `${clamped}%`,
            minWidth: '6px',
            backgroundColor: color,
          }}
        />
      )}
    </div>
  )
}

function probeDotColor(line: ProbeCardLine, idx: number): string {
  switch (line.key) {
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

function latencySlotColor(slot: ProbeBarSlot): string {
  if (slot.ms < 0) return '#ef4444'
  if (slot.ms < 100) return '#10b981'
  if (slot.ms < 220) return '#ca9a1c'
  return '#f97316'
}

function lossSlotColor(slot: ProbeBarSlot): string {
  const loss = slot.loss ?? (slot.ms < 0 ? 100 : 0)
  if (loss >= 100 || slot.ms < 0) return '#ef4444'
  if (loss > 0) return '#ca9a1c'
  return '#10b981'
}

function padProbeBars(bars: ProbeBarSlot[]): (ProbeBarSlot | null)[] {
  const recent = bars.length > PROBE_BAR_SLOTS ? bars.slice(-PROBE_BAR_SLOTS) : bars
  const padCount = Math.max(0, PROBE_BAR_SLOTS - recent.length)
  const out: (ProbeBarSlot | null)[] = new Array(padCount).fill(null)
  for (const b of recent) out.push(b)
  return out
}

export function NodeCard({ node: n, isFavorite, onToggleFavorite, onSelect }: Props) {
  const { lang, t, tf } = useI18n()
  const m = n.latest
  const hi = n.host_info
  const hasMetric = Boolean(n.online || m)

  const regionCode = normalizeRegionCode(n.region || hi?.geo_country_code)
  const uptimeDays = Math.floor((m?.uptime ?? 0) / 86400)
  const memTotal = m?.mem_total || hi?.mem_total || 0
  const diskTotal = m?.disk_total || hi?.disk_total || 0

  const limitBytes = n.traffic?.limit_bytes ?? 0
  const hasQuota = limitBytes > 0
  const hasCycleCounters = (n.traffic?.used_in ?? 0) > 0 || (n.traffic?.used_out ?? 0) > 0
  const txBytes = hasCycleCounters ? n.traffic.used_out : (m?.net_out_total ?? 0)
  const rxBytes = hasCycleCounters ? n.traffic.used_in : (m?.net_in_total ?? 0)

  const tagList = splitTags(n.tags)
  const expDays = expiryDaysLeft(n.billing?.expires_at)
  const hasPrice = (n.billing?.price ?? 0) > 0
  const hasProbes = Boolean(n.probes && n.probes.lines && n.probes.lines.length > 0)
  const probeBadgeText = n.probes?.mode === 'three_net' ? t('三网') : t('拨测')
  const lossTitle = lang === 'en' ? t('丢包率') : '丢包'

  const trafficTooltip = hasQuota
    ? [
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
    : t(trafficModeLabel(n.traffic?.mode))

  return (
    <article
      onClick={() => onSelect(n.id)}
      className="text-left ph-card-interactive p-4 space-y-3.5 cursor-pointer flex flex-col"
    >
      {/* 1. Header: Glowing status dot + name | Star + Distro + Flag */}
      <div className="flex items-center justify-between gap-2.5">
        <div className="flex items-center gap-2 min-w-0 flex-1">
          <span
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
            className="font-semibold text-[15px] leading-snug ph-text truncate text-left cursor-pointer focus:outline-none focus-visible:underline"
          >
            {n.name}
          </button>
          {n.hide_for_guest && (
            <span title={t('对游客隐藏')} className="inline-flex items-center ph-text-3 shrink-0">
              <EyeOff className="w-3.5 h-3.5" />
            </span>
          )}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              onToggleFavorite(n.id)
            }}
            title={isFavorite ? t('取消收藏置顶') : t('收藏置顶')}
            aria-label={isFavorite ? t('取消收藏置顶') : t('收藏置顶')}
            aria-pressed={isFavorite}
            className={`inline-flex items-center justify-center w-6 h-6 -mx-0.5 rounded-md transition-colors cursor-pointer ${
              isFavorite
                ? 'text-amber-400 hover:text-amber-300'
                : 'ph-text-2 hover:text-[var(--ok-text)] hover:bg-[var(--ok-hover)]'
            }`}
          >
            <Star className={`w-4 h-4 ${isFavorite ? 'fill-amber-400' : ''}`} />
          </button>

          <DistroIcon hostInfo={hi} className="w-4 h-4 shrink-0" />

          {regionCode && (
            <span title={regionName(regionCode)} className="inline-flex items-center shrink-0">
              <FlagSvg
                code={regionCode}
                className="w-[18px] h-[13px] rounded-[2.5px] shrink-0 ring-1 ring-black/10 dark:ring-white/15"
              />
            </span>
          )}
        </div>
      </div>

      {/* 2. Sub-header pills: Online days + optional bandwidth / tags / billing */}
      <div className="flex flex-wrap items-center gap-1.5 -mt-1">
        <span
          title={
            n.online && m?.uptime ? `${t('运行时间')}: ${formatUptime(m.uptime)}` : undefined
          }
          className={`inline-flex items-center px-2.5 py-0.5 rounded-full text-[11px] tabular leading-relaxed ph-pill ${
            n.online ? 'ph-text' : 'text-[var(--ok-danger-text)]'
          }`}
        >
          {n.online ? tf('在线 {0} 天', uptimeDays) : t('离线')}
        </span>

        <BandwidthBadge inMbps={n.bandwidth_in_mbps} outMbps={n.bandwidth_out_mbps} />

        {tagList.map((tag) => (
          <span
            key={tag}
            className="px-2 py-0.5 rounded-full ph-pill text-[10px] ph-text-2 leading-relaxed"
          >
            {tag}
          </span>
        ))}

        {hasPrice && n.billing && (
          <span className="px-2 py-0.5 rounded-full ph-pill text-[10px] ph-text-2 tabular leading-relaxed">
            {currencySymbol(n.billing.currency)}
            {n.billing.price}
            {n.billing.cycle ? `/${t(billingCycleLabel(n.billing.cycle))}` : ''}
          </span>
        )}

        {expDays !== null && (
          <span
            title={`${formatFullDate(n.billing?.expires_at)}${n.billing?.auto_renew ? ` · ${t('自动续费')}` : ''}`}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full ph-pill text-[10px] tabular leading-relaxed"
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

      {/* 3. 2x2 Resource Grid: CPU / Memory / Disk / Traffic */}
      <div className="grid grid-cols-2 gap-x-4 gap-y-3">
        {/* CPU */}
        <div className="space-y-1.5 min-w-0">
          <div className="flex items-center justify-between gap-1 text-xs">
            <span className="inline-flex items-center gap-1.5 ph-text-2 min-w-0">
              <Cpu className="w-3.5 h-3.5 text-sky-500 dark:text-sky-400 shrink-0" />
              <span className="truncate">{t('CPU')}</span>
            </span>
            <span className="font-semibold ph-text tabular shrink-0">
              {hasMetric ? formatPercent(m?.cpu_percent) : '-'}
            </span>
          </div>
          <MetricBar value={m?.cpu_percent ?? 0} active={n.online} />
          <div className="text-[11px] ph-text-2 tabular truncate">
            {m
              ? `${m.load1.toFixed(2)}, ${m.load5.toFixed(2)}, ${m.load15.toFixed(2)}`
              : hi
                ? `${hi.cpu_cores}C`
                : '-'}
          </div>
        </div>

        {/* Memory */}
        <div className="space-y-1.5 min-w-0">
          <div className="flex items-center justify-between gap-1 text-xs">
            <span className="inline-flex items-center gap-1.5 ph-text-2 min-w-0">
              <RamChipIcon className="w-3.5 h-3.5 text-emerald-500 dark:text-emerald-400 shrink-0" />
              <span className="truncate">{t('内存')}</span>
            </span>
            <span className="font-semibold ph-text tabular shrink-0">
              {hasMetric ? formatPercent(m?.mem_percent) : '-'}
            </span>
          </div>
          <MetricBar value={m?.mem_percent ?? 0} active={n.online} />
          <div className="text-[11px] ph-text-2 tabular truncate">
            {memTotal > 0 ? `${formatBytes(m?.mem_used)} / ${formatBytes(memTotal)}` : '-'}
          </div>
        </div>

        {/* Disk */}
        <div className="space-y-1.5 min-w-0">
          <div className="flex items-center justify-between gap-1 text-xs">
            <span className="inline-flex items-center gap-1.5 ph-text-2 min-w-0">
              <Server className="w-3.5 h-3.5 text-orange-500 dark:text-orange-400 shrink-0" />
              <span className="truncate">{t('硬盘')}</span>
            </span>
            <span className="font-semibold ph-text tabular shrink-0">
              {hasMetric ? formatPercent(m?.disk_percent) : '-'}
            </span>
          </div>
          <MetricBar value={m?.disk_percent ?? 0} active={n.online} />
          <div className="text-[11px] ph-text-2 tabular truncate">
            {diskTotal > 0 ? `${formatBytes(m?.disk_used)} / ${formatBytes(diskTotal)}` : '-'}
          </div>
        </div>

        {/* Traffic */}
        <div className="space-y-1.5 min-w-0" title={trafficTooltip}>
          <div className="flex items-center justify-between gap-1 text-xs">
            <span className="inline-flex items-center gap-1.5 ph-text-2 min-w-0">
              <ArrowUpDown className="w-3.5 h-3.5 text-violet-500 dark:text-violet-400 shrink-0" />
              <span className="truncate">{t('流量')}</span>
            </span>
            {hasQuota ? (
              <span className="font-semibold ph-text tabular shrink-0">
                {formatPercent(n.traffic.used_percent)}
              </span>
            ) : (
              <span className="font-semibold text-sm leading-none ph-text shrink-0">∞</span>
            )}
          </div>
          {hasQuota ? (
            <>
              <MetricBar value={n.traffic.used_percent} active />
              <div className="text-[11px] ph-text-2 tabular truncate">
                {formatBytes(n.traffic.used_total)} / {formatBytes(limitBytes)}
              </div>
            </>
          ) : (
            <div className="text-[11px] ph-text-2 tabular truncate pt-0.5">
              {formatBytes(n.traffic?.used_total)} / ∞
            </div>
          )}
        </div>
      </div>

      {/* 4. Middle 3 Mini Stat Sub-cards: Live Speed | Cumulative Traffic | System Load */}
      <div className="grid grid-cols-3 gap-2 text-[11px] tabular">
        <div className="ph-subcard px-2.5 py-2 space-y-1 min-w-0">
          <div className="flex items-center gap-1 text-emerald-600 dark:text-emerald-400 font-medium min-w-0">
            <ChevronUp className="w-3 h-3 shrink-0 stroke-[2.4]" />
            <span className="truncate">{formatSpeed(m?.net_out_speed)}</span>
          </div>
          <div className="flex items-center gap-1 text-blue-600 dark:text-blue-400 font-medium min-w-0">
            <ChevronDown className="w-3 h-3 shrink-0 stroke-[2.4]" />
            <span className="truncate">{formatSpeed(m?.net_in_speed)}</span>
          </div>
        </div>

        <div className="ph-subcard px-2.5 py-2 space-y-1 min-w-0">
          <div className="flex items-center gap-1.5 ph-text min-w-0">
            <Upload className="w-3 h-3 ph-text-2 shrink-0" />
            <span className="truncate">{formatBytes(txBytes)}</span>
          </div>
          <div className="flex items-center gap-1.5 ph-text min-w-0">
            <Download className="w-3 h-3 ph-text-2 shrink-0" />
            <span className="truncate">{formatBytes(rxBytes)}</span>
          </div>
        </div>

        <div className="ph-subcard px-2.5 py-2 space-y-1 min-w-0">
          <div className="ph-text font-medium truncate">{m ? m.load1.toFixed(2) : '-'}</div>
          <div className="ph-text-2 truncate">
            {m ? `${m.load5.toFixed(2)} / ${m.load15.toFixed(2)}` : '- / -'}
          </div>
        </div>
      </div>

      {/* 5. Bottom 2 Probe Sub-cards: Latency & Packet Loss 18-slot strips */}
      {hasProbes && n.probes && (
        <div className="grid grid-cols-2 gap-2">
          {/* Latency panel */}
          <div className="ph-subcard p-2.5 space-y-2 min-w-0">
            <div className="flex items-center justify-between gap-1 text-[11px]">
              <span className="ph-text font-medium">{t('延迟')}</span>
              <span className="ph-text-3">{probeBadgeText}</span>
            </div>

            <div className="space-y-2">
              {n.probes.lines.map((line, idx) => {
                const slots = padProbeBars(line.bars)
                const dotColor = probeDotColor(line, idx)
                return (
                  <div key={line.key} className="space-y-1 min-w-0">
                    <div className="flex items-center justify-between gap-1 text-[11px]">
                      <span className="inline-flex items-center gap-1.5 min-w-0">
                        <span
                          className="w-1.5 h-1.5 rounded-full shrink-0"
                          style={{ backgroundColor: dotColor }}
                        />
                        <span className="ph-text truncate">{t(line.name)}</span>
                      </span>
                      <span className="ph-text font-medium tabular shrink-0">
                        {line.has_data && line.latency_ms >= 0
                          ? `${Math.round(line.latency_ms)} ms`
                          : '-'}
                      </span>
                    </div>

                    <div className="flex items-center gap-[2px]" aria-hidden="true">
                      {slots.map((slot, sIdx) => (
                        <span
                          key={sIdx}
                          title={
                            slot
                              ? slot.ms >= 0
                                ? `${Math.round(slot.ms)} ms`
                                : t('离线')
                              : undefined
                          }
                          className={`flex-1 h-2 rounded-[1.5px] ${
                            slot ? '' : 'ph-probe-empty'
                          }`}
                          style={
                            slot ? { backgroundColor: latencySlotColor(slot) } : undefined
                          }
                        />
                      ))}
                    </div>
                  </div>
                )
              })}
            </div>
          </div>

          {/* Packet loss panel */}
          <div className="ph-subcard p-2.5 space-y-2 min-w-0">
            <div className="flex items-center justify-between gap-1 text-[11px]">
              <span className="ph-text font-medium">{lossTitle}</span>
              <span className="ph-text-3">{probeBadgeText}</span>
            </div>

            <div className="space-y-2">
              {n.probes.lines.map((line, idx) => {
                const slots = padProbeBars(line.bars)
                const dotColor = probeDotColor(line, idx)
                return (
                  <div key={line.key} className="space-y-1 min-w-0">
                    <div className="flex items-center justify-between gap-1 text-[11px]">
                      <span className="inline-flex items-center gap-1.5 min-w-0">
                        <span
                          className="w-1.5 h-1.5 rounded-full shrink-0"
                          style={{ backgroundColor: dotColor }}
                        />
                        <span className="ph-text truncate">{t(line.name)}</span>
                      </span>
                      <span className="ph-text font-medium tabular shrink-0">
                        {line.has_data ? `${line.loss_percent.toFixed(1)}%` : '-'}
                      </span>
                    </div>

                    <div className="flex items-center gap-[2px]" aria-hidden="true">
                      {slots.map((slot, sIdx) => (
                        <span
                          key={sIdx}
                          title={
                            slot
                              ? `${(slot.loss ?? (slot.ms < 0 ? 100 : 0)).toFixed(0)}%`
                              : undefined
                          }
                          className={`flex-1 h-2 rounded-[1.5px] ${
                            slot ? '' : 'ph-probe-empty'
                          }`}
                          style={
                            slot ? { backgroundColor: lossSlotColor(slot) } : undefined
                          }
                        />
                      ))}
                    </div>
                  </div>
                )
              })}
            </div>
          </div>
        </div>
      )}
    </article>
  )
}
