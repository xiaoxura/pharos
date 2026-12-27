import type { ReactNode } from 'react'
import { Skeleton } from 'oink-ui'
import { useI18n } from '../i18n'
import { Logo } from './Logo'

interface DashboardToolbarSkeletonProps {
  actionSlot?: ReactNode
}

interface NodeListSkeletonProps {
  count?: number
}

interface AppBootSkeletonProps {
  page: 'dashboard' | 'detail' | 'admin'
  viewMode: 'card' | 'table'
  count?: number
}

export function DashboardKpiSkeleton() {
  const { t } = useI18n()
  const items = [
    { label: t('在线节点'), width: 76 },
    { label: t('平均 CPU / 内存'), width: 124 },
    { label: t('总实时下行'), width: 96 },
    { label: t('总实时上行'), width: 96 },
  ]

  return (
    <div
      className="grid grid-cols-2 lg:grid-cols-4 gap-2.5 sm:gap-3.5"
      aria-busy="true"
      aria-label={t('加载中...')}
    >
      {items.map((item) => (
        <div key={item.label} className="ph-card p-3.5 sm:p-4 min-w-0">
          <div className="text-[11px] sm:text-xs ph-text-3 truncate">{item.label}</div>
          <div className="h-6 sm:h-7 flex items-center mt-1">
            <Skeleton width={item.width} height={20} />
          </div>
        </div>
      ))}
    </div>
  )
}

export function DashboardToolbarSkeleton({ actionSlot }: DashboardToolbarSkeletonProps) {
  return (
    <div
      className="flex flex-col sm:flex-row sm:flex-wrap sm:items-center sm:justify-between gap-2.5 sm:gap-3"
      aria-busy="true"
    >
      <div className="flex items-center gap-1.5 overflow-hidden">
        <Skeleton width={68} height={28} className="rounded-full shrink-0" />
        <Skeleton width={76} height={28} className="rounded-full shrink-0" />
        <Skeleton width={64} height={28} className="rounded-full shrink-0" />
      </div>

      <div className="flex items-center justify-between sm:justify-end gap-2 w-full sm:w-auto sm:ml-auto">
        <div className="flex items-center gap-2 min-w-0">
          <Skeleton width={88} height={32} className="rounded-[var(--ok-r-1)] shrink-0" />
          <Skeleton width={104} height={32} className="rounded-[var(--ok-r-1)] shrink-0" />
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <Skeleton width={64} height={32} className="rounded-[var(--ok-r-1)] shrink-0" />
          {actionSlot}
        </div>
      </div>
    </div>
  )
}

