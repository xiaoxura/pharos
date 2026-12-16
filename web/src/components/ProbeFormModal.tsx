import { useEffect, useState, type FormEvent } from 'react'
import { Alert, Button, Chip, Input, Segmented, Switch, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { ProbeTarget, ProbeType } from '../types'
import { Modal } from './Modal'

interface Props {
  open: boolean
  probe: ProbeTarget | null
  onClose: () => void
  onSaved: () => void
}

const PRESETS: { label: string; name: string; type: ProbeType; target: string }[] = [
  { label: 'Cloudflare', name: 'Cloudflare', type: 'tcp', target: '1.1.1.1:443' },
  { label: 'Google DNS', name: 'Google', type: 'tcp', target: '8.8.8.8:443' },
  { label: 'Google DNS 解析', name: 'DNS Google', type: 'dns', target: 'www.google.com@8.8.8.8' },
  { label: 'TLS 证书', name: 'TLS', type: 'tls', target: 'www.cloudflare.com:443' },
  { label: 'ICMP Ping', name: 'Ping', type: 'icmp', target: '1.1.1.1' },
]

export function ProbeFormModal({ open, probe, onClose, onSaved }: Props) {
  const { t } = useI18n()
  const [name, setName] = useState('')
  const [type, setType] = useState<ProbeType>('tcp')
  const [target, setTarget] = useState('')
  const [intervalSec, setIntervalSec] = useState('60')
  const [enabled, setEnabled] = useState(true)
  const [expectStatus, setExpectStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    if (probe) {
      setName(probe.name)
      setType(probe.type)
      setTarget(probe.target)
      setIntervalSec(String(probe.interval_sec))
      setEnabled(probe.enabled)
      setExpectStatus(probe.expect_status ? String(probe.expect_status) : '')
      setKeyword(probe.keyword ?? '')
    } else {
      setName('')
      setType('tcp')
      setTarget('')
      setIntervalSec('60')
      setEnabled(true)
      setExpectStatus('')
      setKeyword('')
    }
    setError('')
  }, [open, probe])

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim() || !target.trim()) {
      setError(t('请填写名称和探测目标'))
      return
    }
    setSaving(true)
    setError('')
    try {
      const statusNum = Number(expectStatus)
      const payload = {
        name: name.trim(),
        type,
        target: target.trim(),
        interval_sec: Math.min(3600, Math.max(10, Number(intervalSec) || 60)),
        enabled,
        expect_status: type === 'http' && Number.isFinite(statusNum) ? Math.max(0, Math.floor(statusNum)) : 0,
        keyword: type === 'http' ? keyword.trim() : '',
      }
      if (probe) {
        await api.adminUpdateProbe(probe.id, payload)
        toast.success(t('拨测任务已更新'))
      } else {
        await api.adminCreateProbe(payload)
        toast.success(t('拨测任务已创建并下发'))
      }
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('保存失败'))
    } finally {
      setSaving(false)
    }
  }

  const targetLabel =
    type === 'tcp'
      ? t('目标地址（IP:端口 或 域名:端口）*')
      : type === 'http'
        ? t('目标 URL *')
        : type === 'icmp'
          ? t('目标主机 / IP *')
          : type === 'dns'
            ? t('目标域名（可写 域名@DNS服务器）*')
            : t('TLS 目标（域名:端口）*')

  const placeholder =
    type === 'tcp'
      ? '1.1.1.1:443'
      : type === 'http'
        ? 'https://www.cloudflare.com'
        : type === 'icmp'
          ? '1.1.1.1'
          : type === 'dns'
            ? 'www.google.com@8.8.8.8'
            : 'www.cloudflare.com:443'

  return (
    <Modal
      open={open}
      title={probe ? `${t('编辑拨测任务')} · ${probe.name}` : t('添加拨测任务')}
      subtitle={t('配置后会自动下发给所有在线 Agent 定时测速并记录延迟与丢包')}
      maxWidth="md"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        {!probe && (
          <div className="space-y-1.5">
            <div className="text-[11px] ph-text-3">{t('常用测速目标预设')}</div>
            <div className="flex flex-wrap gap-1.5">
              {PRESETS.map((p) => (
                <Chip
                  key={p.label}
                  selected={target === p.target && type === p.type}
                  onClick={() => {
                    setName(p.name)
                    setType(p.type)
                    setTarget(p.target)
                  }}
                >
                  {p.label}
                </Chip>
              ))}
            </div>
          </div>
        )}

        <div>
          <label className="block text-xs ph-text-2 mb-1.5">{t('显示名称')} *</label>
          <Input
            size="sm"
            placeholder={t('如 广东电信 / Cloudflare')}
            value={name}
            onChange={setName}
            required
            autoFocus
          />
        </div>

        <div>
          <label className="block text-xs ph-text-2 mb-1.5">{t('探测协议')}</label>
          <div className="overflow-x-auto pb-1 -mx-1 px-1">
            <Segmented
              size="sm"
              value={type}
              onChange={(v) => setType(v as ProbeType)}
              options={[
                { value: 'tcp', label: 'TCP' },
                { value: 'http', label: 'HTTP' },
                { value: 'icmp', label: 'ICMP' },
                { value: 'dns', label: 'DNS' },
                { value: 'tls', label: 'TLS' },
              ]}
            />
          </div>
        </div>

        <div>
          <label className="block text-xs ph-text-2 mb-1.5">{targetLabel}</label>
          <Input
            size="sm"
            placeholder={placeholder}
            value={target}
            onChange={setTarget}
            required
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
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
          {type === 'http' && (
            <div>
              <label className="block text-xs ph-text-2 mb-1.5">{t('期望 HTTP 状态码（可留空）')}</label>
              <Input
                size="sm"
                type="number"
                min={100}
                max={599}
                value={expectStatus}
                onChange={setExpectStatus}
                placeholder="200"
              />
            </div>
          )}
        </div>

        {type === 'http' && (
          <div>
            <label className="block text-xs ph-text-2 mb-1.5">{t('响应关键词（可留空）')}</label>
            <Input
              size="sm"
              value={keyword}
              onChange={setKeyword}
              placeholder="ok"
              clearable
            />
          </div>
        )}

        <div className="flex items-center justify-between pt-1">
          <span className="text-xs ph-text-2">{t('启用此拨测任务')}</span>
          <Switch size="sm" checked={enabled} onChange={setEnabled} aria-label={t('启用此拨测任务')} />
        </div>

        {error && <Alert tone="danger">{error}</Alert>}

        <div className="pt-2 flex items-center justify-end gap-2">
          <Button type="button" variant="soft" size="sm" onClick={onClose}>
            {t('取消')}
          </Button>
          <Button type="submit" variant="primary" size="sm" loading={saving}>
            {probe ? t('保存修改') : t('创建任务')}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
