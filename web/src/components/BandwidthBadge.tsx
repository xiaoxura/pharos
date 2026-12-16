import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react'
import { Badge } from 'oink-ui'
import { useI18n } from '../i18n'
import { formatMbps } from '../utils/format'

interface Props {
  inMbps?: number
  outMbps?: number
  variant?: 'pill' | 'badge'
}

export function BandwidthBadge({ inMbps, outMbps, variant = 'pill' }: Props) {
  const { tf } = useI18n()
  const down = inMbps && inMbps > 0 ? Math.round(inMbps) : 0
  const up = outMbps && outMbps > 0 ? Math.round(outMbps) : 0
  if (down === 0 && up === 0) return null

  const symmetric = down > 0 && down === up
  const iconCls = variant === 'badge' ? 'w-3 h-3 shrink-0' : 'w-2.5 h-2.5 shrink-0'

  const title = symmetric
    ? tf('上下行对等带宽：{0}', formatMbps(down))
    : down > 0 && up > 0
      ? tf('下行 {0} / 上行 {1}', formatMbps(down), formatMbps(up))
      : down > 0
        ? tf('下行带宽：{0}', formatMbps(down))
        : tf('上行带宽：{0}', formatMbps(up))

  const content = symmetric ? (
    <>
      <ArrowUpDown className={iconCls} />
      <span>{formatMbps(down)}</span>
    </>
  ) : (
    <>
      {down > 0 && (
        <span className="inline-flex items-center gap-0.5">
          <ArrowDown className={iconCls} />
          <span>{formatMbps(down)}</span>
        </span>
      )}
      {up > 0 && (
        <span className="inline-flex items-center gap-0.5">
          <ArrowUp className={iconCls} />
          <span>{formatMbps(up)}</span>
        </span>
      )}
    </>
  )

  if (variant === 'badge') {
    return (
      <Badge tone="neutral" title={title}>
        <span className="inline-flex items-center gap-1 tabular">{content}</span>
      </Badge>
    )
  }

  return (
    <span
      title={title}
      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--ok-fill)] text-[10px] ph-text-2 tabular leading-tight"
    >
      {content}
    </span>
  )
}
