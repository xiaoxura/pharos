import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Bell, RefreshCw, Send, Trash2 } from 'lucide-react'
import { Alert, Badge, Button, EmptyState, Group, Input, Row, Select, Switch, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AlertEvent, AlertSettings, WebhookKind } from '../types'

const DEFAULT_SETTINGS: AlertSettings = {
  alert_enabled: true,
  alert_cpu: 90,
  alert_mem: 90,
  alert_disk: 90,
  alert_temp: 85,
  alert_traffic: 90,
  alert_expire_days: 7,
  alert_probe_loss: 50,
  alert_tls_days: 14,
  alert_hold_count: 2,
  notify_webhook: '',
  notify_webhook_kind: 'generic',
  notify_telegram_token: '',
  notify_telegram_chat: '',
}

const WEBHOOK_PLACEHOLDERS: Record<WebhookKind, string> = {
  generic: 'https://example.com/webhook',
  feishu: 'https://open.feishu.cn/open-apis/bot/v2/hook/...',
  dingtalk: 'https://oapi.dingtalk.com/robot/send?access_token=...',
  wecom: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
  bark: 'https://api.day.app/YOUR_KEY/',
  discord: 'https://discord.com/api/webhooks/...',
}

function fmtTime(ts?: number): string {
  if (!ts) return '-'
  const d = new Date(ts * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

export function AlertsPanel({ onChanged }: { onChanged?: () => void } = {}) {
  const { t, tf } = useI18n()
  const [active, setActive] = useState<AlertEvent[]>([])
  const [history, setHistory] = useState<AlertEvent[]>([])
  const [settings, setSettings] = useState<AlertSettings>(DEFAULT_SETTINGS)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [cfg, list] = await Promise.all([api.adminGetAlertSettings(), api.adminListAlerts(200)])
      setSettings({ ...DEFAULT_SETTINGS, ...cfg })
      setActive(list.active ?? [])
      setHistory(list.alerts ?? [])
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

  function setNum(key: keyof AlertSettings, raw: string) {
    const n = Number(raw)
    setSettings((prev) => ({ ...prev, [key]: Number.isFinite(n) ? n : 0 }))
  }

  async function handleSave(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      const updated = await api.adminUpdateAlertSettings(settings)
      setSettings({ ...DEFAULT_SETTINGS, ...updated })
      toast.success(t('告警设置已保存'))
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('保存失败')
      setError(msg)
      toast.danger(msg)
    } finally {
      setSaving(false)
    }
  }

  async function handleTest() {
    setTesting(true)
    setError('')
    try {
      await api.adminTestAlert({
        notify_webhook: settings.notify_webhook,
        notify_webhook_kind: settings.notify_webhook_kind,
        notify_telegram_token: settings.notify_telegram_token,
        notify_telegram_chat: settings.notify_telegram_chat,
      })
      toast.success(t('测试通知已发送，请检查接收端'))
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('操作失败')
      setError(msg)
      toast.danger(msg)
    } finally {
      setTesting(false)
    }
  }

  async function handleDelete(id: number) {
    try {
      await api.adminDeleteAlert(id)
      toast.success(t('告警记录已删除'))
      await load()
      onChanged?.()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
    }
  }

  async function handleClearResolved() {
    try {
      const res = await api.adminClearResolvedAlerts()
      toast.success(tf('已清理已恢复告警 {0} 条', res.deleted))
      await load()
      onChanged?.()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
    }
  }

  return (
    <div className="space-y-5">
      {error && (
        <Alert tone="danger" closable onClose={() => setError('')}>
          {error}
        </Alert>
      )}

      <form onSubmit={handleSave} className="space-y-4">
        <div className="ph-card p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-medium ph-text">{t('告警设置')}</h3>
              <p className="text-xs ph-text-3 mt-0.5">
                {t('节点离线、资源超限、流量、到期、拨测丢包触发，恢复时自动推送')}
              </p>
            </div>
            <Button type="button" variant="ghost" size="sm" iconOnly onClick={() => void load()} aria-label={t('刷新')}>
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </Button>
          </div>

          <Group>
            <Row label={t('启用告警')} description={t('关闭后不评估也不记录告警')}>
              <Switch
                size="sm"
                checked={settings.alert_enabled}
                onChange={(v) => setSettings((p) => ({ ...p, alert_enabled: v }))}
                aria-label={t('启用告警')}
              />
            </Row>
          </Group>

          <div className="space-y-2">
            <div className="px-1 text-xs ph-text-3">{t('告警阈值（全局，0 表示关闭该项阈值）')}</div>
            <Group>
              <Row label={t('CPU 阈值 (%)')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={100} value={String(settings.alert_cpu)} onChange={(v) => setNum('alert_cpu', v)} />
              </Row>
              <Row label={t('内存阈值 (%)')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={100} value={String(settings.alert_mem)} onChange={(v) => setNum('alert_mem', v)} />
              </Row>
              <Row label={t('磁盘阈值 (%)')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={100} value={String(settings.alert_disk)} onChange={(v) => setNum('alert_disk', v)} />
              </Row>
              <Row label={t('温度阈值 (°C)')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={150} value={String(settings.alert_temp)} onChange={(v) => setNum('alert_temp', v)} />
              </Row>
              <Row label={t('流量阈值 (%)')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={100} value={String(settings.alert_traffic)} onChange={(v) => setNum('alert_traffic', v)} />
              </Row>
              <Row label={t('到期提醒 (天)')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={365} value={String(settings.alert_expire_days)} onChange={(v) => setNum('alert_expire_days', v)} />
              </Row>
              <Row label={t('拨测丢包阈值 (%)')} description={t('近 10 分钟丢包率超过该值触发告警')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={100} value={String(settings.alert_probe_loss)} onChange={(v) => setNum('alert_probe_loss', v)} />
              </Row>
              <Row label={t('TLS 证书临期 (天)')} description={t('TLS 拨测检测到证书剩余天数不超过该值时告警')} controlWidth={120}>
                <Input size="sm" type="number" min={0} max={90} value={String(settings.alert_tls_days)} onChange={(v) => setNum('alert_tls_days', v)} />
              </Row>
              <Row label={t('连续触发防抖 (次)')} description={t('CPU / 内存 / 磁盘 / 温度连续超限该次数（约每 30 秒一次）后才通知，避免瞬时毛刺误报')} controlWidth={120}>
                <Input size="sm" type="number" min={1} max={10} value={String(settings.alert_hold_count)} onChange={(v) => setNum('alert_hold_count', v)} />
              </Row>
            </Group>
          </div>

          <div className="space-y-2">
            <div className="px-1 text-xs ph-text-3">{t('通知渠道（可选，留空则只记录不推送）')}</div>
            <Group>
              <Row label={t('Webhook 类型')} description={t('自动按所选平台格式化推送消息，无需中转脚本')} controlWidth={220} stack="auto">
                <Select
                  size="sm"
                  block
                  value={settings.notify_webhook_kind || 'generic'}
                  onChange={(v) => setSettings((p) => ({ ...p, notify_webhook_kind: v as WebhookKind }))}
                  options={[
                    { value: 'generic', label: t('通用 JSON') },
                    { value: 'feishu', label: t('飞书') },
                    { value: 'dingtalk', label: t('钉钉') },
                    { value: 'wecom', label: t('企业微信') },
                    { value: 'bark', label: 'Bark' },
                    { value: 'discord', label: 'Discord' },
                  ]}
                />
              </Row>
              <Row label={t('Webhook 地址')} description={t('Webhook 会以 POST JSON 推送告警（title / message / level / event / node 等字段）')} controlWidth={360} stack="auto">
                <Input
                  size="sm"
                  value={settings.notify_webhook}
                  onChange={(v) => setSettings((p) => ({ ...p, notify_webhook: v }))}
                  placeholder={WEBHOOK_PLACEHOLDERS[settings.notify_webhook_kind] ?? WEBHOOK_PLACEHOLDERS.generic}
                  clearable
                />
              </Row>
              <Row label={t('Telegram Bot Token')} controlWidth={360} stack="auto">
                <Input
                  size="sm"
                  type="password"
                  value={settings.notify_telegram_token}
                  onChange={(v) => setSettings((p) => ({ ...p, notify_telegram_token: v }))}
                  placeholder="123456:ABC..."
                  autoComplete="off"
                  clearable
                />
              </Row>
              <Row label={t('Telegram Chat ID')} controlWidth={240} stack="auto">
                <Input
                  size="sm"
                  value={settings.notify_telegram_chat}
                  onChange={(v) => setSettings((p) => ({ ...p, notify_telegram_chat: v }))}
                  placeholder="-100123456"
                  clearable
                />
              </Row>
            </Group>
          </div>

          <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
            <Button type="button" variant="outline" size="sm" loading={testing} onClick={() => void handleTest()}>
              <Send className="w-3.5 h-3.5" />
              {t('发送测试通知')}
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={saving}>
              {t('保存告警设置')}
            </Button>
          </div>
        </div>
      </form>

      <div className="ph-card p-5 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-medium ph-text inline-flex items-center gap-2">
            <Bell className="w-4 h-4" />
            {tf('告警中 ({0})', active.length)}
          </h3>
        </div>
        {active.length === 0 ? (
          <div className="py-6 text-center text-xs ph-text-3">{t('暂无进行中的告警')}</div>
        ) : (
          <div className="space-y-2">
            {active.map((a) => (
              <div key={a.id} className="rounded-[var(--ok-r-2)] border ph-border p-3 flex items-start justify-between gap-3">
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge tone={a.severity === 'critical' ? 'danger' : 'warning'} dot>
                      {a.severity === 'critical' ? t('严重') : t('警告')}
                    </Badge>
                    <span className="text-sm font-medium ph-text">{a.title}</span>
                  </div>
                  <div className="text-xs ph-text-2 break-words">{a.message}</div>
                  <div className="text-[11px] ph-text-3 tabular">{t('触发时间')} {fmtTime(a.started_at)}</div>
                </div>
                <Button type="button" variant="ghost" size="sm" iconOnly onClick={() => void handleDelete(a.id)} title={t('删除')} aria-label={t('删除')}>
                  <Trash2 className="w-3.5 h-3.5" />
                </Button>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="ph-card overflow-hidden">
        <div className="px-5 py-4 flex flex-wrap items-center justify-between gap-2 border-b ph-border">
          <h3 className="text-sm font-medium ph-text">{t('告警历史')}</h3>
          {history.some((h) => h.status === 'resolved') && (
            <Button type="button" variant="ghost" size="sm" onClick={() => void handleClearResolved()}>
              <Trash2 className="w-3.5 h-3.5" />
              {t('清空已恢复记录')}
            </Button>
          )}
        </div>
        {history.length === 0 ? (
          <div className="py-8">
            <EmptyState size="sm" icon={<Bell className="w-5 h-5" />} title={t('暂无告警历史')} description={t('触发与恢复记录会保留在这里')} />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs ph-table">
              <thead>
                <tr>
                  <th className="py-2.5 px-4">{t('级别')}</th>
                  <th className="py-2.5 px-4">{t('标题')}</th>
                  <th className="py-2.5 px-4">{t('状态')}</th>
                  <th className="py-2.5 px-4">{t('触发时间')}</th>
                  <th className="py-2.5 px-4">{t('恢复时间')}</th>
                  <th className="py-2.5 px-4 text-right">{t('删除')}</th>
                </tr>
              </thead>
              <tbody>
                {history.map((a) => (
                  <tr key={a.id} className="ph-row-hover">
                    <td className="py-2.5 px-4">
                      <Badge tone={a.severity === 'critical' ? 'danger' : 'warning'}>
                        {a.severity === 'critical' ? t('严重') : t('警告')}
                      </Badge>
                    </td>
                    <td className="py-2.5 px-4">
                      <div className="ph-text font-medium">{a.title}</div>
                      <div className="ph-text-3 text-[11px] mt-0.5 max-w-md break-words">{a.message}</div>
                    </td>
                    <td className="py-2.5 px-4">
                      <Badge tone={a.status === 'firing' ? 'danger' : 'success'} dot>
                        {a.status === 'firing' ? t('告警中') : t('已恢复')}
                      </Badge>
                    </td>
                    <td className="py-2.5 px-4 tabular ph-text-2 whitespace-nowrap">{fmtTime(a.started_at)}</td>
                    <td className="py-2.5 px-4 tabular ph-text-2 whitespace-nowrap">{a.resolved_at ? fmtTime(a.resolved_at) : '-'}</td>
                    <td className="py-2.5 px-4 text-right">
                      <Button type="button" variant="ghost" size="sm" iconOnly onClick={() => void handleDelete(a.id)} aria-label={t('删除记录')} title={t('删除记录')}>
                        <Trash2 className="w-3.5 h-3.5" />
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  )
}
