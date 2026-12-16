import { useEffect, useState, type FormEvent } from 'react'
import { Alert, Button, Chip, Input, Segmented, Switch, toast } from 'oink-ui'
import { api } from '../api'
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
  { label: '广东电信', name: '广东电信', type: 'tcp', target: 'gd-ct-v4.ip.zstaticcdn.com:80' },
  { label: '上海联通', name: '上海联通', type: 'tcp', target: 'sh-cu-v4.ip.zstaticcdn.com:80' },
  { label: '上海移动', name: '上海移动', type: 'tcp', target: 'sh-cm-v4.ip.zstaticcdn.com:80' },
]

export function ProbeFormModal({ open, probe, onClose, onSaved }: Props) {
  const [name, setName] = useState('')
  const [type, setType] = useState<ProbeType>('tcp')
  const [target, setTarget] = useState('')
  const [intervalSec, setIntervalSec] = useState('60')
  const [enabled, setEnabled] = useState(true)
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
    } else {
      setName('')
      setType('tcp')
      setTarget('')
      setIntervalSec('60')
      setEnabled(true)
    }
    setError('')
  }, [open, probe])

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim() || !target.trim()) {
      setError('请填写名称和探测目标')
      return
    }
    setSaving(true)
    setError('')
    try {
      const payload = {
        name: name.trim(),
        type,
        target: target.trim(),
        interval_sec: Math.min(3600, Math.max(10, Number(intervalSec) || 60)),
        enabled,
      }
      if (probe) {
        await api.adminUpdateProbe(probe.id, payload)
        toast.success('拨测任务已更新')
      } else {
        await api.adminCreateProbe(payload)
        toast.success('拨测任务已创建并下发')
      }
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open={open}
      title={probe ? `编辑拨测任务 · ${probe.name}` : '添加网络拨测任务'}
      subtitle="配置后会自动下发给所有在线 Agent 定时测速并记录延迟与丢包"
      maxWidth="md"
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        {!probe && (
          <div className="space-y-1.5">
            <div className="text-[11px] ph-text-3">常用测速目标预设</div>
            <div className="flex flex-wrap gap-1.5">
              {PRESETS.map((p) => (
                <Chip
                  key={p.label}
                  selected={target === p.target}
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
          <label className="block text-xs ph-text-2 mb-1.5">显示名称 *</label>
          <Input
            size="sm"
            placeholder="如 广东电信 / Cloudflare"
            value={name}
            onChange={setName}
            required
            autoFocus
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label className="block text-xs ph-text-2 mb-1.5">探测协议</label>
            <Segmented
              size="sm"
              block
              value={type}
              onChange={(v) => setType(v)}
              options={[
                { value: 'tcp', label: 'TCPing' },
                { value: 'http', label: 'HTTP' },
              ]}
            />
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">探测间隔</label>
            <Input
              size="sm"
              type="number"
              min={10}
              max={3600}
              value={intervalSec}
              onChange={setIntervalSec}
              suffix={<span className="text-xs ph-text-3">秒</span>}
            />
          </div>
        </div>

        <div>
          <label className="block text-xs ph-text-2 mb-1.5">
            {type === 'tcp' ? '目标地址（IP:端口 或 域名:端口）*' : '目标 URL *'}
          </label>
          <Input
            size="sm"
            placeholder={type === 'tcp' ? '如 1.1.1.1:443' : '如 https://www.cloudflare.com'}
            value={target}
            onChange={setTarget}
            required
          />
        </div>

        <div className="flex items-center justify-between pt-1">
          <span className="text-xs ph-text-2">启用此拨测任务</span>
          <Switch size="sm" checked={enabled} onChange={setEnabled} aria-label="启用此拨测任务" />
        </div>

        {error && <Alert tone="danger">{error}</Alert>}

        <div className="pt-2 flex items-center justify-end gap-2">
          <Button type="button" variant="soft" size="sm" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" variant="primary" size="sm" loading={saving}>
            {probe ? '保存修改' : '创建任务'}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
