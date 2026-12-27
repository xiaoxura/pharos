const USAGE_COLOR_STOPS: ReadonlyArray<{
  pct: number
  rgb: readonly [number, number, number]
}> = [
  { pct: 0, rgb: [86, 224, 174] }, // #56e0ae — light mint green (very low)
  { pct: 25, rgb: [16, 185, 129] }, // #10b981 — emerald green (normal)
  { pct: 48, rgb: [132, 184, 34] }, // #84b822 — warm yellow-green (moderate)
  { pct: 65, rgb: [224, 161, 11] }, // #e0a10b — golden amber (elevated)
  { pct: 78, rgb: [249, 115, 22] }, // #f97316 — orange (high)
  { pct: 90, rgb: [239, 68, 68] }, // #ef4444 — alert red (very high)
  { pct: 100, rgb: [185, 28, 28] }, // #b91c1c — deep crimson (critical)
]

function toHexByte(n: number): string {
  return Math.round(Math.min(255, Math.max(0, n)))
    .toString(16)
    .padStart(2, '0')
}

/**
 * Returns a smooth hex color from light green -> emerald -> yellow-green ->
 * amber -> orange -> red -> deep crimson as usage increases from 0% to 100%.
 */
export function usageBarColor(percent: number): string {
  const v = Number.isFinite(percent) ? Math.min(100, Math.max(0, percent)) : 0

  for (let i = 0; i < USAGE_COLOR_STOPS.length - 1; i++) {
    const start = USAGE_COLOR_STOPS[i]
    const end = USAGE_COLOR_STOPS[i + 1]
    if (v <= end.pct) {
      const span = end.pct - start.pct
      const t = span > 0 ? (v - start.pct) / span : 0
      const r = start.rgb[0] + (end.rgb[0] - start.rgb[0]) * t
      const g = start.rgb[1] + (end.rgb[1] - start.rgb[1]) * t
      const b = start.rgb[2] + (end.rgb[2] - start.rgb[2]) * t
      return `#${toHexByte(r)}${toHexByte(g)}${toHexByte(b)}`
    }
  }

  const last = USAGE_COLOR_STOPS[USAGE_COLOR_STOPS.length - 1].rgb
  return `#${toHexByte(last[0])}${toHexByte(last[1])}${toHexByte(last[2])}`
}

export interface UsageBarProps {
  value: number
  active?: boolean
  size?: 'sm' | 'md'
  minFillWidth?: number
  className?: string
  label?: string
}

export function UsageBar({
  value,
  active = true,
  size = 'sm',
  minFillWidth = 6,
  className = 'w-full',
  label,
}: UsageBarProps) {
  const clamped = active && Number.isFinite(value) ? Math.min(100, Math.max(0, value)) : 0
  const heightClass = size === 'md' ? 'h-2' : 'h-1.5'

  return (
    <div
      role={label ? 'progressbar' : undefined}
      aria-label={label}
      aria-valuenow={label ? Math.round(clamped * 10) / 10 : undefined}
      aria-valuemin={label ? 0 : undefined}
      aria-valuemax={label ? 100 : undefined}
      className={`${heightClass} rounded-full ph-bar-track overflow-hidden ${className}`.trim()}
    >
      {active && clamped > 0 && (
        <div
          className="h-full rounded-full transition-[width,background-color] duration-300"
          style={{
            width: `${clamped}%`,
            minWidth: minFillWidth > 0 ? `${minFillWidth}px` : undefined,
            backgroundColor: usageBarColor(clamped),
          }}
        />
      )}
    </div>
  )
}
