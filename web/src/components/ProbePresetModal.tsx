import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Check, Sparkles } from 'lucide-react'
import { Alert, Badge, Button, Input, Segmented, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AdminNode, ProbeTarget, ProbeType } from '../types'
import { Modal } from './Modal'

interface PresetItem {
  key: string
  group: 'cn_isp' | 'cn_pub' | 'global'
  name: string
  host: string
  tcpPort?: number
  fixedType?: ProbeType
  tag: string
}

const PRESET_ITEMS: PresetItem[] = [
  // 国内三网（官方省网 DNS，长期稳定）
  { key: 'ct-gd', group: 'cn_isp', name: '广东电信', host: '202.96.128.86', tcpPort: 53, tag: '电信' },
  { key: 'ct-sh', group: 'cn_isp', name: '上海电信', host: '202.96.209.133', tcpPort: 53, tag: '电信' },
  { key: 'cu-bj', group: 'cn_isp', name: '北京联通', host: '123.125.81.6', tcpPort: 53, tag: '联通' },
  { key: 'cu-gd', group: 'cn_isp', name: '广东联通', host: '221.5.88.88', tcpPort: 53, tag: '联通' },
  { key: 'cm-bj', group: 'cn_isp', name: '北京移动', host: '221.179.155.161', tcpPort: 53, tag: '移动' },
  { key: 'cm-gd', group: 'cn_isp', name: '广东移动', host: '211.136.192.6', tcpPort: 53, tag: '移动' },
  // 国内公共
  { key: 'ali-dns', group: 'cn_pub', name: '阿里 DNS', host: '223.5.5.5', tcpPort: 53, tag: '国内公共' },
  { key: 'tx-dns', group: 'cn_pub', name: '腾讯 DNSPod', host: '119.29.29.29', tcpPort: 53, tag: '国内公共' },
  // 海外常用
  { key: 'cf-tcp', group: 'global', name: 'Cloudflare', host: '1.1.1.1', tcpPort: 443, fixedType: 'tcp', tag: '海外' },
  { key: 'gg-tcp', group: 'global', name: 'Google DNS', host: '8.8.8.8', tcpPort: 443, fixedType: 'tcp', tag: '海外' },
  { key: 'gh-tcp', group: 'global', name: 'GitHub', host: 'github.com', tcpPort: 443, fixedType: 'tcp', tag: '海外' },
  { key: 'cf-icmp', group: 'global', name: 'Cloudflare Ping', host: '1.1.1.1', fixedType: 'icmp', tag: '海外' },
]

interface Props {
  open: boolean
  nodes: AdminNode[]
  existingProbes: ProbeTarget[]
  onClose: () => void
  onImported: () => void
}

function resolvePreset(item: PresetItem, cnProto: 'tcp' | 'icmp'): { type: ProbeType; target: string } {
  const type: ProbeType = item.fixedType ?? cnProto
  if (type === 'tcp') {
    return { type: 'tcp', target: `${item.host}:${item.tcpPort ?? 53}` }
  }
  return { type, target: item.host }
}

