import { useEffect, useState, type FormEvent } from 'react'
import { ChevronDown, ChevronRight, RotateCcw } from 'lucide-react'
import { api } from '../api'
import type { AdminNode, TrafficMode } from '../types'
import { formatBytes, GIB, splitQuotaBytes, toQuotaBytes } from '../utils/format'
import { Modal } from './Modal'

const MODE_OPTIONS: { value: TrafficMode; label: string; hint: string }[] = [
  { value: 'both', label: '双向合计', hint: '入 + 出' },
  { value: 'out', label: '仅出站', hint: '单向' },
  { value: 'in', label: '仅入站', hint: '单向' },
  { value: 'max', label: '单向最大', hint: '取大值' },
]

const QUOTA_PRESETS: { label: string; value: string; unit: 'GB' | 'TB' }[] = [
  { label: '不限', value: '', unit: 'GB' },
  { label: '500 GB', value: '500', unit: 'GB' },
  { label: '1 TB', value: '1', unit: 'TB' },
  { label: '2 TB', value: '2', unit: 'TB' },
  { label: '5 TB', value: '5', unit: 'TB' },
]

interface Props {
  open: boolean
  node: AdminNode | null // null => create mode
  onClose: () => void
  onSaved: (saved: AdminNode, isNew: boolean) => void
  onRequestResetCycle?: (node: AdminNode) => void
}

