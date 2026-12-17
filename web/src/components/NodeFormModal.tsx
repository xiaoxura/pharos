import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Activity, ArrowDown, ArrowUp, ArrowUpDown, Check, ChevronDown, EyeOff, Globe, Lock, RefreshCw, RotateCcw } from 'lucide-react'
import {
  Alert,
  Badge,
  Button,
  DatePicker,
  Input,
  Segmented,
  Select,
  Switch,
  toast,
  type SelectOptions,
} from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AdminNode, BillingCycle, ProbeTarget, TrafficMode } from '../types'
import { formatBytes, GIB, splitQuotaBytes, toQuotaBytes } from '../utils/format'
import { normalizeRegionCode, REGION_OPTIONS, regionName } from '../utils/regions'
import { Modal } from './Modal'
import { FlagSvg } from './RegionBadge'

const MODE_OPTIONS: { value: TrafficMode; label: string; hint: string }[] = [
  { value: 'both', label: '双向合计', hint: '入 + 出' },
  { value: 'out', label: '仅出站', hint: '单向' },
  { value: 'in', label: '仅入站', hint: '单向' },
  { value: 'max', label: '单向最大', hint: '取大值' },
]

const CYCLE_OPTIONS: SelectOptions = [
  { value: '__none__', label: '不设置' },
  { value: 'monthly', label: '月付' },
  { value: 'quarterly', label: '季付' },
  { value: 'semiannual', label: '半年付' },
  { value: 'annual', label: '年付' },
  { value: 'onetime', label: '一次性' },
]

const CURRENCY_OPTIONS: SelectOptions = [
  { value: 'CNY', label: '¥ CNY' },
  { value: 'USD', label: '$ USD' },
  { value: 'EUR', label: '€ EUR' },
  { value: 'HKD', label: 'HK$' },
  { value: 'JPY', label: '¥ JPY' },
]

const UNIT_OPTIONS: SelectOptions = [
  { value: 'GB', label: 'GB' },
  { value: 'TB', label: 'TB' },
]

interface Props {
  open: boolean
  node: AdminNode | null
  probes?: ProbeTarget[]
  groups?: string[]
  onClose: () => void
  onSaved: (node: AdminNode, isNew: boolean) => void
  onRequestResetCycle?: (node: AdminNode) => void
}

