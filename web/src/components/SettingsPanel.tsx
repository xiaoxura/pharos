import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  Download,
  LayoutGrid,
  List,
  LogOut,
  RefreshCw,
  Trash2,
} from 'lucide-react'
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Code,
  Group,
  Input,
  Row,
  Segmented,
  Switch,
  Tabs,
  toast,
} from 'oink-ui'
import { api } from '../api'
import type { SiteSettings, SystemStatsResponse } from '../types'
import { formatBytes, formatUptime } from '../utils/format'
import type { SettingsSection } from '../utils/route'
import { resolveEndpoint } from '../utils/url'

interface Props {
  settings: SiteSettings
  username?: string
  section: SettingsSection
  onSectionChange: (s: SettingsSection) => void
  onSettingsUpdated: (s: SiteSettings) => void
  onUsernameUpdated: (nextUsername: string) => void
  onError: (msg: string) => void
}

export function SettingsPanel({
  settings,
  username,
  section,
  onSectionChange,
  onSettingsUpdated,
  onUsernameUpdated,
  onError,
}: Props) {
  // General & Monitoring settings
  const [siteName, setSiteName] = useState(settings.site_name)
  const [siteSubtitle, setSiteSubtitle] = useState(settings.site_subtitle ?? '')
  const [publicUrl, setPublicUrl] = useState(settings.public_url ?? '')
  const [defaultViewMode, setDefaultViewMode] = useState<'card' | 'table'>(
    settings.default_view_mode === 'table' ? 'table' : 'card',
  )
  const [publicView, setPublicView] = useState(settings.public_view)
  const [offlineThreshold, setOfflineThreshold] = useState(
    String(settings.offline_threshold_sec ?? 45),
  )
  const [retentionDays, setRetentionDays] = useState(String(settings.retention_days))
  const [savingSettings, setSavingSettings] = useState(false)

  // Account & Session security
  const [newUsername, setNewUsername] = useState(username ?? '')
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [savingAccount, setSavingAccount] = useState(false)
  const [accountErr, setAccountErr] = useState('')
  const [revoking, setRevoking] = useState(false)

  // DB Maintenance & Backup
  const [sysInfo, setSysInfo] = useState<SystemStatsResponse | null>(null)
  const [loadingStats, setLoadingStats] = useState(true)
  const [pruning, setPruning] = useState(false)

  useEffect(() => {
    setSiteName(settings.site_name)
    setSiteSubtitle(settings.site_subtitle ?? '')
    setPublicUrl(settings.public_url ?? '')
    setDefaultViewMode(settings.default_view_mode === 'table' ? 'table' : 'card')
    setPublicView(settings.public_view)
    setOfflineThreshold(String(settings.offline_threshold_sec ?? 45))
    setRetentionDays(String(settings.retention_days))
  }, [settings])

  useEffect(() => {
    setNewUsername(username ?? '')
  }, [username])

  const loadStats = useCallback(async () => {
    setLoadingStats(true)
    try {
      const res = await api.adminSystemStats()
      setSysInfo(res)
    } catch {
      // Non-fatal
    } finally {
      setLoadingStats(false)
    }
  }, [])

  useEffect(() => {
    void loadStats()
  }, [loadStats])

  async function handleSaveSettings(e: FormEvent) {
    e.preventDefault()
    setSavingSettings(true)
    onError('')
    try {
      const updated = await api.adminUpdateSettings({
        site_name: siteName.trim() || 'Pharos',
        site_subtitle: siteSubtitle.trim(),
        public_url: publicUrl.trim(),
        default_view_mode: defaultViewMode,
        public_view: publicView,
        offline_threshold_sec: Math.min(300, Math.max(10, Number(offlineThreshold) || 45)),
        retention_days: Math.min(365, Math.max(1, Number(retentionDays) || 7)),
      })
      onSettingsUpdated(updated)
      setPublicUrl(updated.public_url ?? '')
      toast.success('系统设置已保存并立即生效')
    } catch (err) {
      const msg = err instanceof Error ? err.message : '保存设置失败'
      onError(msg)
      toast.danger(msg)
    } finally {
      setSavingSettings(false)
    }
  }

  async function handleUpdateAccount(e: FormEvent) {
    e.preventDefault()
    setAccountErr('')

    const trimmedUser = newUsername.trim()
    const usernameChanged = trimmedUser !== '' && trimmedUser !== (username ?? '')
    if (!currentPassword) {
      setAccountErr('请输入当前密码以验证身份')
      return
    }
    if (!usernameChanged && !newPassword) {
      setAccountErr('请修改用户名或输入新密码')
      return
    }
    if (newPassword && newPassword.length < 6) {
      setAccountErr('新密码至少需要 6 位')
      return
    }
    if (newPassword && newPassword !== confirmPassword) {
      setAccountErr('两次输入的新密码不一致')
      return
    }

    setSavingAccount(true)
    try {
      const res = await api.adminUpdateAccount({
        current_password: currentPassword,
        new_username: usernameChanged ? trimmedUser : undefined,
        new_password: newPassword || undefined,
      })
      onUsernameUpdated(res.username)
      setCurrentPassword('')
      setNewPassword('')
      setConfirmPassword('')
      toast.success(
        res.revoked_sessions > 0
          ? `账号已更新，并已注销其他 ${res.revoked_sessions} 个登录会话`
          : '管理员凭证已更新',
      )
      void loadStats()
    } catch (err) {
      setAccountErr(err instanceof Error ? err.message : '更新账号失败')
    } finally {
      setSavingAccount(false)
    }
  }

  async function handleRevokeOthers() {
    setRevoking(true)
    setAccountErr('')
    try {
      const res = await api.adminRevokeOtherSessions()
      toast.success(
        res.revoked_sessions > 0
          ? `已注销其他 ${res.revoked_sessions} 台设备的会话`
          : '当前仅此设备在线',
      )
      void loadStats()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : '操作失败')
    } finally {
      setRevoking(false)
    }
  }

  async function handlePrune() {
    setPruning(true)
    onError('')
    try {
      const res = await api.adminSystemPrune()
      if (sysInfo) {
        setSysInfo({ ...sysInfo, stats: res.stats })
      }
      const { metrics_deleted, probes_deleted, sessions_deleted } = res.report
      toast.success(
        `清理完成：指标 ${metrics_deleted} 条 · 拨测 ${probes_deleted} 条 · 会话 ${sessions_deleted} 条`,
      )
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : '清理失败')
    } finally {
      setPruning(false)
    }
  }

  const resolvedOrigin = resolveEndpoint(publicUrl).origin

  const generalContent = (
    <form onSubmit={handleSaveSettings} className="space-y-5 pt-4">
      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">站点与访问地址</div>
        <Group>
          <Row
            label="站点名称"
            description="显示在浏览器标题与导航栏左上角"
            controlWidth={280}
            stack="auto"
          >
            <Input size="sm" value={siteName} onChange={setSiteName} placeholder="Pharos" />
          </Row>

          <Row
            label="首页副标题 / 公告"
            description="可选，显示在监控首页顶部的简洁横幅中，留空隐藏"
            controlWidth={360}
            stack="auto"
          >
            <Input
              size="sm"
              maxLength={200}
              value={siteSubtitle}
              onChange={setSiteSubtitle}
              placeholder="例如：个人 VPS 探针监控 · 实时同步"
              clearable
            />
          </Row>

          <Row
            label="外部访问地址（域名 / IP）"
            description={
              <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
                <span>
                  生效基准 <Code>{resolvedOrigin}</Code>
                </span>
                <span>·</span>
                <span>
                  MCP <Code>{resolvedOrigin}/mcp</Code>
                </span>
              </span>
            }
            controlWidth={380}
            stack="auto"
          >
            <div className="flex items-center gap-2 w-full">
              <Input
                size="sm"
                value={publicUrl}
                onChange={setPublicUrl}
                placeholder="https://probe.example.com"
                clearable
                className="flex-1 min-w-0"
              />
              <Button
                type="button"
                variant="soft"
                size="sm"
                onClick={() => setPublicUrl(window.location.origin)}
              >
                当前地址
              </Button>
            </div>
          </Row>

          <Row
            label="访客默认首页视图"
            description="新访客首次打开监控页时默认采用的布局"
            stack="auto"
          >
            <Segmented
              size="sm"
              value={defaultViewMode}
              onChange={(v) => setDefaultViewMode(v)}
              options={[
                { value: 'card', label: '卡片', icon: <LayoutGrid className="w-3.5 h-3.5" /> },
                { value: 'table', label: '表格', icon: <List className="w-3.5 h-3.5" /> },
              ]}
            />
          </Row>
        </Group>
      </div>

      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">监控与数据策略</div>
        <Group>
          <Row
            label="公开只读访问"
            description="关闭后，访问监控总览与节点详情均需先登录管理员账号"
          >
            <Switch
              size="sm"
              checked={publicView}
              onChange={setPublicView}
              aria-label="公开只读访问"
            />
          </Row>

          <Row
            label="节点离线判定超时"
            description="超过该时长未收到心跳则判定离线（10–300 秒，无需重启）"
            controlWidth={140}
          >
            <Input
              size="sm"
              type="number"
              min={10}
              max={300}
              value={offlineThreshold}
              onChange={setOfflineThreshold}
              suffix={<span className="text-xs ph-text-3">秒</span>}
            />
          </Row>

          <Row
            label="历史数据保留期"
            description="超出保留期的时序指标与拨测采样会自动清理（1–365 天）"
            controlWidth={140}
          >
            <Input
              size="sm"
              type="number"
              min={1}
              max={365}
              value={retentionDays}
              onChange={setRetentionDays}
              suffix={<span className="text-xs ph-text-3">天</span>}
            />
          </Row>
        </Group>
      </div>

      <div className="flex items-center justify-end gap-2 pt-1">
        <Button type="submit" variant="primary" size="sm" loading={savingSettings}>
          保存系统设置
        </Button>
      </div>
    </form>
  )

  const securityContent = (
    <div className="space-y-5 pt-4">
      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">当前会话</div>
        <Group>
          <Row
            leading={<Avatar name={username || 'admin'} size="md" />}
            label={
              <span className="inline-flex items-center gap-2">
                <span>{username || 'admin'}</span>
                <Badge tone="neutral">系统管理员</Badge>
              </span>
            }
            description={`当前有效登录会话：${sysInfo ? sysInfo.stats.active_sessions : '-'} 个`}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              loading={revoking}
              onClick={() => void handleRevokeOthers()}
            >
              <LogOut className="w-3.5 h-3.5" />
              注销其他设备
            </Button>
          </Row>
        </Group>
      </div>

      <form onSubmit={handleUpdateAccount} className="space-y-4">
        <div className="space-y-2">
          <div className="px-1 text-xs ph-text-3">修改登录凭证</div>
          <Group>
            <Row label="管理员用户名" controlWidth={280} stack="auto">
              <Input
                size="sm"
                value={newUsername}
                onChange={setNewUsername}
                autoComplete="username"
              />
            </Row>

            <Row
              label="当前密码"
              description="修改用户名或密码时必填，用于验证身份"
              controlWidth={280}
              stack="auto"
            >
              <Input
                size="sm"
                type="password"
                value={currentPassword}
                onChange={setCurrentPassword}
                autoComplete="current-password"
                placeholder="输入当前密码"
              />
            </Row>

            <Row
              label="新密码"
              description="留空则不修改密码；修改密码会自动注销其他设备"
              controlWidth={280}
              stack="auto"
            >
              <Input
                size="sm"
                type="password"
                value={newPassword}
                onChange={setNewPassword}
                autoComplete="new-password"
                placeholder="至少 6 位"
              />
            </Row>

            <Row label="确认新密码" controlWidth={280} stack="auto">
              <Input
                size="sm"
                type="password"
                value={confirmPassword}
                onChange={setConfirmPassword}
                autoComplete="new-password"
                placeholder="再次输入新密码"
              />
            </Row>
          </Group>
        </div>

        {accountErr && <Alert tone="danger">{accountErr}</Alert>}

        <div className="flex justify-end">
          <Button type="submit" variant="primary" size="sm" loading={savingAccount}>
            更新凭证
          </Button>
        </div>
      </form>
    </div>
  )

  const storageContent = (
    <div className="space-y-5 pt-4">
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
        <div className="ph-card px-4 py-3.5">
          <div className="text-[11px] ph-text-3">SQLite 体积</div>
          <div className="text-lg font-medium ph-text mt-1 tabular">
            {sysInfo ? formatBytes(sysInfo.stats.db_size_bytes) : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5">WAL 单文件存储</div>
        </div>
        <div className="ph-card px-4 py-3.5">
          <div className="text-[11px] ph-text-3">指标采样记录</div>
          <div className="text-lg font-medium ph-text mt-1 tabular">
            {sysInfo ? sysInfo.stats.metric_count.toLocaleString() : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5">
            {sysInfo ? `${sysInfo.stats.node_count} 台节点` : '—'}
          </div>
        </div>
        <div className="ph-card px-4 py-3.5">
          <div className="text-[11px] ph-text-3">网络拨测记录</div>
          <div className="text-lg font-medium ph-text mt-1 tabular">
            {sysInfo ? sysInfo.stats.probe_result_count.toLocaleString() : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5">
            {sysInfo ? `${sysInfo.stats.probe_target_count} 个拨测目标` : '—'}
          </div>
        </div>
        <div className="ph-card px-4 py-3.5">
          <div className="flex items-center justify-between">
            <span className="text-[11px] ph-text-3">主控运行时长</span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              iconOnly
              onClick={() => void loadStats()}
              aria-label="刷新统计"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loadingStats ? 'animate-spin' : ''}`} />
            </Button>
          </div>
          <div className="text-lg font-medium ph-text mt-1 tabular">
            {sysInfo ? formatUptime(sysInfo.uptime_sec) : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5">
            {sysInfo ? `v${sysInfo.version} (${sysInfo.commit.slice(0, 7)})` : '—'}
          </div>
        </div>
      </div>

      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">维护与备份</div>
        <Group>
          <Row
            label="立即清理过期采样数据"
            description={`按当前 ${retentionDays} 天保留策略清理过期指标、拨测记录与失效会话，并截断 WAL 回收空间`}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              loading={pruning}
              onClick={() => void handlePrune()}
            >
              <Trash2 className="w-3.5 h-3.5" />
              立即清理
            </Button>
          </Row>

          <Row
            label="导出配置与节点备份（JSON）"
            description="导出系统设置、节点清单（含流量配额与账单）及拨测目标，自动剔除 Agent 密钥与登录凭证"
          >
            <Button
              type="button"
              variant="primary"
              size="sm"
              onClick={() => {
                window.location.href = '/api/admin/system/export'
              }}
            >
              <Download className="w-3.5 h-3.5" />
              下载 JSON
            </Button>
          </Row>
        </Group>
      </div>
    </div>
  )

  return (
    <Tabs
      label="系统设置分组"
      value={section}
      onChange={(v) => onSectionChange(v as SettingsSection)}
      items={[
        { value: 'general', label: '常规设置', content: generalContent },
        { value: 'security', label: '账号安全', content: securityContent },
        { value: 'storage', label: '存储维护', content: storageContent },
      ]}
    />
  )
}