function NodeCardSkeletonItem() {
  return (
    <div className="ph-card p-4 space-y-3.5 flex flex-col h-full">
      {/* Header: dot + node name | star + distro + flag */}
      <div className="flex items-center justify-between gap-2.5">
        <div className="flex items-center gap-2 min-w-0 flex-1">
          <Skeleton variant="circle" width={16} height={16} />
          <Skeleton width="54%" height={15} />
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <Skeleton variant="circle" width={16} height={16} />
          <Skeleton variant="circle" width={16} height={16} />
          <Skeleton width={18} height={13} className="rounded-[3px]" />
        </div>
      </div>

      {/* 2x2 Resource Grid */}
      <div className="grid grid-cols-2 gap-x-4 gap-y-3">
        {[0, 1, 2, 3].map((idx) => (
          <div key={idx} className="space-y-1.5 min-w-0">
            <div className="flex items-center justify-between gap-1">
              <Skeleton width={46} height={11} />
              <Skeleton width={34} height={11} />
            </div>
            <Skeleton width="100%" height={6} className="rounded-full" />
            <Skeleton width="72%" height={10} />
          </div>
        ))}
      </div>

      {/* 3 Mini Stat Sub-cards */}
      <div className="grid grid-cols-3 gap-2">
        {[0, 1, 2].map((idx) => (
          <div key={idx} className="ph-subcard px-2.5 py-2 space-y-1.5 min-w-0">
            <Skeleton width="78%" height={11} />
            <Skeleton width="66%" height={11} />
          </div>
        ))}
      </div>

      {/* 2 Probe Sub-cards */}
      <div className="grid grid-cols-2 gap-2">
        {[0, 1].map((panel) => (
          <div key={panel} className="ph-subcard p-2.5 space-y-2 min-w-0">
            <div className="flex items-center justify-between gap-1">
              <Skeleton width={28} height={10} />
              <Skeleton width={24} height={10} />
            </div>
            {[0, 1].map((row) => (
              <div key={row} className="space-y-1">
                <div className="flex items-center justify-between gap-1">
                  <Skeleton width={36} height={10} />
                  <Skeleton width={32} height={10} />
                </div>
                <Skeleton width="100%" height={8} className="rounded-[2px]" />
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  )
}

export function NodeCardsSkeleton({ count = 6 }: NodeListSkeletonProps) {
  const { t } = useI18n()
  const safeCount = Math.max(1, Math.min(count, 12))

  return (
    <div
      className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3 sm:gap-4"
      aria-busy="true"
      aria-label={t('加载中...')}
    >
      {Array.from({ length: safeCount }, (_, idx) => (
        <NodeCardSkeletonItem key={idx} />
      ))}
    </div>
  )
}

export function NodeTableSkeleton({ count = 6 }: NodeListSkeletonProps) {
  const { lang, t } = useI18n()
  const safeCount = Math.max(1, Math.min(count, 12))
  const col3ThWidth = lang === 'en' ? 'w-[224px]' : 'w-[208px]'
  const probeLabelColWidth = lang === 'en' ? 'w-[58px]' : 'w-[40px]'

  return (
    <div className="ph-card overflow-hidden" aria-busy="true" aria-label={t('加载中...')}>
      <div className="overflow-x-auto">
        <table className="w-full min-w-[840px] text-left text-xs ph-table">
          <thead>
            <tr>
              <th className="py-2.5 pl-4 pr-3">{t('节点')}</th>
              <th className="py-2.5 px-3 w-[208px] whitespace-nowrap">{t('CPU / 内存')}</th>
              <th className={`py-2.5 px-3 ${col3ThWidth} whitespace-nowrap`}>
                {t('硬盘 / 流量')}
              </th>
              <th className="py-2.5 pl-3 pr-2 w-[112px] whitespace-nowrap">{t('实时网速')}</th>
              <th className={`py-2.5 pl-2 pr-1 ${probeLabelColWidth}`} />
              {[0, 1, 2].map((col) => (
                <th
                  key={col}
                  className={`py-2.5 text-center pl-1.5 ${
                    col === 2 ? 'pr-4 w-[90px]' : 'pr-1.5 w-[80px]'
                  }`}
                >
                  <div className="flex justify-center">
                    <Skeleton width={40} height={11} />
                  </div>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {Array.from({ length: safeCount }, (_, idx) => (
              <tr key={idx}>
                <td className="py-2.5 pl-4 pr-3 align-middle">
                  <div className="space-y-1.5 min-w-[170px]">
                    <div className="h-[22px] flex items-center gap-2">
                      <Skeleton variant="circle" width={16} height={16} />
                      <Skeleton width={116} height={13} />
                    </div>
                    <div className="h-[22px] flex items-center gap-2">
                      <Skeleton variant="circle" width={14} height={14} />
                      <Skeleton variant="circle" width={14} height={14} />
                      <Skeleton width={17} height={12} className="rounded-[2px]" />
                    </div>
                  </div>
                </td>

                <td className="py-2.5 px-3 align-middle">
                  <div className="space-y-1.5 min-w-[176px]">
                    {[0, 1].map((row) => (
                      <div key={row} className="h-[22px] flex items-center gap-2">
                        <Skeleton width={42} height={11} className="shrink-0" />
                        <Skeleton width="100%" height={6} className="rounded-full flex-1" />
                        <Skeleton width={36} height={11} className="shrink-0" />
                      </div>
                    ))}
                  </div>
                </td>

                <td className="py-2.5 px-3 align-middle">
                  <div className="space-y-1.5 min-w-[176px]">
                    {[0, 1].map((row) => (
                      <div key={row} className="h-[22px] flex items-center gap-2">
                        <Skeleton width={42} height={11} className="shrink-0" />
                        <Skeleton width="100%" height={6} className="rounded-full flex-1" />
                        <Skeleton width={36} height={11} className="shrink-0" />
                      </div>
                    ))}
                  </div>
                </td>

                <td className="py-2.5 pl-3 pr-2 align-middle">
                  <div className="space-y-1.5">
                    <div className="h-[22px] flex items-center">
                      <Skeleton width={68} height={11} />
                    </div>
                    <div className="h-[22px] flex items-center">
                      <Skeleton width={64} height={11} />
                    </div>
                  </div>
                </td>

                <td className={`py-2.5 pl-2 pr-1 align-middle ${probeLabelColWidth}`}>
                  <div className="space-y-1.5">
                    <div className="h-[22px] flex items-center justify-end">
                      <Skeleton width={24} height={10} />
                    </div>
                    <div className="h-[22px] flex items-center justify-end">
                      <Skeleton width={24} height={10} />
                    </div>
                  </div>
                </td>

                {[0, 1, 2].map((col) => (
                  <td
                    key={col}
                    className={`py-2.5 align-middle pl-1.5 ${
                      col === 2 ? 'pr-4 w-[90px]' : 'pr-1.5 w-[80px]'
                    }`}
                  >
                    <div className="space-y-1.5">
                      <div className="h-[22px] ph-subcard px-1.5 flex items-center justify-center">
                        <Skeleton width={38} height={10} />
                      </div>
                      <div className="h-[22px] ph-subcard px-1.5 flex items-center justify-center">
                        <Skeleton width={32} height={10} />
                      </div>
                    </div>
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

export function NodeDetailSkeleton() {
  const { t } = useI18n()

  return (
    <div className="space-y-4 sm:space-y-5" aria-busy="true" aria-label={t('加载中...')}>
      {/* Action bar */}
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5 sm:gap-3">
        <Skeleton width={76} height={32} className="rounded-[var(--ok-r-1)]" />
        <div className="flex items-center gap-2">
          <Skeleton width={260} height={32} className="rounded-[var(--ok-r-1)] max-w-full" />
          <Skeleton width={32} height={32} className="rounded-[var(--ok-r-1)] shrink-0" />
        </div>
      </div>

      {/* Node identity card */}
      <div className="ph-card p-4 sm:p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-center gap-2 min-w-0">
            <Skeleton variant="circle" width={12} height={12} />
            <Skeleton width={160} height={20} />
            <Skeleton width={56} height={20} className="rounded-full" />
            <Skeleton width={68} height={20} className="rounded-full" />
          </div>
          <div className="flex items-center gap-2">
            <Skeleton width={88} height={20} className="rounded-full" />
            <Skeleton width={104} height={20} className="rounded-full" />
          </div>
        </div>
        <div className="pt-2.5 border-t ph-border flex flex-wrap items-center justify-between gap-2">
          <Skeleton width={240} height={13} />
          <Skeleton width={140} height={18} className="rounded-full" />
        </div>
      </div>

      {/* Resource summary strip */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-2.5 sm:gap-3.5">
        {[0, 1, 2, 3].map((idx) => (
          <div key={idx} className="ph-card p-3.5 sm:p-4 space-y-2.5">
            <div className="flex items-center justify-between">
              <Skeleton width={56} height={12} />
              <Skeleton width={40} height={14} />
            </div>
            <Skeleton width="100%" height={6} className="rounded-full" />
            <Skeleton width="68%" height={11} />
          </div>
        ))}
      </div>

      {/* Chart placeholders */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-3 sm:gap-4">
        {[0, 1].map((idx) => (
          <div key={idx} className="ph-card p-4 sm:p-5 space-y-3">
            <div className="flex items-center justify-between">
              <Skeleton width={120} height={15} />
              <Skeleton width={72} height={12} />
            </div>
            <Skeleton variant="rect" width="100%" height={200} />
          </div>
        ))}
      </div>
    </div>
  )
}

export function AdminBootSkeleton() {
  const { t } = useI18n()

  return (
    <div
      className="min-h-screen flex flex-col md:flex-row ph-canvas"
      aria-busy="true"
      aria-label={t('加载中...')}
    >
      <aside className="hidden md:flex md:w-60 xl:w-64 shrink-0 ph-surface border-r ph-border flex-col h-screen">
        <div className="h-14 px-4 border-b ph-border flex items-center gap-2.5">
          <Logo className="w-7 h-7 rounded-[var(--ok-r-1)] shrink-0" />
          <Skeleton width={88} height={15} />
        </div>
        <div className="p-3 space-y-2 flex-1">
          {[0, 1, 2, 3, 4, 5].map((idx) => (
            <div key={idx} className="h-9 px-2.5 flex items-center gap-2.5">
              <Skeleton variant="circle" width={16} height={16} />
              <Skeleton width={idx % 2 === 0 ? 84 : 96} height={13} />
            </div>
          ))}
        </div>
      </aside>

      <div className="flex-1 min-w-0 flex flex-col">
        <header className="h-14 px-4 sm:px-6 ph-surface border-b ph-border flex items-center justify-between gap-3">
          <Skeleton width={120} height={16} />
          <div className="flex items-center gap-2">
            <Skeleton width={32} height={32} className="rounded-[var(--ok-r-1)]" />
            <Skeleton width={32} height={32} className="rounded-[var(--ok-r-1)]" />
            <Skeleton width={76} height={32} className="rounded-[var(--ok-r-1)]" />
          </div>
        </header>
        <main className="flex-1 p-4 sm:p-6 max-w-6xl w-full mx-auto space-y-4">
          <div className="flex items-center justify-between gap-3">
            <Skeleton width={160} height={24} />
            <Skeleton width={96} height={32} className="rounded-[var(--ok-r-1)]" />
          </div>
          <NodeTableSkeleton count={5} />
        </main>
      </div>
    </div>
  )
}

export function AppBootSkeleton({ page, viewMode, count = 6 }: AppBootSkeletonProps) {
  const { t } = useI18n()

  if (page === 'admin') {
    return <AdminBootSkeleton />
  }

  return (
    <div className="min-h-screen ph-canvas flex flex-col" aria-busy="true" aria-label={t('加载中...')}>
      <header className="sticky top-0 z-30 ph-surface border-b ph-border pt-[env(safe-area-inset-top)]">
        <div className="max-w-6xl mx-auto px-3 sm:px-6 h-13 sm:h-14 flex items-center justify-between gap-2 sm:gap-4">
          <div className="flex items-center gap-2 sm:gap-3 min-w-0">
            <Logo className="w-7 h-7 rounded-[var(--ok-r-1)] shrink-0" />
            <Skeleton width={72} height={15} />
            <Skeleton width={68} height={22} className="hidden sm:block rounded-full" />
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            <Skeleton width={28} height={28} className="rounded-[var(--ok-r-1)]" />
            <Skeleton width={28} height={28} className="rounded-[var(--ok-r-1)]" />
            <Skeleton width={72} height={32} className="rounded-[var(--ok-r-1)]" />
          </div>
        </div>
      </header>

      <main className="flex-1 max-w-6xl w-full mx-auto px-3.5 sm:px-6 py-4 sm:py-7">
        {page === 'detail' ? (
          <NodeDetailSkeleton />
        ) : (
          <div className="space-y-4 sm:space-y-6">
            <DashboardKpiSkeleton />
            <DashboardToolbarSkeleton />
            {viewMode === 'table' ? (
              <NodeTableSkeleton count={count} />
            ) : (
              <NodeCardsSkeleton count={count} />
            )}
          </div>
        )}
      </main>

      <footer className="max-w-6xl w-full mx-auto px-4 sm:px-6 pt-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))] flex items-center justify-between gap-2">
        <Skeleton width={96} height={12} />
        <Skeleton width={108} height={12} />
      </footer>
    </div>
  )
}