export function NodeFormModal({ open, node, probes, groups = [], onClose, onSaved, onRequestResetCycle }: Props) {
  const { t, tf } = useI18n()
  const [name, setName] = useState('')
  const [groupName, setGroupName] = useState('')
  const [customGroupMode, setCustomGroupMode] = useState(false)
  const [region, setRegion] = useState('__auto__')
  const [tags, setTags] = useState('')
  const [note, setNote] = useState('')
  const [hideForGuest, setHideForGuest] = useState(false)
  const [sortOrder, setSortOrder] = useState('0')

  const [bwSymmetric, setBwSymmetric] = useState(true)
  const [bwSymMbps, setBwSymMbps] = useState('')
  const [bwInMbps, setBwInMbps] = useState('')
  const [bwOutMbps, setBwOutMbps] = useState('')

  const [limitVal, setLimitVal] = useState('')
  const [limitUnit, setLimitUnit] = useState<'GB' | 'TB'>('GB')
  const [mode, setMode] = useState<TrafficMode>('both')
  const [resetStrategy, setResetStrategy] = useState<'monthly' | 'rollover' | 'never'>('monthly')
  const [resetDay, setResetDay] = useState('1')
  const [monthlyAddVal, setMonthlyAddVal] = useState('')
  const [monthlyAddUnit, setMonthlyAddUnit] = useState<'GB' | 'TB'>('TB')
  const [calibrateGB, setCalibrateGB] = useState('')

  const [billingPrice, setBillingPrice] = useState('')
  const [billingCurrency, setBillingCurrency] = useState('CNY')
  const [billingCycle, setBillingCycle] = useState<string>('__none__')
  const [billingAutoRenew, setBillingAutoRenew] = useState(false)
  const [expiresDate, setExpiresDate] = useState<Date | null>(null)

  const [availableProbes, setAvailableProbes] = useState<ProbeTarget[]>([])
  const [selectedProbeIds, setSelectedProbeIds] = useState<string[]>([])
  const [probesDirty, setProbesDirty] = useState(false)
  const [probesExpanded, setProbesExpanded] = useState(false)

  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  const canAutoRenew = billingCycle !== '__none__' && billingCycle !== 'onetime'

  const regionSelectOptions = useMemo<SelectOptions>(() => {
    const groups: SelectOptions = [
      {
        value: '__auto__',
        label: t('自动识别（按 IP）'),
        icon: <Globe className="w-3.5 h-3.5 ph-text-3" />,
      },
    ]
    const areas = Array.from(new Set(REGION_OPTIONS.map((r) => r.area)))
    for (const area of areas) {
      groups.push({
        label: area,
        options: REGION_OPTIONS.filter((r) => r.area === area).map((r) => ({
          value: r.code,
          label: `${r.code} · ${r.name}`,
          textValue: `${r.code} ${r.name}`,
          icon: <FlagSvg code={r.code} />,
        })),
      })
    }
    const cur = region !== '__auto__' ? normalizeRegionCode(region) : ''
    if (cur && !REGION_OPTIONS.some((r) => r.code === cur)) {
      groups.push({
        value: cur,
        label: `${cur} · ${regionName(cur)}`,
        icon: <FlagSvg code={cur} />,
      })
    }
    return groups
  }, [region, t])

  useEffect(() => {
    if (!open) return
    if (node) {
      const split = splitQuotaBytes(node.traffic?.limit_bytes ?? 0)
      setName(node.name)
      setGroupName(node.group_name)
      setCustomGroupMode(false)
      setRegion(node.region ? normalizeRegionCode(node.region) : '__auto__')
      setTags(node.tags ?? '')
      setNote(node.note)
      setHideForGuest(Boolean(node.hide_for_guest))
      setSortOrder(String(node.sort_order ?? 0))
      const inM = node.bandwidth_in_mbps ?? 0
      const outM = node.bandwidth_out_mbps ?? 0
      if (inM === outM) {
        setBwSymmetric(true)
        setBwSymMbps(inM > 0 ? String(inM) : '')
        setBwInMbps(inM > 0 ? String(inM) : '')
        setBwOutMbps(outM > 0 ? String(outM) : '')
      } else {
        setBwSymmetric(false)
        setBwSymMbps(inM > 0 ? String(inM) : outM > 0 ? String(outM) : '')
        setBwInMbps(inM > 0 ? String(inM) : '')
        setBwOutMbps(outM > 0 ? String(outM) : '')
      }
      setLimitVal(split.value)
      setLimitUnit(split.unit)
      setMode(node.traffic?.mode || 'both')
      const rd = node.traffic?.reset_day ?? 1
      const addBytes = node.traffic?.monthly_add_bytes ?? 0
      if (rd === 0) {
        setResetStrategy('never')
        setResetDay('1')
        setMonthlyAddVal('')
        setMonthlyAddUnit('TB')
      } else if (addBytes > 0) {
        const splitAdd = splitQuotaBytes(addBytes)
        setResetStrategy('rollover')
        setResetDay(String(rd))
        setMonthlyAddVal(splitAdd.value)
        setMonthlyAddUnit(splitAdd.unit)
      } else {
        setResetStrategy('monthly')
        setResetDay(String(rd))
        setMonthlyAddVal('')
        setMonthlyAddUnit('TB')
      }
      setCalibrateGB('')
      const b = node.billing
      setBillingPrice(b?.price ? String(b.price) : '')
      setBillingCurrency(b?.currency || 'CNY')
      setBillingCycle(b?.cycle || '__none__')
      setBillingAutoRenew(Boolean(b?.auto_renew))
      setExpiresDate(b?.expires_at ? new Date(b.expires_at * 1000) : null)
    } else {
      setName('')
      setGroupName('')
      setCustomGroupMode(false)
      setRegion('__auto__')
      setTags('')
      setNote('')
      setHideForGuest(false)
      setSortOrder('0')
      setBwSymmetric(true)
      setBwSymMbps('')
      setBwInMbps('')
      setBwOutMbps('')
      setLimitVal('')
      setLimitUnit('GB')
      setMode('both')
      setResetStrategy('monthly')
      setResetDay('1')
      setMonthlyAddVal('')
      setMonthlyAddUnit('TB')
      setCalibrateGB('')
      setBillingPrice('')
      setBillingCurrency('CNY')
      setBillingCycle('__none__')
      setBillingAutoRenew(false)
      setExpiresDate(null)
    }
    setProbesExpanded(false)
    setError('')
  }, [open, node])

  useEffect(() => {
    if (!open) return
    let cancelled = false
    const applyList = (list: ProbeTarget[]) => {
      if (cancelled) return
      setAvailableProbes(list)
      const initial = node
        ? list
            .filter((p) => p.all_nodes !== false || (p.node_ids ?? []).includes(node.id))
            .map((p) => p.id)
        : list.filter((p) => p.all_nodes !== false).map((p) => p.id)
      setSelectedProbeIds(initial)
      setProbesDirty(false)
    }
    if (probes !== undefined) {
      applyList(probes)
    } else {
      api
        .adminListProbes()
        .then((res) => applyList(res.probes ?? []))
        .catch(() => applyList([]))
    }
    return () => {
      cancelled = true
    }
  }, [open, node, probes])

  function toggleProbe(id: string) {
    setProbesDirty(true)
    setSelectedProbeIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError(t('请填写节点名称'))
      return
    }
    setSaving(true)
    setError('')
    try {
      const numLimit = Number(limitVal)
      let limitBytes =
        limitVal.trim() !== '' && Number.isFinite(numLimit) && numLimit > 0
          ? toQuotaBytes(limitVal, limitUnit)
          : 0

      let monthlyAddBytes = 0
      if (resetStrategy === 'rollover') {
        const numAdd = Number(monthlyAddVal)
        if (monthlyAddVal.trim() === '' || !Number.isFinite(numAdd) || numAdd <= 0) {
          setError(t('请填写大于 0 的每月累加流量'))
          setSaving(false)
          return
        }
        monthlyAddBytes = toQuotaBytes(monthlyAddVal, monthlyAddUnit)
        if (limitBytes === 0) {
          limitBytes = monthlyAddBytes
        }
      }

      let calibrateBytes: number | undefined
      if (calibrateGB.trim() !== '') {
        const cal = Number(calibrateGB)
        if (!Number.isFinite(cal) || cal < 0) {
          setError(t('校准流量必须为非负数字'))
          setSaving(false)
          return
        }
        calibrateBytes = Math.round(cal * GIB)
      }

      const parsedPrice = billingPrice.trim() !== '' ? Number(billingPrice) : 0
      const expiresUnix = expiresDate
        ? Math.floor(
            new Date(
              expiresDate.getFullYear(),
              expiresDate.getMonth(),
              expiresDate.getDate(),
              23,
              59,
              59,
            ).getTime() / 1000,
          )
        : 0

      const cycleVal = (billingCycle === '__none__' ? '' : billingCycle) as BillingCycle
      const parseMbps = (raw: string) => {
        const v = Number(raw)
        return raw.trim() !== '' && Number.isFinite(v) && v > 0 ? Math.round(v) : 0
      }
      const finalBwIn = bwSymmetric ? parseMbps(bwSymMbps) : parseMbps(bwInMbps)
      const finalBwOut = bwSymmetric ? parseMbps(bwSymMbps) : parseMbps(bwOutMbps)

      const payload = {
        name: name.trim(),
        group_name: groupName.trim(),
        region: region === '__auto__' ? '' : normalizeRegionCode(region),
        tags: tags.trim(),
        note: note.trim(),
        hide_for_guest: hideForGuest,
        bandwidth_in_mbps: finalBwIn,
        bandwidth_out_mbps: finalBwOut,
        sort_order: Number(sortOrder) || 0,
        traffic_limit_bytes: limitBytes,
        traffic_mode: mode,
        traffic_reset_day:
          resetStrategy === 'never' ? 0 : Math.min(31, Math.max(1, Number(resetDay) || 1)),
        traffic_monthly_add_bytes: monthlyAddBytes,
        calibrate_used_bytes: calibrateBytes,
        billing_price: Number.isFinite(parsedPrice) && parsedPrice > 0 ? parsedPrice : 0,
        billing_currency: billingCurrency || 'CNY',
        billing_cycle: cycleVal,
        billing_auto_renew: canAutoRenew ? billingAutoRenew : false,
        expires_at: expiresUnix,
        ...(probesDirty ? { probe_ids: selectedProbeIds } : {}),
      }

      if (node) {
        const updated = await api.adminUpdateNode(node.id, payload)
        toast.success(tf('已保存节点「{0}」', updated.name))
        onSaved(updated, false)
      } else {
        const created = await api.adminCreateNode(payload)
        toast.success(tf('已创建节点「{0}」', created.name))
        onSaved(created, true)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t('保存失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open={open}
      title={node ? `${t('编辑节点')} · ${node.name}` : t('添加监控节点')}
      subtitle={
        node
          ? t('调整基础信息、公开标签、月流量配额与账单续费设置')
          : t('创建后自动生成一键 systemd 安装命令')
      }
      maxWidth="xl"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-5">
        {/* Section 1: Basic & Visibility */}
        <div className="space-y-3.5">
          <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
            <div className="sm:col-span-4">
              <label className="block text-xs ph-text-2 mb-1.5">{t('节点名称')} *</label>
              <Input
                size="sm"
                placeholder={t('如 HK-01')}
                value={name}
                onChange={setName}
                required
                autoFocus
              />
            </div>
            <div className="sm:col-span-3">
              <label className="block text-xs ph-text-2 mb-1.5">{t('分组')}</label>
              {groups.length > 0 && !customGroupMode ? (
                <Select
                  size="sm"
                  block
                  value={groupName ? groupName : '__none__'}
                  onChange={(v) => {
                    if (v === '__none__') {
                      setGroupName('')
                    } else if (v === '__custom__') {
                      setCustomGroupMode(true)
                      setGroupName('')
                    } else {
                      setGroupName(v)
                    }
                  }}
                  options={[
                    { value: '__none__', label: t('未分组') },
                    ...Array.from(new Set(groupName ? [groupName, ...groups] : groups)).map((g) => ({
                      value: g,
                      label: g,
                    })),
                    { value: '__custom__', label: t('+ 新建分组...') },
                  ]}
                />
              ) : (
                <div className="space-y-1">
                  <Input
                    size="sm"
                    placeholder={t('如 线路机')}
                    value={groupName}
                    onChange={setGroupName}
                    autoFocus={customGroupMode}
                  />
                  {groups.length > 0 && customGroupMode && (
                    <button
                      type="button"
                      onClick={() => {
                        setCustomGroupMode(false)
                        if (groupName && !groups.includes(groupName)) {
                          setGroupName('')
                        }
                      }}
                      className="text-[11px] text-[var(--ok-accent-deep)] hover:underline cursor-pointer"
                    >
                      {t('从已有分组选择')}
                    </button>
                  )}
                </div>
              )}
            </div>
            <div className="sm:col-span-5">
              <label className="block text-xs ph-text-2 mb-1.5">{t('国家 / 地区')}</label>
              <Select
                size="sm"
                block
                value={region}
                onChange={(v) => setRegion(v)}
                options={regionSelectOptions}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-end">
            <div className="sm:col-span-6">
              <label className="block text-[11px] ph-text-3 mb-1.5">
                {t('公开标签 / 线路（逗号分隔，访客可见）')}
              </label>
              <Input
                size="sm"
                maxLength={200}
                placeholder={t('如 CN2 GIA, 1Gbps, 传家宝')}
                value={tags}
                onChange={setTags}
              />
            </div>
            <div className="sm:col-span-2">
              <label className="block text-[11px] ph-text-3 mb-1.5 whitespace-nowrap">
                {t('排序（小靠前）')}
              </label>
              <Input
                size="sm"
                type="number"
                value={sortOrder}
                onChange={setSortOrder}
              />
            </div>
            <div className="sm:col-span-4">
              <div className="h-8 px-2.5 rounded-[var(--ok-r-2)] border ph-border flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs ph-text-2 truncate">
                  <EyeOff className="w-3.5 h-3.5 ph-text-3 shrink-0" />
                  <span>{t('对游客隐藏')}</span>
                </span>
                <Switch
                  size="sm"
                  checked={hideForGuest}
                  onChange={setHideForGuest}
                  aria-label={t('对游客隐藏')}
                />
              </div>
            </div>
          </div>
        </div>

        {/* Section 2: Bandwidth */}
        <div className="space-y-3 pt-4 border-t ph-border">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-medium ph-text">{t('带宽规格')}</span>
            <Segmented
              size="sm"
              value={bwSymmetric ? 'sym' : 'asym'}
              onChange={(v) => {
                if (v === 'sym') {
                  setBwSymmetric(true)
                  setBwSymMbps((prev) => prev || bwInMbps || bwOutMbps)
                } else {
                  setBwSymmetric(false)
                  setBwInMbps((prev) => prev || bwSymMbps)
                  setBwOutMbps((prev) => prev || bwSymMbps)
                }
              }}
              options={[
                { value: 'sym', label: t('上下行对等') },
                { value: 'asym', label: t('独立设置') },
              ]}
            />
          </div>

          {bwSymmetric ? (
            <div>
              <label className="flex items-center gap-1 text-[11px] ph-text-3 mb-1.5">
                <ArrowUpDown className="w-3 h-3" />
                <span>{t('对等带宽（Mbps）')}</span>
              </label>
              <Input
                size="sm"
                type="number"
                min="0"
                step="1"
                placeholder={t('留空不展示，如 200 / 1000')}
                value={bwSymMbps}
                onChange={setBwSymMbps}
              />
            </div>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="flex items-center gap-1 text-[11px] ph-text-3 mb-1.5">
                  <ArrowDown className="w-3 h-3 text-[var(--ok-success)]" />
                  <span>{t('下行带宽（Mbps）')}</span>
                </label>
                <Input
                  size="sm"
                  type="number"
                  min="0"
                  step="1"
                  placeholder={t('如 200（0 或留空表示不显示）')}
                  value={bwInMbps}
                  onChange={setBwInMbps}
                />
              </div>
              <div>
                <label className="flex items-center gap-1 text-[11px] ph-text-3 mb-1.5">
                  <ArrowUp className="w-3 h-3 text-[var(--ok-accent)]" />
                  <span>{t('上行带宽（Mbps）')}</span>
                </label>
                <Input
                  size="sm"
                  type="number"
                  min="0"
                  step="1"
                  placeholder={t('如 50（0 或留空表示不显示）')}
                  value={bwOutMbps}
                  onChange={setBwOutMbps}
                />
              </div>
            </div>
          )}
        </div>

        {/* Section 3: Monthly traffic quota */}
        <div className="space-y-3.5 pt-4 border-t ph-border">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-medium ph-text">{t('流量配额')}</span>
            <Segmented
              size="sm"
              value={resetStrategy}
              onChange={(v) => setResetStrategy(v as 'monthly' | 'rollover' | 'never')}
              options={[
                { value: 'monthly', label: t('按月重置') },
                { value: 'rollover', label: t('按月累加') },
                { value: 'never', label: t('不清零') },
              ]}
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-start">
            <div>
              <label className="block text-[11px] ph-text-3 mb-1.5">
                {resetStrategy === 'rollover'
                  ? t('当前总配额（留空默认同每月累加）')
                  : t('总配额（留空或 0 表示不限）')}
              </label>
              <div className="flex items-center gap-2">
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  step="any"
                  placeholder={resetStrategy === 'rollover' ? t('如 1') : t('不限')}
                  value={limitVal}
                  onChange={setLimitVal}
                  className="flex-1 min-w-0"
                />
                <div className="w-20 shrink-0">
                  <Select
                    size="sm"
                    block
                    value={limitUnit}
                    onChange={(v) => setLimitUnit(v as 'GB' | 'TB')}
                    options={UNIT_OPTIONS}
                  />
                </div>
              </div>
            </div>

            {resetStrategy === 'monthly' && (
              <div>
                <label className="block text-[11px] ph-text-3 mb-1.5">{t('每月重置日')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={31}
                  value={resetDay}
                  onChange={setResetDay}
                  prefix={<span className="text-xs ph-text-3">{t('每月')}</span>}
                  suffix={<span className="text-xs ph-text-3">{t('日')}</span>}
                />
              </div>
            )}

            {resetStrategy === 'rollover' && (
              <div>
                <label className="block text-[11px] ph-text-3 mb-1.5">{t('每月累加流量')} *</label>
                <div className="flex items-center gap-2">
                  <Input
                    size="sm"
                    type="number"
                    min={0}
                    step="any"
                    placeholder={t('如 1')}
                    value={monthlyAddVal}
                    onChange={setMonthlyAddVal}
                    className="flex-1 min-w-0"
                  />
                  <div className="w-20 shrink-0">
                    <Select
                      size="sm"
                      block
                      value={monthlyAddUnit}
                      onChange={(v) => setMonthlyAddUnit(v as 'GB' | 'TB')}
                      options={UNIT_OPTIONS}
                    />
                  </div>
                </div>
              </div>
            )}

            {resetStrategy === 'never' && (
              <div className="sm:pt-6 text-[11px] ph-text-3 leading-relaxed">
                {t('跨月不清零，重启后持续累加（适合固定流量包）')}
              </div>
            )}
          </div>

          {resetStrategy === 'rollover' && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-center">
              <div>
                <label className="block text-[11px] ph-text-3 mb-1.5">{t('每月累加日')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={31}
                  value={resetDay}
                  onChange={setResetDay}
                  prefix={<span className="text-xs ph-text-3">{t('每月')}</span>}
                  suffix={<span className="text-xs ph-text-3">{t('日')}</span>}
                />
              </div>
              <div className="sm:pt-5 text-[11px] ph-text-3 leading-relaxed">
                {t('跨月不清零已用流量，到达累加日自动向总配额追加一笔新流量')}
              </div>
            </div>
          )}

          <div>
            <label className="block text-[11px] ph-text-3 mb-1.5">{t('计费统计口径')}</label>
            <Segmented
              size="sm"
              block
              value={mode}
              onChange={(v) => setMode(v)}
              options={MODE_OPTIONS.map((o) => ({
                value: o.value,
                label: (
                  <span className="inline-flex items-center gap-1">
                    <span>{t(o.label)}</span>
                    <span className="text-[10px] opacity-60 hidden sm:inline">({t(o.hint)})</span>
                  </span>
                ),
              }))}
            />
          </div>

          <div>
            <label className="block text-[11px] ph-text-3 mb-1.5">
              {node
                ? tf(
                    resetStrategy !== 'monthly'
                      ? '校准当前累计已用流量（当前 {0}，留空不改动）'
                      : '校准当前周期已用流量（当前 {0}，留空不改动）',
                    formatBytes(node.traffic?.used_total),
                  )
                : t('初始已用流量（选填，适合接入已有流量的机器）')}
            </label>
            {(() => {
              const bootIn = node?.traffic?.boot_in ?? 0
              const bootOut = node?.traffic?.boot_out ?? 0
              const bootForMode =
                mode === 'out'
                  ? bootOut
                  : mode === 'in'
                    ? bootIn
                    : mode === 'max'
                      ? Math.max(bootIn, bootOut)
                      : bootIn + bootOut
              return (
                <div className="flex flex-wrap sm:flex-nowrap items-center gap-2">
                  <Input
                    size="sm"
                    type="number"
                    min={0}
                    step="any"
                    placeholder={node ? t('留空保持当前累计') : '0'}
                    value={calibrateGB}
                    onChange={setCalibrateGB}
                    suffix={<span className="text-xs ph-text-3">GB</span>}
                    className="flex-1 min-w-0"
                  />
                  {node && bootForMode > 0 && (
                    <Button
                      type="button"
                      variant="soft"
                      size="sm"
                      className="shrink-0"
                      onClick={() => setCalibrateGB((bootForMode / GIB).toFixed(2))}
                    >
                      {tf('填入开机累计 ({0})', formatBytes(bootForMode))}
                    </Button>
                  )}
                </div>
              )
            })()}
          </div>
        </div>

        {/* Section 3: Billing & Renewal (Publicly visible) */}
        <div className="space-y-3 pt-4 border-t ph-border">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium ph-text">{t('账单与续费')}</span>
            <span className="text-[11px] ph-text-3">{t('展示于首页卡片与节点详情')}</span>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-end">
            <div className="sm:col-span-4">
              <label className="block text-[11px] ph-text-3 mb-1.5 whitespace-nowrap">
                {t('到期日期')}
              </label>
              <DatePicker
                size="sm"
                value={expiresDate}
                onChange={setExpiresDate}
                placeholder={t('选择日期')}
              />
            </div>
            <div className="sm:col-span-3">
              <label className="block text-[11px] ph-text-3 mb-1.5 whitespace-nowrap">
                {t('续费周期')}
              </label>
              <Select
                size="sm"
                block
                value={billingCycle}
                onChange={(v) => {
                  setBillingCycle(v)
                  if (v === '__none__' || v === 'onetime') {
                    setBillingAutoRenew(false)
                  }
                }}
                options={CYCLE_OPTIONS.map((o) => ({ ...o, label: t(String(o.label)) }))}
              />
            </div>
            <div className="sm:col-span-5">
              <label className="block text-[11px] ph-text-3 mb-1.5 whitespace-nowrap">
                {t('周期价格')}
              </label>
              <div className="flex items-center gap-2">
                <div className="w-24 shrink-0">
                  <Select
                    size="sm"
                    block
                    value={billingCurrency}
                    onChange={(v) => setBillingCurrency(v)}
                    options={CURRENCY_OPTIONS}
                  />
                </div>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  step="any"
                  placeholder="0"
                  value={billingPrice}
                  onChange={setBillingPrice}
                  className="flex-1 min-w-0"
                />
              </div>
            </div>
          </div>

          <div className="flex items-center justify-between gap-3 px-3 py-2 rounded-[var(--ok-r-2)] bg-[var(--ok-fill)]">
            <div className="min-w-0">
              <div className="inline-flex items-center gap-1.5 text-xs ph-text">
                <RefreshCw className="w-3.5 h-3.5 ph-text-3 shrink-0" />
                <span>{t('自动续费')}</span>
              </div>
              <div className="text-[11px] ph-text-3 mt-0.5">
                {canAutoRenew
                  ? t('到期后自动按所选续费周期顺延到期日期')
                  : t('请先选择月付 / 季付 / 半年付 / 年付周期以启用自动续费')}
              </div>
            </div>
            <Switch
              size="sm"
              checked={canAutoRenew && billingAutoRenew}
              disabled={!canAutoRenew}
              onChange={setBillingAutoRenew}
              aria-label={t('自动续费')}
            />
          </div>
        </div>

        {/* Section 4: Network probes (collapsed by default) */}
        {availableProbes.length > 0 && (
          <div className="space-y-2.5 pt-4 border-t ph-border">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <button
                type="button"
                onClick={() => setProbesExpanded((v) => !v)}
                aria-expanded={probesExpanded}
                className="inline-flex items-center gap-1.5 text-xs font-medium ph-text hover:text-[var(--ok-accent-deep)] transition-colors cursor-pointer"
              >
                <Activity className="w-3.5 h-3.5 ph-text-3" />
                <span>{t('网络拨测任务')}</span>
                <span className="text-[11px] font-normal ph-text-3 tabular">
                  {tf('{0} / {1}', selectedProbeIds.length, availableProbes.length)}
                </span>
                <ChevronDown
                  className={`w-3.5 h-3.5 ph-text-3 transition-transform duration-150 ${
                    probesExpanded ? 'rotate-180' : ''
                  }`}
                />
              </button>
              <div className="flex items-center gap-2 text-[11px]">
                {probesExpanded && (
                  <>
                    <button
                      type="button"
                      onClick={() => {
                        setProbesDirty(true)
                        setSelectedProbeIds(availableProbes.map((p) => p.id))
                      }}
                      className="text-[var(--ok-accent-deep)] hover:underline cursor-pointer"
                    >
                      {t('全选')}
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setProbesDirty(true)
                        setSelectedProbeIds([])
                      }}
                      className="ph-text-3 hover:ph-text cursor-pointer"
                    >
                      {t('清空')}
                    </button>
                  </>
                )}
                <button
                  type="button"
                  onClick={() => setProbesExpanded((v) => !v)}
                  className="ph-text-3 hover:ph-text cursor-pointer"
                >
                  {probesExpanded ? t('收起') : t('展开')}
                </button>
              </div>
            </div>
            {probesExpanded && (
              <>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 max-h-40 overflow-y-auto pr-0.5">
                  {availableProbes.map((p) => {
                    const checked = selectedProbeIds.includes(p.id)
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => toggleProbe(p.id)}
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
                        <span className="min-w-0 flex-1 truncate text-xs ph-text">
                          {p.name}
                          {!p.enabled && (
                            <span className="ml-1 text-[10px] ph-text-3">({t('停用')})</span>
                          )}
                        </span>
                        <Badge tone="neutral" className="shrink-0">
                          {p.type.toUpperCase()}
                        </Badge>
                      </button>
                    )
                  })}
                </div>
                <p className="text-[11px] ph-text-3">
                  {t('仅勾选的拨测任务会下发到此节点执行，保存后立即同步给在线 Agent')}
                </p>
              </>
            )}
          </div>
        )}

        {/* Section 5: Private admin note */}
        <div className="space-y-1.5 pt-4 border-t ph-border">
          <label className="inline-flex items-center gap-1.5 text-xs font-medium ph-text">
            <Lock className="w-3.5 h-3.5 ph-text-3" />
            <span>{t('私有备注（仅管理员可见）')}</span>
          </label>
          <Input
            size="sm"
            placeholder={t('选填，如商家后台、账号说明或内网信息，不会对访客展示')}
            value={note}
            onChange={setNote}
          />
        </div>

        {error && <Alert tone="danger">{error}</Alert>}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t ph-border">
          <div>
            {node && onRequestResetCycle && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onRequestResetCycle(node)}
              >
                <RotateCcw className="w-3.5 h-3.5" />
                {t('清零本周期流量')}
              </Button>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={onClose}>
              {t('取消')}
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={saving}>
              {node ? t('保存修改') : t('创建并获取安装命令')}
            </Button>
          </div>
        </div>
      </form>
    </Modal>
  )
}
