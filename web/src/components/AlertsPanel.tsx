import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Bell, CheckCircle2, RefreshCw, Send, Trash2 } from 'lucide-react'
import { Alert, Badge, Button, EmptyState, Group, Input, Row, Select, Switch, Tabs, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AlertEvent, AlertSettings, WebhookKind } from '../types'
import { TablePagination, usePagination } from './TablePagination'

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

type AlertSubTab = 'active' | 'history' | 'rules'

export function AlertsPanel({
  onChanged,
  onActiveCountChange,
}: {
  onChanged?: () => void
  onActiveCountChange?: (count: number) => void
} = {}) {
  const { t, tf } = useI18n()
  const [subTab, setSubTab] = useState<AlertSubTab>('active')
  const [active, setActive] = useState<AlertEvent[]>([])
  const [history, setHistory] = useState<AlertEvent[]>([])
  const [settings, setSettings] = useState<AlertSettings>(DEFAULT_SETTINGS)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState('')
  const onActiveCountChangeRef = useRef(onActiveCountChange)
  onActiveCountChangeRef.current = onActiveCountChange
  const activePager = usePagination(active, 10)
  const historyPager = usePagination(history, 10)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [cfg, list] = await Promise.all([api.adminGetAlertSettings(), api.adminListAlerts(200)])
      const activeList = list.active ?? []
      setSettings({ ...DEFAULT_SETTINGS, ...cfg })
      setActive(activeList)
      setHistory(list.alerts ?? [])
      onActiveCountChangeRef.current?.(activeList.length)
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
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Tabs
          className="ph-tabs-header-only"
          label={t('告警分组')}
          value={subTab}
          onChange={(v) => setSubTab(v as AlertSubTab)}
          items={[
            {
              value: 'active',
              label: active.length > 0 ? tf('告警中 ({0})', active.length) : t('告警中'),
              content: null,
            },
            {
              value: 'history',
              label: history.length > 0 ? tf('告警历史 ({0})', history.length) : t('告警历史'),
              content: null,
            },
            { value: 'rules', label: t('规则与通知'), content: null },
          ]}
        />
        <div className="flex items-center gap-2">
          {subTab === 'history' && history.some((h) => h.status === 'resolved') && (
            <Button type="button" variant="ghost" size="sm" onClick={() => void handleClearResolved()}>
              <Trash2 className="w-3.5 h-3.5" />
              {t('清空已恢复记录')}
            </Button>
          )}
          {subTab !== 'rules' && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              iconOnly
              onClick={() => void load()}
              title={t('刷新')}
              aria-label={t('刷新')}
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </Button>
          )}
        </div>
      </div>

      {error && (
        <Alert tone="danger" closable onClose={() => setError('')}>
          {error}
        </Alert>
      )}

      {subTab === 'active' && (
        <div className="space-y-3">
          {loading && active.length === 0 ? (
            <div className="ph-card py-12 text-center text-xs ph-text-3">{t('加载中...')}</div>
          ) : active.length === 0 ? (
            <div className="ph-card py-10">
              <EmptyState
                size="sm"
                icon={<CheckCircle2 className="w-5 h-5 text-[var(--ok-success)]" />}
                title={t('当前无活跃告警')}
                description={t('所有节点与拨测任务运行正常，触发告警后会在此实时展示')}
              />
            </div>
          ) : (
            <>
              <div className="space-y-2">
                {activePager.items.map((a) => (
                  <div
                    key={a.id}
                    className="ph-card p-3.5 sm:p-4 flex items-start justify-between gap-3 border-l-2"
                    style={{
                      borderLeftColor: a.severity === 'critical' ? 'var(--ok-danger)' : 'var(--ok-warning)',
                    }}
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge tone={a.severity === 'critical' ? 'danger' : 'warning'} dot>
                          {a.severity === 'critical' ? t('严重') : t('警告')}
                        </Badge>
                        <span className="text-sm font-medium ph-text break-words">{a.title}</span>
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
              <div className="ph-card">
                <TablePagination
                  total={activePager.total}
                  page={activePager.page}
                  pageSize={activePager.pageSize}
                  pageSizeOptions={[10, 20, 50]}
                  onPageChange={activePager.setPage}
                  onPageSizeChange={activePager.setPageSize}
                  borderTop={false}
                />
              </div>
            </>
          )}
        </div>
      )}

      {subTab === 'rules' && (
      <form onSubmit={handleSave} className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <div className="px-1 flex items-center justify-between gap-2">
            <span className="text-xs ph-text-3">{t('告警开关')}</span>
          </div>
          <Group>
            <Row
              label={
                <span className="inline-flex items-center gap-2">
                  <span>{t('启用告警')}</span>
                  <Badge tone={settings.alert_enabled ? 'success' : 'neutral'} dot>
                    {settings.alert_enabled ? t('已启用') : t('已停用')}
                  </Badge>
                </span>
              }
              description={t('节点离线、资源超限、流量、到期、拨测丢包触发，恢复时自动推送')}
            >
              <Switch
                size="sm"
                checked={settings.alert_enabled}
                onChange={(v) => setSettings((p) => ({ ...p, alert_enabled: v }))}
                aria-label={t('启用告警')}
              />
            </Row>
          </Group>
        </div>

        <div className="space-y-2">
          <div className="px-1 text-xs ph-text-3">{t('告警阈值（全局，0 表示关闭该项阈值）')}</div>
          <div className="ph-card p-4 sm:p-5">
            <div className="grid grid-cols-2 sm:grid-cols-3 gap-x-4 gap-y-3.5">
              <div>
                <label className="block text-xs ph-text-2 mb-1.5">{t('CPU 阈值')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={100}
                  value={String(settings.alert_cpu)}
                  onChange={(v) => setNum('alert_cpu', v)}
                  suffix={<span className="text-xs ph-text-3">%</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5">{t('内存阈值')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={100}
                  value={String(settings.alert_mem)}
                  onChange={(v) => setNum('alert_mem', v)}
                  suffix={<span className="text-xs ph-text-3">%</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5">{t('磁盘阈值')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={100}
                  value={String(settings.alert_disk)}
                  onChange={(v) => setNum('alert_disk', v)}
                  suffix={<span className="text-xs ph-text-3">%</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5">{t('温度阈值')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={150}
                  value={String(settings.alert_temp)}
                  onChange={(v) => setNum('alert_temp', v)}
                  suffix={<span className="text-xs ph-text-3">°C</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5">{t('流量阈值')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={100}
                  value={String(settings.alert_traffic)}
                  onChange={(v) => setNum('alert_traffic', v)}
                  suffix={<span className="text-xs ph-text-3">%</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5">{t('到期提醒')}</label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={365}
                  value={String(settings.alert_expire_days)}
                  onChange={(v) => setNum('alert_expire_days', v)}
                  suffix={<span className="text-xs ph-text-3">{t('天')}</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5" title={t('近 10 分钟丢包率超过该值触发告警')}>
                  {t('拨测丢包阈值')}
                </label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={100}
                  value={String(settings.alert_probe_loss)}
                  onChange={(v) => setNum('alert_probe_loss', v)}
                  suffix={<span className="text-xs ph-text-3">%</span>}
                />
              </div>
              <div>
                <label className="block text-xs ph-text-2 mb-1.5" title={t('TLS 拨测检测到证书剩余天数不超过该值时告警')}>
                  {t('TLS 证书临期')}
                </label>
                <Input
                  size="sm"
                  type="number"
                  min={0}
                  max={90}
                  value={String(settings.alert_tls_days)}
                  onChange={(v) => setNum('alert_tls_days', v)}
                  suffix={<span className="text-xs ph-text-3">{t('天')}</span>}
                />
              </div>
              <div className="col-span-2 sm:col-span-1">
                <label className="block text-xs ph-text-2 mb-1.5" title={t('CPU / 内存 / 磁盘 / 温度连续超限该次数（约每 30 秒一次）后才通知，避免瞬时毛刺误报')}>
                  {t('连续触发防抖')}
                </label>
                <Input
                  size="sm"
                  type="number"
                  min={1}
                  max={10}
                  value={String(settings.alert_hold_count)}
                  onChange={(v) => setNum('alert_hold_count', v)}
                  suffix={<span className="text-xs ph-text-3">{t('次')}</span>}
                />
              </div>
            </div>
            <p className="text-[11px] ph-text-3 mt-3 pt-2.5 border-t ph-border">
              {t('CPU / 内存 / 磁盘 / 温度需连续超限达到防抖次数（每 30 秒检测一次）才会通知，避免瞬时毛刺误报。')}
            </p>
          </div>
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

        <div className="flex flex-wrap items-center justify-end gap-2">
          <Button type="button" variant="outline" size="sm" loading={testing} onClick={() => void handleTest()}>
            <Send className="w-3.5 h-3.5" />
            {t('发送测试通知')}
          </Button>
          <Button type="submit" variant="primary" size="sm" loading={saving}>
            {t('保存告警设置')}
          </Button>
        </div>
      </form>
      )}

      {subTab === 'history' && (
      <div className="space-y-2">
        <div className="ph-card overflow-hidden">
          {history.length === 0 ? (
            <div className="py-8">
              <EmptyState size="sm" icon={<Bell className="w-5 h-5" />} title={t('暂无告警历史')} description={t('触发与恢复记录会保留在这里')} />
            </div>
          ) : (
            <>
              {/* Mobile Alert History Cards */}
              <div className="md:hidden divide-y" style={{ borderColor: 'var(--ok-line)' }}>
                {historyPager.items.map((a) => (
                  <div key={a.id} className="p-3.5 space-y-2">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Badge tone={a.severity === 'critical' ? 'danger' : 'warning'}>
                            {a.severity === 'critical' ? t('严重') : t('警告')}
                          </Badge>
                          <Badge tone={a.status === 'firing' ? 'danger' : 'success'} dot>
                            {a.status === 'firing' ? t('告警中') : t('已恢复')}
                          </Badge>
                        </div>
                        <div className="text-xs font-medium ph-text break-words">{a.title}</div>
                        {a.message && <div className="text-[11px] ph-text-3 break-words">{a.message}</div>}
                      </div>
                      <Button type="button" variant="ghost" size="sm" iconOnly onClick={() => void handleDelete(a.id)} aria-label={t('删除记录')} title={t('删除记录')}>
                        <Trash2 className="w-3.5 h-3.5" />
                      </Button>
                    </div>
                    <div className="text-[11px] ph-text-3 tabular flex flex-wrap gap-x-3 gap-y-0.5">
                      <span>{t('触发时间')} {fmtTime(a.started_at)}</span>
                      {a.resolved_at ? <span>{t('恢复时间')} {fmtTime(a.resolved_at)}</span> : null}
                    </div>
                  </div>
                ))}
              </div>

              {/* Desktop Alert History Table */}
              <div className="hidden md:block overflow-x-auto">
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
                    {historyPager.items.map((a) => (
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
              <TablePagination
                total={historyPager.total}
                page={historyPager.page}
                pageSize={historyPager.pageSize}
                onPageChange={historyPager.setPage}
                onPageSizeChange={historyPager.setPageSize}
              />
            </>
          )}
        </div>
      </div>
      )}
    </div>
  )
}
