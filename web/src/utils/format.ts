import type { TrafficMode } from '../types'

export const GIB = 1024 ** 3
export const TIB = 1024 ** 4

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  const digits = val >= 100 || idx === 0 ? 0 : val >= 10 ? 1 : 2
  return `${val.toFixed(digits)} ${units[idx]}`
}

export function formatSpeed(bytesPerSec?: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s'
  return `${formatBytes(bytesPerSec)}/s`
}

export function formatMbps(mbps?: number): string {
  if (!mbps || mbps <= 0) return ''
  if (mbps >= 1000 && mbps % 1000 === 0) {
    return `${mbps / 1000} Gbps`
  }
  return `${mbps} Mbps`
}

export function formatUptime(sec?: number): string {
  if (!sec || sec <= 0) return '-'
  const days = Math.floor(sec / 86400)
  const hours = Math.floor((sec % 86400) / 3600)
  const mins = Math.floor((sec % 3600) / 60)
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${mins}m`
  return `${mins}m`
}

export function formatPercent(v?: number): string {
  if (v === undefined || v === null || Number.isNaN(v)) return '0.0%'
  return `${v.toFixed(1)}%`
}

export function barTone(percent?: number): string {
  const v = percent ?? 0
  if (v >= 90) return 'bg-rose-500'
  if (v >= 75) return 'bg-amber-500'
  return 'bg-zinc-900'
}

export function formatChartTime(tsSec: number, range: string): string {
  const d = new Date(tsSec * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  if (range === '7d' || range === '30d' || range === 'custom') {
    return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
  }
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function trafficModeLabel(mode?: TrafficMode | string): string {
  switch (mode) {
    case 'out':
      return '仅出站'
    case 'in':
      return '仅入站'
    case 'max':
      return '单向最大'
    default:
      return '双向合计'
  }
}

export function trafficModeShort(mode?: TrafficMode | string): string {
  switch (mode) {
    case 'out':
      return '出站'
    case 'in':
      return '入站'
    case 'max':
      return '单向'
    default:
      return '双向'
  }
}

export function formatDateShort(tsSec?: number): string {
  if (!tsSec) return '-'
  const d = new Date(tsSec * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function daysUntil(tsSec?: number): number {
  if (!tsSec) return 0
  const diff = tsSec * 1000 - Date.now()
  return Math.max(0, Math.ceil(diff / 86400000))
}

export function splitQuotaBytes(bytes: number): { value: string; unit: 'GB' | 'TB' } {
  if (!bytes || bytes <= 0) return { value: '', unit: 'GB' }
  if (bytes >= TIB && bytes % TIB === 0) {
    return { value: String(bytes / TIB), unit: 'TB' }
  }
  if (bytes >= TIB && Math.abs(bytes / TIB - Math.round((bytes / TIB) * 100) / 100) < 0.001) {
    const tb = bytes / TIB
    if (Number.isInteger(tb * 10)) {
      return { value: String(Number(tb.toFixed(2))), unit: 'TB' }
    }
  }
  return { value: String(Number((bytes / GIB).toFixed(2))), unit: 'GB' }
}

export function toQuotaBytes(value: string, unit: 'GB' | 'TB'): number {
  const n = Number(value)
  if (!Number.isFinite(n) || n <= 0) return 0
  return Math.round(n * (unit === 'TB' ? TIB : GIB))
}

export function currencySymbol(code?: string): string {
  switch ((code || 'CNY').toUpperCase()) {
    case 'USD':
      return '$'
    case 'EUR':
      return '€'
    case 'HKD':
      return 'HK$'
    case 'JPY':
      return '¥'
    default:
      return '¥'
  }
}

export function billingCycleLabel(cycle?: string): string {
  switch (cycle) {
    case 'monthly':
      return '月付'
    case 'quarterly':
      return '季付'
    case 'semiannual':
      return '半年付'
    case 'annual':
      return '年付'
    case 'onetime':
      return '一次性'
    default:
      return ''
  }
}

export function monthlyEquivalent(price?: number, cycle?: string): number {
  if (!price || price <= 0) return 0
  switch (cycle) {
    case 'monthly':
      return price
    case 'quarterly':
      return price / 3
    case 'semiannual':
      return price / 6
    case 'annual':
      return price / 12
    default:
      return 0
  }
}

export function formatFullDate(tsSec?: number): string {
  if (!tsSec || tsSec <= 0) return ''
  const d = new Date(tsSec * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function expiryDaysLeft(tsSec?: number): number | null {
  if (!tsSec || tsSec <= 0) return null
  return Math.ceil((tsSec * 1000 - Date.now()) / 86400000)
}

export function splitTags(raw?: string): string[] {
  if (!raw) return []
  return raw
    .split(/[,，|;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

