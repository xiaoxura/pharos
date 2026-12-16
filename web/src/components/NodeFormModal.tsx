import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Globe, RotateCcw } from 'lucide-react'
import {
  Accordion,
  Alert,
  Button,
  Chip,
  DatePicker,
  Input,
  Segmented,
  Select,
  toast,
  type SelectOptions,
} from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AdminNode, BillingCycle, TrafficMode } from '../types'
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

const QUOTA_PRESETS: { label: string; value: string; unit: 'GB' | 'TB' }[] = [
  { label: '不限', value: '', unit: 'GB' },
  { label: '500 GB', value: '500', unit: 'GB' },
  { label: '1 TB', value: '1', unit: 'TB' },
  { label: '2 TB', value: '2', unit: 'TB' },
  { label: '5 TB', value: '5', unit: 'TB' },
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
  onClose: () => void
  onSaved: (node: AdminNode, isNew: boolean) => void
  onRequestResetCycle?: (node: AdminNode) => void
}

export function NodeFormModal({ open, node, onClose, onSaved, onRequestResetCycle }: Props) {
  const { t, tf } = useI18n()
  const [name, setName] = useState('')
  const [groupName, setGroupName] = useState('')
  const [region, setRegion] = useState('__auto__')
  const [note, setNote] = useState('')
  const [sortOrder, setSortOrder] = useState('0')

  const [limitVal, setLimitVal] = useState('')
  const [limitUnit, setLimitUnit] = useState<'GB' | 'TB'>('GB')
  const [mode, setMode] = useState<TrafficMode>('both')
  const [resetDay, setResetDay] = useState('1')
  const [calibrateGB, setCalibrateGB] = useState('')

  const [billingPrice, setBillingPrice] = useState('')
  const [billingCurrency, setBillingCurrency] = useState('CNY')
  const [billingCycle, setBillingCycle] = useState<string>('__none__')
  const [expiresDate, setExpiresDate] = useState<Date | null>(null)
  const [advancedOpen, setAdvancedOpen] = useState<string[]>([])

  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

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
      setRegion(node.region ? normalizeRegionCode(node.region) : '__auto__')
      setNote(node.note)
      setSortOrder(String(node.sort_order ?? 0))
      setLimitVal(split.value)
      setLimitUnit(split.unit)
      setMode(node.traffic?.mode || 'both')
      setResetDay(String(node.traffic?.reset_day || 1))
      setCalibrateGB('')
      const b = node.billing
      setBillingPrice(b?.price ? String(b.price) : '')
      setBillingCurrency(b?.currency || 'CNY')
      setBillingCycle(b?.cycle || '__none__')
      setExpiresDate(b?.expires_at ? new Date(b.expires_at * 1000) : null)
      setAdvancedOpen(
        Boolean(node.note || node.sort_order || b?.price || b?.expires_at) ? ['advanced'] : [],
      )
    } else {
      setName('')
      setGroupName('')
      setRegion('__auto__')
      setNote('')
      setSortOrder('0')
      setLimitVal('')
      setLimitUnit('GB')
      setMode('both')
      setResetDay('1')
      setCalibrateGB('')
      setBillingPrice('')
      setBillingCurrency('CNY')
      setBillingCycle('__none__')
      setExpiresDate(null)
      setAdvancedOpen([])
    }
    setError('')
  }, [open, node])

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
      const limitBytes =
        limitVal.trim() !== '' && Number.isFinite(numLimit) && numLimit > 0
          ? toQuotaBytes(limitVal, limitUnit)
          : 0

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

      const payload = {
        name: name.trim(),
        group_name: groupName.trim(),
        region: region === '__auto__' ? '' : normalizeRegionCode(region),
        note: note.trim(),
        sort_order: Number(sortOrder) || 0,
        traffic_limit_bytes: limitBytes,
        traffic_mode: mode,
        traffic_reset_day: Math.min(31, Math.max(1, Number(resetDay) || 1)),
        calibrate_used_bytes: calibrateBytes,
        billing_price: Number.isFinite(parsedPrice) && parsedPrice > 0 ? parsedPrice : 0,
        billing_currency: billingCurrency || 'CNY',
        billing_cycle: (billingCycle === '__none__' ? '' : billingCycle) as BillingCycle,
        expires_at: expiresUnix,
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
          ? t('调整名称、月流量配额或校准当前计费周期已用流量')
          : t('创建后自动生成一键 systemd 安装命令')
      }
      maxWidth="xl"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-5">
        {/* Section 1: Basic */}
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
            <Input size="sm" placeholder={t('如 线路机')} value={groupName} onChange={setGroupName} />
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

        {/* Section 2: Monthly traffic quota */}
        <div className="space-y-3.5 pt-4 border-t ph-border">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-medium ph-text">{t('月流量配额')}</span>
            <div className="flex items-center gap-1.5 flex-wrap">
              {QUOTA_PRESETS.map((p) => {
                const active = limitVal === p.value && (p.value === '' || limitUnit === p.unit)
                return (
                  <Chip
                    key={p.label}
                    selected={active}
                    onClick={() => {
                      setLimitVal(p.value)
                      setLimitUnit(p.unit)
                    }}
                  >
                    {t(p.label)}
                  </Chip>
                )
              })}
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11px] ph-text-3 mb-1.5">
                {t('总配额（留空或 0 表示不限）')}
              </label>
              <div className="flex items-center gap-2">
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  step="any"
                  placeholder={t('不限')}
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
          </div>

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
                ? tf('校准当前周期已用流量（当前 {0}，留空不改动）', formatBytes(node.traffic?.used_total))
                : t('初始已用流量（选填，适合月中接入已有流量的机器）')}
            </label>
            <Input
              size="sm"
              type="number"
              min={0}
              step="any"
              placeholder={node ? t('留空保持当前累计') : '0'}
              value={calibrateGB}
              onChange={setCalibrateGB}
              suffix={<span className="text-xs ph-text-3">GB</span>}
            />
          </div>
        </div>

        {/* Section 3: Collapsible advanced billing & note */}
        <div className="pt-2 border-t ph-border">
          <Accordion
            variant="plain"
            value={advancedOpen}
            onChange={setAdvancedOpen}
            items={[
              {
                value: 'advanced',
                title: (
                  <span className="text-xs ph-text-2">
                    {t('高级选项（到期日期、费用、备注、排序 — 仅管理员可见）')}
                  </span>
                ),
                content: (
                  <div className="space-y-3.5 pt-2 pb-1">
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
                          onChange={(v) => setBillingCycle(v)}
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

                    <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
                      <div className="sm:col-span-8">
                        <label className="block text-[11px] ph-text-3 mb-1.5">{t('备注')}</label>
                        <Input
                          size="sm"
                          placeholder={t('选填，如商家 / 套餐说明')}
                          value={note}
                          onChange={setNote}
                        />
                      </div>
                      <div className="sm:col-span-4">
                        <label className="block text-[11px] ph-text-3 mb-1.5">
                          {t('排序权重（小靠前）')}
                        </label>
                        <Input
                          size="sm"
                          type="number"
                          value={sortOrder}
                          onChange={setSortOrder}
                        />
                      </div>
                    </div>
                  </div>
                ),
              },
            ]}
          />
        </div>

        {error && <Alert tone="danger">{error}</Alert>}

        {/* Footer actions */}
        <div className="pt-2 flex flex-wrap items-center justify-between gap-3">
          <div>
            {node && onRequestResetCycle && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onRequestResetCycle(node)}
              >
                <RotateCcw className="w-3.5 h-3.5" />
                {t('清零本周期')}
              </Button>
            )}
          </div>

          <div className="flex items-center gap-2">
            <Button type="button" variant="soft" size="sm" onClick={onClose}>
              {t('取消')}
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={saving}>
              {node ? t('保存修改') : t('创建节点')}
            </Button>
          </div>
        </div>
      </form>
    </Modal>
  )
}
