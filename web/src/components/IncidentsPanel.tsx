import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { Alert, Badge, Button, EmptyState, Input, Segmented, Select, Switch, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { Incident } from '../types'
import { ConfirmModal, Modal } from './Modal'
import { TablePagination, usePagination } from './TablePagination'

function tsToInput(ts: number): string {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function inputToTs(v: string): number {
  if (!v) return 0
  const ms = new Date(v).getTime()
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : 0
}

function fmtRange(inc: Incident, t: (s: string) => string): string {
  const fmt = (ts: number) => (ts ? tsToInput(ts).replace('T', ' ') : '')
  if (!inc.starts_at && !inc.ends_at) return t('永久有效')
  if (inc.ends_at) return `${fmt(inc.starts_at)} ~ ${fmt(inc.ends_at)}`
  return `${fmt(inc.starts_at)} ~ ${t('永久有效')}`
}

function kindLabel(kind: string, t: (s: string) => string): string {
  if (kind === 'maintenance') return t('维护')
  if (kind === 'incident') return t('事件')
  return t('公告')
}

function levelLabel(level: string, t: (s: string) => string): string {
  if (level === 'critical') return t('严重')
  if (level === 'warning') return t('警告')
  return t('信息')
}

interface FormState {
  title: string
  message: string
  kind: string
  level: string
  starts_at: string
  ends_at: string
  active: boolean
}

function emptyForm(): FormState {
  return {
    title: '',
    message: '',
    kind: 'notice',
    level: 'info',
    starts_at: tsToInput(Math.floor(Date.now() / 1000)),
    ends_at: '',
    active: true,
  }
}

export function IncidentsPanel({
  onChanged,
  createSignal = 0,
}: {
  onChanged?: () => void
  createSignal?: number
} = {}) {
  const { t } = useI18n()
  const [items, setItems] = useState<Incident[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [modalError, setModalError] = useState('')
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<Incident | null>(null)
  const [form, setForm] = useState<FormState>(emptyForm())
  const [saving, setSaving] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<Incident | null>(null)
  const [deleting, setDeleting] = useState(false)
  const pager = usePagination(items, 10)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.adminListIncidents()
      setItems(res.incidents ?? [])
      setError('')
    } catch (err) {
      setError(err instanceof Error ? err.message : t('操作失败'))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    if (createSignal > 0) {
      setEditing(null)
      setForm(emptyForm())
      setModalError('')
      setModalOpen(true)
    }
  }, [createSignal])

  function openCreate() {
    setEditing(null)
    setForm(emptyForm())
    setModalError('')
    setModalOpen(true)
  }

  function openEdit(inc: Incident) {
    setEditing(inc)
    setForm({
      title: inc.title,
      message: inc.message,
      kind: inc.kind,
      level: inc.level,
      starts_at: tsToInput(inc.starts_at),
      ends_at: tsToInput(inc.ends_at),
      active: inc.active,
    })
    setModalError('')
    setModalOpen(true)
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!form.title.trim()) {
      setModalError(t('请填写标题'))
      return
    }
    setSaving(true)
    setModalError('')
    try {
      const payload = {
        title: form.title.trim(),
        message: form.message.trim(),
        kind: form.kind,
        level: form.level,
        starts_at: inputToTs(form.starts_at) || Math.floor(Date.now() / 1000),
        ends_at: inputToTs(form.ends_at),
        active: form.active,
      }
      if (editing) {
        await api.adminUpdateIncident(editing.id, payload)
      } else {
        await api.adminCreateIncident(payload)
      }
      toast.success(t('事件公告已保存'))
      setModalOpen(false)
      await load()
      onChanged?.()
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('保存失败')
      setModalError(msg)
      toast.danger(msg)
    } finally {
      setSaving(false)
    }
  }

  async function confirmDelete() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await api.adminDeleteIncident(deleteTarget.id)
      toast.success(t('事件公告已删除'))
      setDeleteTarget(null)
      await load()
      onChanged?.()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
    } finally {
      setDeleting(false)
    }
  }

  return (
    <div className="space-y-4">
      {error && (
        <Alert tone="danger" closable onClose={() => setError('')}>
          {error}
        </Alert>
      )}

      <p className="px-1 text-xs ph-text-3">{t('维护窗口期间会暂停全部告警评估与通知')}</p>

      <div className="ph-card overflow-hidden">
        {loading ? (
          <div className="py-12 text-center text-xs ph-text-3">{t('加载中...')}</div>
        ) : items.length === 0 ? (
          <div className="py-10">
            <EmptyState
              size="sm"
              title={t('暂无事件或维护公告')}
              description={t('发布的事件、公告和维护窗口会显示在监控首页顶部公告区')}
              actions={
                <Button type="button" variant="primary" size="sm" onClick={openCreate}>
                  <Plus className="w-3.5 h-3.5" />
                  {t('新增事件 / 公告')}
                </Button>
              }
            />
          </div>
        ) : (
          <>
            {/* Mobile Incident Cards */}
            <div className="md:hidden divide-y" style={{ borderColor: 'var(--ok-line)' }}>
              {pager.items.map((inc) => (
                <div key={inc.id} className="p-4 space-y-2.5">
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge tone={inc.kind === 'maintenance' ? 'warning' : inc.kind === 'incident' ? 'danger' : 'neutral'}>
                        {kindLabel(inc.kind, t)}
                      </Badge>
                      <Badge tone={inc.level === 'critical' ? 'danger' : inc.level === 'warning' ? 'warning' : 'info'}>
                        {levelLabel(inc.level, t)}
                      </Badge>
                      <Badge tone={inc.active ? 'success' : 'neutral'} dot>
                        {inc.active ? t('启用') : t('停用')}
                      </Badge>
                    </div>
                    <div className="font-medium text-sm ph-text break-words">{inc.title}</div>
                    {inc.message && (
                      <div className="text-xs ph-text-2 whitespace-pre-wrap break-words">{inc.message}</div>
                    )}
                    <div className="text-[11px] ph-text-3 tabular">{fmtRange(inc, t)}</div>
                  </div>
                  <div className="flex items-center gap-2 pt-1">
                    <Button type="button" variant="outline" size="sm" className="flex-1" onClick={() => openEdit(inc)}>
                      <Pencil className="w-3 h-3" />
                      {t('编辑')}
                    </Button>
                    <Button type="button" variant="outline" size="sm" iconOnly onClick={() => setDeleteTarget(inc)} aria-label={t('删除事件')}>
                      <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>

            {/* Desktop Incident Table */}
            <div className="hidden md:block overflow-x-auto">
              <table className="w-full text-left text-sm ph-table">
                <thead>
                  <tr className="text-xs">
                    <th className="py-3 px-5">{t('标题')}</th>
                    <th className="py-3 px-4">{t('类型')}</th>
                    <th className="py-3 px-4">{t('级别')}</th>
                    <th className="py-3 px-4">{t('时间范围')}</th>
                    <th className="py-3 px-4">{t('状态')}</th>
                    <th className="py-3 px-5 text-right">{t('操作')}</th>
                  </tr>
                </thead>
                <tbody>
                  {pager.items.map((inc) => (
                    <tr key={inc.id} className="ph-row-hover">
                      <td className="py-3 px-5">
                        <div className="font-medium ph-text">{inc.title}</div>
                        {inc.message && <div className="text-[11px] ph-text-3 mt-1 max-w-md whitespace-pre-wrap break-words">{inc.message}</div>}
                      </td>
                      <td className="py-3 px-4">
                        <Badge tone={inc.kind === 'maintenance' ? 'warning' : inc.kind === 'incident' ? 'danger' : 'neutral'}>
                          {kindLabel(inc.kind, t)}
                        </Badge>
                      </td>
                      <td className="py-3 px-4">
                        <Badge tone={inc.level === 'critical' ? 'danger' : inc.level === 'warning' ? 'warning' : 'info'}>
                          {levelLabel(inc.level, t)}
                        </Badge>
                      </td>
                      <td className="py-3 px-4 text-xs ph-text-2 tabular whitespace-nowrap">{fmtRange(inc, t)}</td>
                      <td className="py-3 px-4">
                        <Badge tone={inc.active ? 'success' : 'neutral'} dot>
                          {inc.active ? t('启用') : t('停用')}
                        </Badge>
                      </td>
                      <td className="py-3 px-5 text-right">
                        <div className="inline-flex items-center gap-1.5">
                          <Button type="button" variant="outline" size="sm" onClick={() => openEdit(inc)}>
                            <Pencil className="w-3 h-3" />
                            {t('编辑')}
                          </Button>
                          <Button type="button" variant="ghost" size="sm" iconOnly onClick={() => setDeleteTarget(inc)} aria-label={t('删除事件')}>
                            <Trash2 className="w-3.5 h-3.5" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <TablePagination
              total={pager.total}
              page={pager.page}
              pageSize={pager.pageSize}
              onPageChange={pager.setPage}
              onPageSizeChange={pager.setPageSize}
            />
          </>
        )}
      </div>

      <Modal
        open={modalOpen}
        title={editing ? t('编辑事件') : t('新增事件 / 公告')}
        subtitle={t('发布后会展示在监控首页顶部公告区')}
        maxWidth="md"
        onClose={() => setModalOpen(false)}
      >
        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="block text-xs ph-text-2 mb-1.5">{t('标题')} *</label>
            <Input size="sm" value={form.title} onChange={(v) => setForm((p) => ({ ...p, title: v }))} required autoFocus />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs ph-text-2 mb-1.5">{t('类型')}</label>
              <Select
                size="sm"
                block
                value={form.kind}
                onChange={(v) => setForm((p) => ({ ...p, kind: String(v) }))}
                options={[
                  { value: 'notice', label: t('公告') },
                  { value: 'incident', label: t('事件') },
                  { value: 'maintenance', label: t('维护') },
                ]}
              />
            </div>
            <div>
              <label className="block text-xs ph-text-2 mb-1.5">{t('级别')}</label>
              <Segmented
                size="sm"
                block
                value={form.level}
                onChange={(v) => setForm((p) => ({ ...p, level: String(v) }))}
                options={[
                  { value: 'info', label: t('信息') },
                  { value: 'warning', label: t('警告') },
                  { value: 'critical', label: t('严重') },
                ]}
              />
            </div>
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">{t('内容')}</label>
            <textarea
              className="w-full min-h-24 rounded-[var(--ok-r-2)] border ph-border bg-transparent px-3 py-2 text-xs ph-text outline-none focus:border-[var(--ok-accent)]"
              value={form.message}
              onChange={(e) => setForm((p) => ({ ...p, message: e.target.value }))}
              maxLength={2000}
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs ph-text-2 mb-1.5">{t('开始时间')}</label>
              <Input
                size="sm"
                type="datetime-local"
                value={form.starts_at}
                onChange={(v) => setForm((p) => ({ ...p, starts_at: v }))}
              />
            </div>
            <div>
              <label className="block text-xs ph-text-2 mb-1.5">{t('结束时间')} ({t('可留空')})</label>
              <Input
                size="sm"
                type="datetime-local"
                value={form.ends_at}
                onChange={(v) => setForm((p) => ({ ...p, ends_at: v }))}
                clearable
              />
            </div>
          </div>

          <div className="flex items-center justify-between pt-1">
            <span className="text-xs ph-text-2">{t('启用')}</span>
            <Switch size="sm" checked={form.active} onChange={(v) => setForm((p) => ({ ...p, active: v }))} aria-label={t('启用')} />
          </div>

          {modalError && <Alert tone="danger">{modalError}</Alert>}

          <div className="pt-2 flex items-center justify-end gap-2">
            <Button type="button" variant="soft" size="sm" onClick={() => setModalOpen(false)}>
              {t('取消')}
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={saving}>
              {editing ? t('保存修改') : t('创建')}
            </Button>
          </div>
        </form>
      </Modal>

      <ConfirmModal
        open={Boolean(deleteTarget)}
        title={t('删除事件')}
        description={t('确认删除该事件或维护窗口吗？')}
        confirmText={t('确认删除')}
        danger
        loading={deleting}
        onConfirm={() => void confirmDelete()}
        onClose={() => {
          if (!deleting) setDeleteTarget(null)
        }}
      />
    </div>
  )
}