export function ProbePresetModal({ open, nodes, existingProbes, onClose, onImported }: Props) {
  const { t, tf } = useI18n()
  const [cnProto, setCnProto] = useState<'tcp' | 'icmp'>('tcp')
  const [selectedKeys, setSelectedKeys] = useState<string[]>([])
  const [intervalSec, setIntervalSec] = useState('60')
  const [allNodes, setAllNodes] = useState(true)
  const [selectedNodeIds, setSelectedNodeIds] = useState<string[]>([])
  const [importing, setImporting] = useState(false)
  const [error, setError] = useState('')

  const existingSet = useMemo(() => {
    const s = new Set<string>()
    for (const p of existingProbes) {
      s.add(`${p.type}:${p.target.trim().toLowerCase()}`)
    }
    return s
  }, [existingProbes])

  const resolvedItems = useMemo(
    () =>
      PRESET_ITEMS.map((item) => {
        const resolved = resolvePreset(item, cnProto)
        const exists = existingSet.has(`${resolved.type}:${resolved.target.toLowerCase()}`)
        return { ...item, ...resolved, exists }
      }),
    [cnProto, existingSet],
  )

  useEffect(() => {
    if (!open) return
    setCnProto('tcp')
    setIntervalSec('60')
    setAllNodes(true)
    setSelectedNodeIds(nodes.map((n) => n.id))
    setError('')
    // Pre-select domestic 3-carrier items that do not exist yet
    const defaults = PRESET_ITEMS.filter((it) => it.group === 'cn_isp')
      .filter((it) => {
        const r = resolvePreset(it, 'tcp')
        return !existingSet.has(`${r.type}:${r.target.toLowerCase()}`)
      })
      .map((it) => it.key)
    setSelectedKeys(defaults)
  }, [open, nodes, existingSet])

  // Drop keys that become "already existing" when toggling cnProto
  const activeSelectedKeys = useMemo(
    () => selectedKeys.filter((k) => resolvedItems.some((it) => it.key === k && !it.exists)),
    [selectedKeys, resolvedItems],
  )

  function toggleKey(key: string) {
    setSelectedKeys((prev) => (prev.includes(key) ? prev.filter((x) => x !== key) : [...prev, key]))
  }

  function selectGroup(group: PresetItem['group']) {
    const keys = resolvedItems.filter((it) => it.group === group && !it.exists).map((it) => it.key)
    const allIn = keys.length > 0 && keys.every((k) => activeSelectedKeys.includes(k))
    if (allIn) {
      setSelectedKeys((prev) => prev.filter((k) => !keys.includes(k)))
    } else {
      setSelectedKeys((prev) => Array.from(new Set([...prev, ...keys])))
    }
  }

  function toggleNode(id: string) {
    setSelectedNodeIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const toCreate = resolvedItems.filter((it) => activeSelectedKeys.includes(it.key) && !it.exists)
    if (toCreate.length === 0) {
      setError(t('请至少勾选一个尚未添加的预设目标'))
      return
    }
    setImporting(true)
    setError('')
    try {
      const iv = Math.min(3600, Math.max(10, Number(intervalSec) || 60))
      let createdCount = 0
      for (const item of toCreate) {
        await api.adminCreateProbe({
          name: item.name,
          type: item.type,
          target: item.target,
          interval_sec: iv,
          enabled: true,
          all_nodes: allNodes,
          node_ids: allNodes ? [] : selectedNodeIds,
        })
        createdCount++
      }
      toast.success(tf('已导入 {0} 个拨测任务并下发', createdCount))
      onImported()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('导入失败'))
    } finally {
      setImporting(false)
    }
  }

  const groups: { id: PresetItem['group']; title: string; subtitle?: string }[] = [
    {
      id: 'cn_isp',
      title: t('国内三网（电信 / 联通 / 移动）'),
      subtitle: t('官方省网 DNS 节点，适合海外机回程延迟监测；导入后可随时改目标或删除'),
    },
    {
      id: 'cn_pub',
      title: t('国内公共节点'),
    },
    {
      id: 'global',
      title: t('海外常用连通'),
    },
  ]

  return (
    <Modal
      open={open}
      title={t('一键导入常用拨测预设')}
      subtitle={t('导入后即为普通拨测任务，可自由编辑目标地址、调整适用节点或删除')}
      maxWidth="lg"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2 pb-2 border-b ph-border">
          <div className="inline-flex items-center gap-1.5 text-xs ph-text-2">
            <Sparkles className="w-3.5 h-3.5 ph-text-3" />
            <span>{t('国内预设协议')}</span>
          </div>
          <Segmented
            size="sm"
            value={cnProto}
            onChange={(v) => setCnProto(v as 'tcp' | 'icmp')}
            options={[
              { value: 'tcp', label: t('TCPing（推荐）') },
              { value: 'icmp', label: 'ICMP Ping' },
            ]}
          />
        </div>

        <div className="space-y-4 max-h-[42vh] overflow-y-auto pr-0.5">
          {groups.map((g) => {
            const items = resolvedItems.filter((it) => it.group === g.id)
            const selectable = items.filter((it) => !it.exists)
            const allSelected =
              selectable.length > 0 && selectable.every((it) => activeSelectedKeys.includes(it.key))
            return (
              <div key={g.id} className="space-y-2">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <div className="text-xs font-medium ph-text">{g.title}</div>
                    {g.subtitle && <div className="text-[11px] ph-text-3 mt-0.5">{g.subtitle}</div>}
                  </div>
                  {selectable.length > 0 && (
                    <button
                      type="button"
                      onClick={() => selectGroup(g.id)}
                      className="text-[11px] text-[var(--ok-accent-deep)] hover:underline shrink-0 cursor-pointer"
                    >
                      {allSelected ? t('取消本组') : t('全选本组')}
                    </button>
                  )}
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                  {items.map((it) => {
                    const checked = !it.exists && activeSelectedKeys.includes(it.key)
                    return (
                      <button
                        key={it.key}
                        type="button"
                        disabled={it.exists}
                        onClick={() => toggleKey(it.key)}
                        aria-pressed={checked}
                        className={`flex items-center gap-2.5 px-2.5 py-2 rounded-[var(--ok-r-2)] border text-left transition-colors ${
                          it.exists
                            ? 'ph-border opacity-55 cursor-not-allowed'
                            : checked
                              ? 'border-[var(--ok-accent)] bg-[color-mix(in_srgb,var(--ok-accent)_8%,transparent)] cursor-pointer'
                              : 'ph-border hover:bg-[var(--ok-hover)] cursor-pointer'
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
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <span className="text-xs font-medium ph-text truncate">{t(it.name)}</span>
                            <Badge tone="neutral">{it.type.toUpperCase()}</Badge>
                            {it.exists && <Badge tone="success">{t('已存在')}</Badge>}
                          </div>
                          <div className="text-[11px] ph-text-3 truncate tabular mt-0.5">{it.target}</div>
                        </div>
                      </button>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-3 border-t ph-border items-end">
          <div>
            <label className="block text-xs ph-text-2 mb-1.5">{t('探测间隔')}</label>
            <Input
              size="sm"
              type="number"
              min={10}
              max={3600}
              value={intervalSec}
              onChange={setIntervalSec}
              suffix={<span className="text-xs ph-text-3">{t('秒')}</span>}
            />
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs ph-text-2">{t('适用节点')}</span>
            <Segmented
              size="sm"
              value={allNodes ? 'all' : 'selected'}
              onChange={(v) => setAllNodes(v === 'all')}
              options={[
                { value: 'all', label: t('全部节点') },
                { value: 'selected', label: t('指定节点') },
              ]}
            />
          </div>
        </div>

        {!allNodes && (
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2 text-[11px] ph-text-3">
              <span className="tabular">
                {tf('已选 {0} / {1} 台节点', selectedNodeIds.length, nodes.length)}
              </span>
              {nodes.length > 0 && (
                <div className="flex items-center gap-2">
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
              <div className="text-xs ph-text-3 px-3 py-2 rounded-[var(--ok-r-2)] bg-[var(--ok-fill)]">
                {t('暂无可选节点，创建节点后可随时分配')}
              </div>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 max-h-32 overflow-y-auto pr-0.5">
                {nodes.map((n) => {
                  const checked = selectedNodeIds.includes(n.id)
                  return (
                    <button
                      key={n.id}
                      type="button"
                      onClick={() => toggleNode(n.id)}
                      aria-pressed={checked}
                      className={`flex items-center gap-2 px-2.5 py-1.5 rounded-[var(--ok-r-2)] border text-left transition-colors cursor-pointer ${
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
                      {n.region && (
                        <Badge tone="neutral" className="shrink-0">
                          {n.region}
                        </Badge>
                      )}
                    </button>
                  )
                })}
              </div>
            )}
          </div>
        )}

        {error && <Alert tone="danger">{error}</Alert>}

        <div className="pt-2 border-t ph-border flex items-center justify-between gap-2">
          <span className="text-xs ph-text-3 tabular">
            {tf('已选 {0} 个预设任务', activeSelectedKeys.length)}
          </span>
          <div className="flex items-center gap-2">
            <Button type="button" variant="soft" size="sm" onClick={onClose}>
              {t('取消')}
            </Button>
            <Button
              type="submit"
              variant="primary"
              size="sm"
              loading={importing}
              disabled={activeSelectedKeys.length === 0}
            >
              {t('批量导入')}
            </Button>
          </div>
        </div>
      </form>
    </Modal>
  )
}