export function NodeFormModal({
  open,
  node,
  onClose,
  onSaved,
  onRequestResetCycle,
}: Props) {
  const [name, setName] = useState('')
  const [groupName, setGroupName] = useState('')
  const [region, setRegion] = useState('')
  const [note, setNote] = useState('')
  const [sortOrder, setSortOrder] = useState(0)
  const [limitVal, setLimitVal] = useState('')
  const [limitUnit, setLimitUnit] = useState<'GB' | 'TB'>('GB')
  const [mode, setMode] = useState<TrafficMode>('both')
  const [resetDay, setResetDay] = useState(1)
  const [calibrateGB, setCalibrateGB] = useState('')
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    if (node) {
      const q = splitQuotaBytes(node.traffic?.limit_bytes ?? 0)
      setName(node.name)
      setGroupName(node.group_name)
      setRegion(node.region)
      setNote(node.note)
      setSortOrder(node.sort_order)
      setLimitVal(q.value)
      setLimitUnit(q.unit)
      setMode(node.traffic?.mode || 'both')
      setResetDay(node.traffic?.reset_day || 1)
      setCalibrateGB('')
      setShowAdvanced(Boolean(node.note || node.sort_order !== 0))
    } else {
      setName('')
      setGroupName('')
      setRegion('')
      setNote('')
      setSortOrder(0)
      setLimitVal('')
      setLimitUnit('GB')
      setMode('both')
      setResetDay(1)
      setCalibrateGB('')
      setShowAdvanced(false)
    }
    setError('')
  }, [open, node])

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError('请输入节点名称')
      return
    }
    setSaving(true)
    setError('')

    try {
      const calNum = Number(calibrateGB)
      const calibrateUsedBytes =
        calibrateGB.trim() !== '' && Number.isFinite(calNum) && calNum >= 0
          ? Math.round(calNum * GIB)
          : undefined

      const payload = {
        name: name.trim(),
        group_name: groupName.trim(),
        region: region.trim(),
        note: note.trim(),
        sort_order: Number(sortOrder) || 0,
        traffic_limit_bytes: toQuotaBytes(limitVal, limitUnit),
        traffic_mode: mode,
        traffic_reset_day: Math.min(31, Math.max(1, Number(resetDay) || 1)),
        calibrate_used_bytes: calibrateUsedBytes,
      }

      if (node) {
        const updated = await api.adminUpdateNode(node.id, payload)
        onSaved({ ...updated, online: node.online }, false)
      } else {
        const created = await api.adminCreateNode(payload)
        onSaved({ ...created, online: false }, true)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open={open}
      title={node ? `编辑节点 · ${node.name}` : '添加监控节点'}
      subtitle={
        node
          ? '调整名称、月流量配额或校准当前计费周期已用流量'
          : '创建后自动生成一键 systemd 安装命令'
      }
      maxWidth="lg"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-5">
        {/* Section 1: Basic */}
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div>
            <label className="block text-xs font-medium text-zinc-700 mb-1.5">节点名称 *</label>
            <input
              type="text"
              placeholder="如 HK-01"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              autoFocus
              className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm focus:outline-none focus:border-zinc-900 transition-colors"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-zinc-700 mb-1.5">分组</label>
            <input
              type="text"
              placeholder="如 线路机"
              value={groupName}
              onChange={(e) => setGroupName(e.target.value)}
              className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm focus:outline-none focus:border-zinc-900 transition-colors"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-zinc-700 mb-1.5">地区</label>
            <input
              type="text"
              placeholder="如 HK / JP"
              value={region}
              onChange={(e) => setRegion(e.target.value)}
              className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm focus:outline-none focus:border-zinc-900 transition-colors"
            />
          </div>
        </div>

        {/* Section 2: Monthly traffic quota */}
        <div className="space-y-3.5 pt-4 border-t border-zinc-100">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-medium text-zinc-700">月流量配额</span>
            <div className="flex items-center gap-1 flex-wrap">
              {QUOTA_PRESETS.map((p) => {
                const active = limitVal === p.value && (p.value === '' || limitUnit === p.unit)
                return (
                  <button
                    key={p.label}
                    type="button"
                    onClick={() => {
                      setLimitVal(p.value)
                      setLimitUnit(p.unit)
                    }}
                    className={`px-2 py-0.5 rounded-md text-[11px] border transition-colors cursor-pointer ${
                      active
                        ? 'bg-zinc-900 text-white border-zinc-900'
                        : 'bg-zinc-50 text-zinc-600 border-zinc-200 hover:border-zinc-400'
                    }`}
                  >
                    {p.label}
                  </button>
                )
              })}
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11px] text-zinc-500 mb-1">
                总配额（留空或 0 表示不限）
              </label>
              <div className="flex">
                <input
                  type="number"
                  min={0}
                  step="any"
                  placeholder="不限"
                  value={limitVal}
                  onChange={(e) => setLimitVal(e.target.value)}
                  className="w-full h-9 px-3 rounded-l-lg border border-zinc-200 text-sm tabular focus:outline-none focus:border-zinc-900"
                />
                <select
                  value={limitUnit}
                  onChange={(e) => setLimitUnit(e.target.value as 'GB' | 'TB')}
                  className="h-9 px-2.5 rounded-r-lg border border-l-0 border-zinc-200 bg-zinc-50 text-xs text-zinc-700 focus:outline-none"
                >
                  <option value="GB">GB</option>
                  <option value="TB">TB</option>
                </select>
              </div>
            </div>

            <div>
              <label className="block text-[11px] text-zinc-500 mb-1">每月重置日</label>
              <div className="relative flex items-center">
                <span className="absolute left-3 text-xs text-zinc-400 pointer-events-none">
                  每月
                </span>
                <input
                  type="number"
                  min={1}
                  max={31}
                  value={resetDay}
                  onChange={(e) => setResetDay(Number(e.target.value))}
                  className="w-full h-9 pl-11 pr-9 rounded-lg border border-zinc-200 text-sm tabular focus:outline-none focus:border-zinc-900"
                />
                <span className="absolute right-3 text-xs text-zinc-400 pointer-events-none">
                  日
                </span>
              </div>
            </div>
          </div>

          <div>
            <label className="block text-[11px] text-zinc-500 mb-1.5">计费统计口径</label>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              {MODE_OPTIONS.map((o) => {
                const selected = mode === o.value
                return (
                  <button
                    key={o.value}
                    type="button"
                    onClick={() => setMode(o.value)}
                    className={`px-2.5 py-2 rounded-lg border text-left transition-colors cursor-pointer ${
                      selected
                        ? 'border-zinc-900 bg-zinc-900 text-white'
                        : 'border-zinc-200 bg-white text-zinc-700 hover:border-zinc-400'
                    }`}
                  >
                    <div className="text-xs font-medium leading-tight">{o.label}</div>
                    <div
                      className={`text-[10px] mt-0.5 ${
                        selected ? 'text-zinc-300' : 'text-zinc-400'
                      }`}
                    >
                      {o.hint}
                    </div>
                  </button>
                )
              })}
            </div>
          </div>

          <div>
            <label className="block text-[11px] text-zinc-500 mb-1">
              {node
                ? `校准当前周期已用流量（当前 ${formatBytes(node.traffic?.used_total)}，留空不改动）`
                : '初始已用流量（选填，适合月中接入已有流量的机器）'}
            </label>
            <div className="relative flex items-center">
              <input
                type="number"
                min={0}
                step="any"
                placeholder={node ? '留空保持当前累计' : '0'}
                value={calibrateGB}
                onChange={(e) => setCalibrateGB(e.target.value)}
                className="w-full h-9 pl-3 pr-10 rounded-lg border border-zinc-200 text-sm tabular focus:outline-none focus:border-zinc-900"
              />
              <span className="absolute right-3 text-xs text-zinc-400 pointer-events-none">GB</span>
            </div>
          </div>
        </div>

        {/* Collapsible advanced fields */}
        <div className="pt-2 border-t border-zinc-100">
          <button
            type="button"
            onClick={() => setShowAdvanced((v) => !v)}
            className="inline-flex items-center gap-1 text-xs text-zinc-500 hover:text-zinc-800 transition-colors cursor-pointer"
          >
            {showAdvanced ? (
              <ChevronDown className="w-3.5 h-3.5" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5" />
            )}
            高级选项（备注、排序）
          </button>

          {showAdvanced && (
            <div className="mt-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div className="sm:col-span-2">
                <label className="block text-[11px] text-zinc-500 mb-1">备注</label>
                <input
                  type="text"
                  placeholder="选填，如套餐或到期说明"
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm focus:outline-none focus:border-zinc-900"
                />
              </div>
              <div>
                <label className="block text-[11px] text-zinc-500 mb-1">排序权重（小靠前）</label>
                <input
                  type="number"
                  value={sortOrder}
                  onChange={(e) => setSortOrder(Number(e.target.value))}
                  className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm tabular focus:outline-none focus:border-zinc-900"
                />
              </div>
            </div>
          )}
        </div>

        {error && (
          <div className="text-xs text-rose-600 bg-rose-50 border border-rose-200/80 rounded-lg px-3 py-2">
            {error}
          </div>
        )}

        {/* Footer actions */}
        <div className="pt-2 flex flex-wrap items-center justify-between gap-3">
          <div>
            {node && onRequestResetCycle && (
              <button
                type="button"
                onClick={() => onRequestResetCycle(node)}
                className="h-8 px-3 rounded-lg border border-zinc-200 text-xs text-zinc-600 hover:text-zinc-900 hover:bg-zinc-50 inline-flex items-center gap-1.5 cursor-pointer"
              >
                <RotateCcw className="w-3.5 h-3.5" />
                清零本周期
              </button>
            )}
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="h-8 px-3.5 rounded-lg border border-zinc-200 text-xs font-medium text-zinc-600 hover:bg-zinc-50 cursor-pointer"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={saving}
              className="h-8 px-4 rounded-lg bg-zinc-900 text-white text-xs font-medium hover:bg-zinc-800 disabled:opacity-50 cursor-pointer"
            >
              {saving ? '保存中...' : node ? '保存修改' : '创建节点'}
            </button>
          </div>
        </div>
      </form>
    </Modal>
  )
}
