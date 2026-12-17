import { useEffect, useState, type FormEvent } from 'react'
import { Check, FolderKanban, Pencil, Plus, Trash2 } from 'lucide-react'
import { Alert, Badge, Button, EmptyState, Input, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AdminNode, NodeGroup } from '../types'
import { ConfirmModal, Modal } from './Modal'

interface Props {
  open: boolean
  groups: NodeGroup[]
  nodes: AdminNode[]
  onClose: () => void
  onChanged: () => Promise<void> | void
}

export function NodeGroupModal({ open, groups, nodes, onClose, onChanged }: Props) {
  const { t, tf } = useI18n()
  const [editing, setEditing] = useState<NodeGroup | null>(null)
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [sortOrder, setSortOrder] = useState('0')
  const [selectedNodeIds, setSelectedNodeIds] = useState<string[]>([])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<NodeGroup | null>(null)
  const [deleting, setDeleting] = useState(false)

  useEffect(() => {
    if (!open) return
    setEditing(null)
    setCreating(false)
    setName('')
    setSortOrder('0')
    setSelectedNodeIds([])
    setError('')
    setDeleteTarget(null)
  }, [open])

  function startCreate() {
    setEditing(null)
    setCreating(true)
    setName('')
    setSortOrder(String(groups.length))
    setSelectedNodeIds([])
    setError('')
  }

  function startEdit(g: NodeGroup) {
    setCreating(false)
    setEditing(g)
    setName(g.name)
    setSortOrder(String(g.sort_order))
    setSelectedNodeIds(nodes.filter((n) => n.group_name === g.name).map((n) => n.id))
    setError('')
  }

  function cancelForm() {
    setCreating(false)
    setEditing(null)
    setError('')
  }

  function toggleNode(id: string) {
    setSelectedNodeIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    )
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const trimmed = name.trim()
    if (!trimmed) {
      setError(t('请填写分组名称'))
      return
    }
    setSaving(true)
    setError('')
    try {
      const payload = {
        name: trimmed,
        sort_order: Number(sortOrder) || 0,
        node_ids: selectedNodeIds,
      }
      if (editing) {
        await api.adminUpdateNodeGroup(editing.id, payload)
        toast.success(tf('分组「{0}」已更新', trimmed))
      } else {
        await api.adminCreateNodeGroup(payload)
        toast.success(tf('分组「{0}」已创建', trimmed))
      }
      setCreating(false)
      setEditing(null)
      await onChanged()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('保存失败'))
    } finally {
      setSaving(false)
    }
  }

  async function handleConfirmDelete() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await api.adminDeleteNodeGroup(deleteTarget.id)
      toast.success(tf('已删除分组「{0}」', deleteTarget.name))
      if (editing?.id === deleteTarget.id) {
        setEditing(null)
      }
      setDeleteTarget(null)
      await onChanged()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  const formActive = creating || editing !== null

  return (
    <>
      <Modal
        open={open}
        title={t('节点分组管理')}
        subtitle={t('管理分组名称、排序权重与成员节点；删除分组不会删除节点')}
        maxWidth="lg"
        onClose={onClose}
      >
        <div className="space-y-4">
          {!formActive && (
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs ph-text-3 tabular">
                {tf('共 {0} 个分组', groups.length)}
              </span>
              <Button type="button" variant="primary" size="sm" onClick={startCreate}>
                <Plus className="w-3.5 h-3.5" />
                {t('新建分组')}
              </Button>
            </div>
          )}

          {formActive ? (
            <form onSubmit={handleSubmit} className="space-y-4">
              <div className="flex items-center justify-between gap-2 pb-2 border-b ph-border">
                <span className="text-xs font-medium ph-text">
                  {editing ? tf('编辑分组：{0}', editing.name) : t('新建分组')}
                </span>
                <button
                  type="button"
                  onClick={cancelForm}
                  className="text-xs ph-text-3 hover:ph-text cursor-pointer"
                >
                  {t('返回列表')}
                </button>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
                <div className="sm:col-span-8">
                  <label className="block text-xs ph-text-2 mb-1.5">{t('分组名称')} *</label>
                  <Input
                    size="sm"
                    value={name}
                    onChange={setName}
                    placeholder={t('如 国内节点 / 线路机 / 香港')}
                    required
                    autoFocus
                  />
                </div>
                <div className="sm:col-span-4">
                  <label className="block text-xs ph-text-2 mb-1.5">{t('排序权重')}</label>
                  <Input
                    size="sm"
                    type="number"
                    value={sortOrder}
                    onChange={setSortOrder}
                    placeholder="0"
                  />
                </div>
              </div>

              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span className="ph-text-2">
                    {t('成员节点')}
                    <span className="ph-text-3 ml-1.5 tabular">
                      ({selectedNodeIds.length} / {nodes.length})
                    </span>
                  </span>
                  {nodes.length > 0 && (
                    <div className="flex items-center gap-2 text-[11px]">
                      <button
                        type="button"
                        onClick={() => setSelectedNodeIds(nodes.map((n) => n.id))}
                        className="text-[var(--ok-accent-deep)] hover:underline cursor-pointer"
                      >
                        {t('全选')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setSelectedNodeIds([])}
                        className="ph-text-3 hover:ph-text cursor-pointer"
                      >
                        {t('清空')}
                      </button>
                    </div>
                  )}
                </div>

                {nodes.length === 0 ? (
                  <div className="text-xs ph-text-3 px-3 py-2.5 rounded-[var(--ok-r-2)] bg-[var(--ok-fill)]">
                    {t('暂无监控节点，创建节点时可直接选择此分组')}
                  </div>
                ) : (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 max-h-48 overflow-y-auto pr-0.5">
                    {nodes.map((n) => {
                      const checked = selectedNodeIds.includes(n.id)
                      const otherGroup =
                        n.group_name && (!editing || n.group_name !== editing.name)
                          ? n.group_name
                          : ''
                      return (
                        <button
                          key={n.id}
                          type="button"
                          onClick={() => toggleNode(n.id)}
                          aria-pressed={checked}
                          className={`flex items-center gap-2 px-2.5 py-2 rounded-[var(--ok-r-2)] border text-left transition-colors cursor-pointer ${
                            checked
                              ? 'border-[var(--ok-accent)] bg-[color-mix(in_srgb,var(--ok-accent)_8%,transparent)]'
                              : 'ph-border hover:bg-[var(--ok-hover)]'
                          }`}
                        >
                          <span
                            className={`w-4 h-4 rounded-[4px] border flex items-center justify-center shrink-0 transition-colors ${
                              checked
                                ? 'bg-[var(--ok-accent)] border-[var(--ok-accent)] text-[var(--ok-on-accent)]'
                                : 'border-[var(--ok-line-2)]'
                            }`}
                          >
                            {checked && <Check className="w-3 h-3 stroke-[2.5]" />}
                          </span>
                          <span className="min-w-0 flex-1 truncate text-xs ph-text">{n.name}</span>
                          {otherGroup && (
                            <Badge tone="neutral" className="shrink-0">
                              {otherGroup}
                            </Badge>
                          )}
                        </button>
                      )
                    })}
                  </div>
                )}
              </div>

              {error && <Alert tone="danger">{error}</Alert>}

              <div className="pt-2 border-t ph-border flex items-center justify-end gap-2">
                <Button type="button" variant="soft" size="sm" onClick={cancelForm}>
                  {t('取消')}
                </Button>
                <Button type="submit" variant="primary" size="sm" loading={saving}>
                  {editing ? t('保存修改') : t('创建分组')}
                </Button>
              </div>
            </form>
          ) : groups.length === 0 ? (
            <div className="py-6">
              <EmptyState
                size="sm"
                icon={<FolderKanban className="w-5 h-5" />}
                title={t('还没有创建节点分组')}
                description={t('创建分组后可在首页与控制台快速筛选，并批量调整节点归属')}
                actions={
                  <Button type="button" variant="primary" size="sm" onClick={startCreate}>
                    <Plus className="w-3.5 h-3.5" />
                    {t('创建第一个分组')}
                  </Button>
                }
              />
            </div>
          ) : (
            <div className="divide-y ph-border border rounded-[var(--ok-r-2)] max-h-[50vh] overflow-y-auto">
              {groups.map((g) => {
                const members = nodes.filter((n) => n.group_name === g.name)
                return (
                  <div
                    key={g.id}
                    className="p-3 sm:px-4 flex items-center justify-between gap-3 hover:bg-[var(--ok-hover)] transition-colors"
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-sm font-medium ph-text truncate">{g.name}</span>
                        <Badge tone="neutral">{tf('{0} 台节点', g.node_count)}</Badge>
                        <span className="text-[11px] ph-text-3 tabular">
                          {tf('排序 {0}', g.sort_order)}
                        </span>
                      </div>
                      {members.length > 0 && (
                        <div className="text-[11px] ph-text-3 truncate">
                          {members.map((m) => m.name).join(' · ')}
                        </div>
                      )}
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => startEdit(g)}
                      >
                        <Pencil className="w-3 h-3" />
                        {t('编辑')}
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        iconOnly
                        onClick={() => setDeleteTarget(g)}
                        aria-label={t('删除分组')}
                        title={t('删除分组')}
                      >
                        <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                      </Button>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </Modal>

      <ConfirmModal
        open={deleteTarget !== null}
        title={t('删除分组')}
        description={
          deleteTarget
            ? tf(
                '确定要删除分组「{0}」吗？该分组下的 {1} 台节点不会被删除，将变为未分组状态。',
                deleteTarget.name,
                deleteTarget.node_count,
              )
            : ''
        }
        confirmText={t('确认删除')}
        danger
        loading={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => void handleConfirmDelete()}
      />
    </>
  )
}
