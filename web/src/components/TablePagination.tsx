import { useCallback, useEffect, useMemo, useState } from 'react'
import { Pagination, Select } from 'oink-ui'
import { useI18n } from '../i18n'

export function usePagination<T>(items: T[], defaultPageSize = 10) {
  const [page, setPage] = useState(1)
  const [pageSize, setPageSizeState] = useState(defaultPageSize)

  const total = items.length
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, page), totalPages)

  useEffect(() => {
    if (page !== safePage) {
      setPage(safePage)
    }
  }, [page, safePage])

  const setPageSize = useCallback((next: number) => {
    setPageSizeState(next)
    setPage(1)
  }, [])

  const sliced = useMemo(() => {
    const startIdx = (safePage - 1) * pageSize
    return items.slice(startIdx, startIdx + pageSize)
  }, [items, safePage, pageSize])

  const start = total === 0 ? 0 : (safePage - 1) * pageSize + 1
  const end = Math.min(total, safePage * pageSize)

  return {
    page: safePage,
    setPage,
    pageSize,
    setPageSize,
    total,
    totalPages,
    items: sliced,
    start,
    end,
  }
}

interface TablePaginationProps {
  total: number
  page: number
  pageSize: number
  pageSizeOptions?: number[]
  onPageChange: (page: number) => void
  onPageSizeChange: (pageSize: number) => void
  borderTop?: boolean
  className?: string
}

export function TablePagination({
  total,
  page,
  pageSize,
  pageSizeOptions = [10, 20, 50],
  onPageChange,
  onPageSizeChange,
  borderTop = true,
  className = '',
}: TablePaginationProps) {
  const { t, tf } = useI18n()
  if (total <= 0) return null

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, page), totalPages)
  const start = (safePage - 1) * pageSize + 1
  const end = Math.min(total, safePage * pageSize)

  return (
    <div
      className={`flex flex-wrap items-center justify-between gap-2.5 px-4 sm:px-5 py-2.5 text-xs ph-text-3 ${
        borderTop ? 'border-t ph-border' : ''
      } ${className}`}
    >
      <div className="flex flex-wrap items-center gap-2.5">
        <span className="tabular whitespace-nowrap">
          {tf('第 {0}-{1} 条，共 {2} 条', start, end, total)}
        </span>
        <div className="min-w-[126px]">
          <Select
            size="sm"
            block
            value={String(pageSize)}
            onChange={(v) => {
              const n = Number(v)
              if (Number.isFinite(n) && n > 0) onPageSizeChange(n)
            }}
            options={pageSizeOptions.map((n) => ({
              value: String(n),
              label: tf('{0} 条/页', n),
            }))}
            aria-label={t('每页条数')}
          />
        </div>
      </div>
      <Pagination
        size="sm"
        count={totalPages}
        page={safePage}
        onChange={onPageChange}
        label={t('分页')}
      />
    </div>
  )
}
