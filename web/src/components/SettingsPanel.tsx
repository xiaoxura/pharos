import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import {
  ArrowUpCircle,
  Check,
  CloudDownload,
  Copy,
  Database,
  DatabaseBackup,
  Download,
  ExternalLink,
  FileSpreadsheet,
  LayoutGrid,
  List,
  LogOut,
  RefreshCw,
  Save,
  Trash2,
  Upload,
} from 'lucide-react'
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Code,
  Group,
  Input,
  Progress,
  Row,
  Segmented,
  Select,
  Switch,
  Tabs,
  toast,
} from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type {
  AdminNode,
  BackupInfo,
  BackupsResponse,
  HostedAgentInfo,
  SiteSettings,
  SystemStatsResponse,
  SystemUpdateCheckResult,
  SystemUpdateInfo,
} from '../types'
import { formatBytes, formatUptime } from '../utils/format'
import type { SettingsSection } from '../utils/route'
import { resolveEndpoint } from '../utils/url'
import { ConfirmModal } from './Modal'

interface Props {
  settings: SiteSettings
  username?: string
  section: SettingsSection
  onSectionChange: (s: SettingsSection) => void
  onSettingsUpdated: (s: SiteSettings) => void
  onUsernameUpdated: (nextUsername: string) => void
  onError: (msg: string) => void
}

const MIRROR_DIRECT_VALUE = '__direct__'
const MIRROR_CUSTOM_VALUE = '__custom__'

const GITHUB_MIRROR_PRESETS: { label: string; value: string }[] = [
  { label: 'gh-proxy.org', value: 'https://gh-proxy.org/' },
  { label: 'gh-proxy.com', value: 'https://gh-proxy.com/' },
  { label: 'hk.gh-proxy.org', value: 'https://hk.gh-proxy.org/' },
  { label: 'cdn.gh-proxy.org', value: 'https://cdn.gh-proxy.org/' },
  { label: 'edgeone.gh-proxy.org', value: 'https://edgeone.gh-proxy.org/' },
  { label: 'v6.gh-proxy.org', value: 'https://v6.gh-proxy.org/' },
  { label: 'tvv.tw', value: 'https://tvv.tw/' },
  { label: 'git.yylx.win', value: 'https://git.yylx.win/' },
  { label: 'gh.dpik.top', value: 'https://gh.dpik.top/' },
  { label: 'wget.la', value: 'https://wget.la/' },
  { label: 'ghfile.geekertao.top', value: 'https://ghfile.geekertao.top/' },
  { label: 'gh.nxnow.top', value: 'https://gh.nxnow.top/' },
]

function normalizeMirrorCompare(raw: string): string {
  const s = raw.trim()
  return s ? `${s.replace(/\/+$/, '')}/` : ''
}

function isPresetMirror(raw: string): boolean {
  const norm = normalizeMirrorCompare(raw)
  return GITHUB_MIRROR_PRESETS.some((p) => p.value === norm)
}

interface AgentSyncProgressState {
  stage: 'checksums' | 'downloading' | 'verifying'
  total: number
  completed: number
  currentName?: string
  currentIndex: number
  downloaded: number
  totalBytes: number
  filePercent: number
  targets: string[]
  doneMap: Record<string, { ok: boolean; error?: string }>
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
  const { t, tf } = useI18n()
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
  const [backupsInfo, setBackupsInfo] = useState<BackupsResponse | null>(null)
  const [creatingBackup, setCreatingBackup] = useState(false)
  const [restoreFile, setRestoreFile] = useState<File | null>(null)
  const [restoring, setRestoring] = useState(false)
  const [confirmRestore, setConfirmRestore] = useState(false)
  const [exportNodes, setExportNodes] = useState<AdminNode[]>([])
  const [exportNodeId, setExportNodeId] = useState('')
  const [exportRange, setExportRange] = useState('7d')

  // Controller Self-Update & Hosted Agent Binaries
  const [updateInfo, setUpdateInfo] = useState<SystemUpdateInfo | null>(null)
  const [checkResult, setCheckResult] = useState<SystemUpdateCheckResult | null>(null)
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [updateMirror, setUpdateMirror] = useState(settings.github_mirror ?? '')
  const [customMirrorMode, setCustomMirrorMode] = useState(() => {
    const norm = normalizeMirrorCompare(settings.github_mirror ?? '')
    return norm !== '' && !isPresetMirror(norm)
  })
  const [savingMirror, setSavingMirror] = useState(false)
  const [syncAgentsOnUpdate, setSyncAgentsOnUpdate] = useState(true)
  const [updatingController, setUpdatingController] = useState(false)
  const [controllerUpdateMode, setControllerUpdateMode] = useState<'github' | 'upload' | null>(null)
  const [controllerUpdateProgress, setControllerUpdateProgress] = useState<{
    stage: 'checksums' | 'downloading' | 'verifying' | 'syncing_agent' | 'applying'
    name: string
    index?: number
    total?: number
    downloaded: number
    totalBytes: number
    percent: number
  } | null>(null)
  const [controllerUploadProgress, setControllerUploadProgress] = useState<{
    fileName: string
    loaded: number
    total: number
    percent: number
    stage: 'uploading' | 'verifying'
  } | null>(null)
  const [confirmGitHubUpdate, setConfirmGitHubUpdate] = useState(false)
  const [controllerFile, setControllerFile] = useState<File | null>(null)
  const [confirmUploadUpdate, setConfirmUploadUpdate] = useState(false)
  const [restartingNotice, setRestartingNotice] = useState('')
  const [agentUploadTarget, setAgentUploadTarget] = useState('pharos-agent-linux-amd64')
  const [uploadingAgent, setUploadingAgent] = useState(false)
  const [selectedAgentTargets, setSelectedAgentTargets] = useState<string[]>([])
  const [syncingAgents, setSyncingAgents] = useState(false)
  const [syncAction, setSyncAction] = useState<'all' | 'selected' | 'outdated' | 'single' | null>(null)
  const [syncingTargetName, setSyncingTargetName] = useState<string | null>(null)
  const [syncProgress, setSyncProgress] = useState<AgentSyncProgressState | null>(null)
  const [deletingTargetName, setDeletingTargetName] = useState<string | null>(null)
  const controllerFileRef = useRef<HTMLInputElement | null>(null)
  const agentFileRef = useRef<HTMLInputElement | null>(null)
  const restoreFileRef = useRef<HTMLInputElement | null>(null)

  // Only re-sync form state when the saved settings content actually changes,
  // not on every parent re-render (which recreates the `settings` object and
  // would otherwise clobber unsaved edits like the default view mode toggle).
  const settingsKey = JSON.stringify(settings)
  const lastSyncedRef = useRef(settingsKey)
  useEffect(() => {
    if (lastSyncedRef.current === settingsKey) return
    lastSyncedRef.current = settingsKey
    setSiteName(settings.site_name)
    setSiteSubtitle(settings.site_subtitle ?? '')
    setPublicUrl(settings.public_url ?? '')
    setDefaultViewMode(settings.default_view_mode === 'table' ? 'table' : 'card')
    setPublicView(settings.public_view)
    setOfflineThreshold(String(settings.offline_threshold_sec ?? 45))
    setRetentionDays(String(settings.retention_days))
    const nextMirror = settings.github_mirror ?? ''
    setUpdateMirror(nextMirror)
    setCustomMirrorMode(normalizeMirrorCompare(nextMirror) !== '' && !isPresetMirror(nextMirror))
  }, [settingsKey, settings])

  useEffect(() => {
    setNewUsername(username ?? '')
  }, [username])

  const loadStats = useCallback(async () => {
    setLoadingStats(true)
    try {
      const [res, backups, nodesRes, updInfo] = await Promise.all([
        api.adminSystemStats(),
        api.adminListBackups().catch(() => null),
        api.adminListNodes().catch(() => ({ nodes: [] as AdminNode[] })),
        api.adminUpdateInfo().catch(() => null),
      ])
      setSysInfo(res)
      if (backups) setBackupsInfo(backups)
      if (updInfo) setUpdateInfo(updInfo)
      const list = nodesRes.nodes ?? []
      setExportNodes(list)
      setExportNodeId((prev) => (prev && list.some((n) => n.id === prev) ? prev : (list[0]?.id ?? '')))
    } catch {
      // Non-fatal
    } finally {
      setLoadingStats(false)
    }
  }, [])

  useEffect(() => {
    void loadStats()
  }, [loadStats])

  const generalDirty =
    (siteName.trim() || 'Pharos') !== (settings.site_name || 'Pharos') ||
    siteSubtitle.trim() !== (settings.site_subtitle ?? '').trim() ||
    publicUrl.trim() !== (settings.public_url ?? '').trim() ||
    defaultViewMode !== (settings.default_view_mode === 'table' ? 'table' : 'card') ||
    publicView !== settings.public_view ||
    String(Math.min(300, Math.max(10, Number(offlineThreshold) || 45))) !==
      String(settings.offline_threshold_sec ?? 45) ||
    String(Math.min(365, Math.max(1, Number(retentionDays) || 7))) !==
      String(settings.retention_days)

  const mirrorDirty =
    normalizeMirrorCompare(updateMirror) !== normalizeMirrorCompare(settings.github_mirror ?? '')

  function resetGeneralSettings() {
    setSiteName(settings.site_name)
    setSiteSubtitle(settings.site_subtitle ?? '')
    setPublicUrl(settings.public_url ?? '')
    setDefaultViewMode(settings.default_view_mode === 'table' ? 'table' : 'card')
    setPublicView(settings.public_view)
    setOfflineThreshold(String(settings.offline_threshold_sec ?? 45))
    setRetentionDays(String(settings.retention_days))
  }

  async function saveGeneralSettings() {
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
      toast.success(t('系统设置已保存并立即生效'))
    } catch (err) {
      const msg = err instanceof Error ? err.message : '保存设置失败'
      onError(msg)
      toast.danger(msg)
    } finally {
      setSavingSettings(false)
    }
  }

  function handleSaveSettings(e: FormEvent) {
    e.preventDefault()
    void saveGeneralSettings()
  }

  async function handleSaveMirror() {
    setSavingMirror(true)
    onError('')
    try {
      const updated = await api.adminUpdateSettings({
        github_mirror: updateMirror.trim(),
      })
      onSettingsUpdated(updated)
      const saved = updated.github_mirror ?? ''
      setUpdateMirror(saved)
      setCustomMirrorMode(normalizeMirrorCompare(saved) !== '' && !isPresetMirror(saved))
      toast.success(saved ? t('镜像前缀已保存') : t('已恢复 GitHub 直连'))
    } catch (err) {
      const msg = err instanceof Error ? err.message : t('保存镜像前缀失败')
      onError(msg)
      toast.danger(msg)
    } finally {
      setSavingMirror(false)
    }
  }

  async function handleUpdateAccount(e: FormEvent) {
    e.preventDefault()
    setAccountErr('')

    const trimmedUser = newUsername.trim()
    const usernameChanged = trimmedUser !== '' && trimmedUser !== (username ?? '')
    if (!currentPassword) {
      setAccountErr(t('请输入当前密码以验证身份'))
      return
    }
    if (!usernameChanged && !newPassword) {
      setAccountErr(t('请修改用户名或输入新密码'))
      return
    }
    if (newPassword && newPassword.length < 6) {
      setAccountErr(t('新密码至少需要 6 位'))
      return
    }
    if (newPassword && newPassword !== confirmPassword) {
      setAccountErr(t('两次输入的新密码不一致'))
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
          ? tf('账号已更新，并已注销其他 {0} 个登录会话', res.revoked_sessions)
          : t('管理员凭证已更新'),
      )
      void loadStats()
    } catch (err) {
      setAccountErr(err instanceof Error ? err.message : t('更新账号失败'))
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
          ? tf('已注销其他 {0} 台设备的会话', res.revoked_sessions)
          : t('当前仅此设备在线'),
      )
      void loadStats()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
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

  async function handleCreateBackup() {
    setCreatingBackup(true)
    try {
      const info = await api.adminCreateBackup()
      toast.success(tf('备份已创建：{0}', info.name))
      void loadStats()
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
    } finally {
      setCreatingBackup(false)
    }
  }

  async function handleRestore() {
    if (!restoreFile) return
    setRestoring(true)
    try {
      await api.adminRestoreBackup(restoreFile)
      setConfirmRestore(false)
      toast.success(t('恢复成功，Agent 将重新连接，页面即将刷新'))
      window.setTimeout(() => window.location.reload(), 1500)
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('操作失败'))
      setConfirmRestore(false)
    } finally {
      setRestoring(false)
    }
  }

  function waitForRestartAndReload(targetVersion: string) {
    setRestartingNotice(
      tf('主控已切换至 v{0} 并正在平滑重启，服务恢复后将自动刷新页面...', targetVersion),
    )
    let attempts = 0
    const poll = async () => {
      attempts += 1
      try {
        const res = await fetch('/api/health', { cache: 'no-store' })
        if (res.ok) {
          const data = (await res.json().catch(() => null)) as { version?: string } | null
          if (!data || data.version === targetVersion || attempts >= 4) {
            window.location.reload()
            return
          }
        }
      } catch {
        // Expected while server is restarting
      }
      if (attempts < 25) {
        window.setTimeout(() => void poll(), 1500)
      } else {
        window.location.reload()
      }
    }
    window.setTimeout(() => void poll(), 2000)
  }

  async function handleCheckUpdate() {
    setCheckingUpdate(true)
    try {
      const res = await api.adminUpdateCheck()
      setCheckResult(res)
      if (res.has_update) {
        toast.success(tf('发现新版本 v{0}', res.latest_version))
      } else {
        toast.info(tf('当前已是最新版本 v{0}', res.current_version))
      }
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('检查更新失败'))
    } finally {
      setCheckingUpdate(false)
    }
  }

  async function handleGitHubUpdate() {
    setConfirmGitHubUpdate(false)
    setUpdatingController(true)
    setControllerUpdateMode('github')
    setControllerUpdateProgress({
      stage: 'checksums',
      name: '',
      downloaded: 0,
      totalBytes: 0,
      percent: 0,
    })
    try {
      const res = await api.adminUpdateFromGitHubStream(
        {
          mirror: updateMirror.trim(),
          sync_agents: syncAgentsOnUpdate,
          force: true,
        },
        (ev) => {
          if (ev.type === 'stage' && ev.stage) {
            setControllerUpdateProgress((prev) => ({
              stage: ev.stage!,
              name: ev.name ?? prev?.name ?? '',
              index: ev.index ?? prev?.index,
              total: ev.total ?? prev?.total,
              downloaded: ev.downloaded ?? prev?.downloaded ?? 0,
              totalBytes: ev.total_bytes ?? prev?.totalBytes ?? 0,
              percent: ev.percent ?? (ev.stage === 'checksums' ? 5 : 100),
            }))
          } else if (ev.type === 'progress' && ev.stage) {
            setControllerUpdateProgress({
              stage: ev.stage,
              name: ev.name ?? '',
              index: ev.index,
              total: ev.total,
              downloaded: ev.downloaded ?? 0,
              totalBytes: ev.total_bytes ?? 0,
              percent: ev.percent ?? 0,
            })
          }
        },
      )
      toast.success(tf('主控已更新至 v{0}，正在重启...', res.to_version))
      waitForRestartAndReload(res.to_version)
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('在线更新失败'))
    } finally {
      setUpdatingController(false)
      setControllerUpdateMode(null)
      setControllerUpdateProgress(null)
    }
  }

  async function handleUploadControllerUpdate() {
    if (!controllerFile) return
    const file = controllerFile
    setConfirmUploadUpdate(false)
    setUpdatingController(true)
    setControllerUpdateMode('upload')
    setControllerUploadProgress({
      fileName: file.name,
      loaded: 0,
      total: file.size,
      percent: 0,
      stage: 'uploading',
    })
    try {
      const res = await api.adminUpdateUpload(file, (info) => {
        setControllerUploadProgress({
          fileName: file.name,
          loaded: info.loaded,
          total: info.total || file.size,
          percent: info.percent,
          stage: info.stage,
        })
      })
      setControllerFile(null)
      toast.success(tf('主控已更新至 v{0}，正在重启...', res.to_version))
      waitForRestartAndReload(res.to_version)
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('上传更新失败'))
      setControllerFile(null)
    } finally {
      setUpdatingController(false)
      setControllerUpdateMode(null)
      setControllerUploadProgress(null)
    }
  }

  const agentCatalog: { name: string; label: string }[] = [
    { name: 'pharos-agent-linux-amd64', label: 'Linux · amd64' },
    { name: 'pharos-agent-linux-arm64', label: 'Linux · arm64' },
    { name: 'pharos-agent-darwin-amd64', label: 'macOS · Intel (amd64)' },
    { name: 'pharos-agent-darwin-arm64', label: 'macOS · Apple Silicon (arm64)' },
    { name: 'pharos-agent-windows-amd64.exe', label: 'Windows · amd64' },
  ]
  const allowedAgentTargets = agentCatalog.map((c) => c.name)

  function isSemverNewer(candidate: string, current: string): boolean {
    const parse = (v: string) =>
      v
        .trim()
        .replace(/^v/, '')
        .split(/[-+]/)[0]
        .split('.')
        .slice(0, 3)
        .map((n) => Number.parseInt(n, 10) || 0)
    const a = parse(candidate)
    const b = parse(current)
    for (let i = 0; i < 3; i++) {
      if ((a[i] ?? 0) !== (b[i] ?? 0)) return (a[i] ?? 0) > (b[i] ?? 0)
    }
    return false
  }

  function toggleAgentSelection(name: string) {
    setSelectedAgentTargets((prev) =>
      prev.includes(name) ? prev.filter((x) => x !== name) : [...prev, name],
    )
  }

  async function handleSyncAgents(
    action: 'all' | 'selected' | 'outdated' | 'single',
    targets?: string[],
    singleLabel?: string,
  ) {
    const plannedTargets = targets && targets.length > 0 ? targets : allowedAgentTargets
    setSyncingAgents(true)
    setSyncAction(action)
    setSyncingTargetName(singleLabel ?? null)
    setSyncProgress({
      stage: 'checksums',
      total: plannedTargets.length,
      completed: 0,
      currentName: plannedTargets.length === 1 ? plannedTargets[0] : undefined,
      currentIndex: plannedTargets.length === 1 ? 1 : 0,
      downloaded: 0,
      totalBytes: 0,
      filePercent: 0,
      targets: plannedTargets,
      doneMap: {},
    })
    try {
      const res = await api.adminSyncAgentsStream(
        {
          targets: targets && targets.length > 0 ? targets : undefined,
          mirror: updateMirror.trim(),
        },
        (ev) => {
          if (ev.hosted_agents) {
            setUpdateInfo((prev) => (prev ? { ...prev, hosted_agents: ev.hosted_agents! } : prev))
          }
          setSyncProgress((prev) => {
            const base: AgentSyncProgressState = prev ?? {
              stage: 'checksums',
              total: ev.total ?? plannedTargets.length,
              completed: 0,
              currentIndex: 0,
              downloaded: 0,
              totalBytes: 0,
              filePercent: 0,
              targets: ev.targets ?? plannedTargets,
              doneMap: {},
            }
            switch (ev.type) {
              case 'start':
                return {
                  ...base,
                  total: ev.total ?? base.total,
                  targets: ev.targets ?? base.targets,
                }
              case 'checksums':
                return {
                  ...base,
                  stage: 'checksums',
                }
              case 'file_start':
                return {
                  ...base,
                  stage: 'downloading',
                  currentName: ev.name,
                  currentIndex: ev.index ?? base.currentIndex + 1,
                  total: ev.total ?? base.total,
                  downloaded: 0,
                  totalBytes: 0,
                  filePercent: 0,
                }
              case 'file_progress':
                return {
                  ...base,
                  stage: 'downloading',
                  currentName: ev.name ?? base.currentName,
                  currentIndex: ev.index ?? base.currentIndex,
                  total: ev.total ?? base.total,
                  downloaded: ev.downloaded ?? base.downloaded,
                  totalBytes: ev.total_bytes ?? base.totalBytes,
                  filePercent: ev.percent ?? base.filePercent,
                }
              case 'file_verifying':
                return {
                  ...base,
                  stage: 'verifying',
                  currentName: ev.name ?? base.currentName,
                  currentIndex: ev.index ?? base.currentIndex,
                  filePercent: 100,
                }
              case 'file_done': {
                const nextDone = { ...base.doneMap }
                if (ev.name) {
                  nextDone[ev.name] = { ok: Boolean(ev.ok), error: ev.error }
                }
                return {
                  ...base,
                  completed: Object.keys(nextDone).length,
                  filePercent: 0,
                  downloaded: 0,
                  totalBytes: 0,
                  doneMap: nextDone,
                }
              }
              default:
                return base
            }
          })
        },
      )
      setUpdateInfo((prev) => (prev ? { ...prev, hosted_agents: res.hosted_agents } : prev))
      const skippedCount = res.skipped?.length ?? 0
      if (res.failed && res.failed.length > 0) {
        toast.warning(
          tf('已拉取 {0} 个，失败 {1} 个（{2}）', res.synced.length, res.failed.length, res.failed[0].name),
        )
      } else if (res.synced.length === 0 && skippedCount > 0) {
        toast.info(tf('全部 {0} 个文件已是最新，无需重复下载', skippedCount))
      } else if (skippedCount > 0) {
        toast.success(tf('已拉取 {0} 个，跳过 {1} 个已是最新', res.synced.length, skippedCount))
      } else {
        toast.success(tf('已拉取 {0} 个子节点二进制并完成校验', res.synced.length))
      }
      if (targets && targets.length > 0) {
        const doneNames = new Set([...res.synced, ...(res.skipped ?? [])])
        setSelectedAgentTargets((prev) => prev.filter((x) => !doneNames.has(x)))
      } else {
        setSelectedAgentTargets([])
      }
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('拉取子节点二进制失败'))
    } finally {
      setSyncingAgents(false)
      setSyncAction(null)
      setSyncingTargetName(null)
      setSyncProgress(null)
    }
  }

  async function handleDeleteAgentBinary(name: string) {
    setDeletingTargetName(name)
    try {
      const res = await api.adminDeleteAgentBinary(name)
      setUpdateInfo((prev) => (prev ? { ...prev, hosted_agents: res.hosted_agents } : prev))
      toast.success(tf('已移除托管文件 {0}', name))
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('删除托管文件失败'))
    } finally {
      setDeletingTargetName(null)
    }
  }

  async function handleUploadAgentBinary(file: File) {
    const matchedTarget = allowedAgentTargets.includes(file.name) ? file.name : agentUploadTarget
    if (matchedTarget !== agentUploadTarget) {
      setAgentUploadTarget(matchedTarget)
    }
    setUploadingAgent(true)
    try {
      const res = await api.adminUploadAgentBinary(file, matchedTarget)
      setUpdateInfo((prev) => (prev ? { ...prev, hosted_agents: res.hosted_agents } : prev))
      toast.success(
        res.version
          ? tf('已上传托管 {0} v{1}（{2}）', res.name, res.version, formatBytes(res.size_bytes))
          : tf('已上传托管 {0}（{1}）', res.name, formatBytes(res.size_bytes)),
      )
    } catch (err) {
      toast.danger(err instanceof Error ? err.message : t('上传 Agent 二进制失败'))
    } finally {
      setUploadingAgent(false)
    }
  }

  const hostedAgentMap = new Map<string, HostedAgentInfo>(
    (updateInfo?.hosted_agents ?? []).map((ag) => [ag.name, ag]),
  )
  const targetAgentVer = (
    checkResult?.latest_agent_version ||
    updateInfo?.agent_version ||
    updateInfo?.current_version ||
    ''
  ).replace(/^v/, '')
  const outdatedAgentTargets = agentCatalog
    .filter((item) => {
      const ag = hostedAgentMap.get(item.name)
      if (!ag) return false
      const agVer = (ag.version ?? '').replace(/^v/, '')
      return Boolean(agVer && targetAgentVer && isSemverNewer(targetAgentVer, agVer))
    })
    .map((item) => item.name)

  const expectedControllerAsset = updateInfo
    ? `pharos-${updateInfo.os}-${updateInfo.arch}`
    : 'pharos-linux-amd64'

  const resolvedOrigin = resolveEndpoint(publicUrl).origin

  const generalContent = (
    <form onSubmit={handleSaveSettings} className="flex flex-col gap-5 pt-4">
      <div className="flex flex-col gap-2">
        <div className="px-1 text-xs ph-text-3">{t('站点与访问地址')}</div>
        <Group>
          <Row
            label={t('站点名称')}
            description={t('显示在浏览器标题与导航栏左上角')}
            controlWidth={280}
            stack="auto"
          >
            <Input size="sm" value={siteName} onChange={setSiteName} placeholder="Pharos" />
          </Row>

          <Row
            label={t('首页副标题 / 公告')}
            description={t('可选，显示在监控首页顶部的简洁横幅中，留空隐藏')}
            controlWidth={360}
            stack="auto"
          >
            <Input
              size="sm"
              maxLength={200}
              value={siteSubtitle}
              onChange={setSiteSubtitle}
              placeholder={t('例如：个人 VPS 探针监控 · 实时同步')}
              clearable
            />
          </Row>

          <Row
            label={t('外部访问地址（域名 / IP）')}
            description={
              <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
                <span>
                  {t('生效基准')} <Code>{resolvedOrigin}</Code>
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
                {t('当前地址')}
              </Button>
            </div>
          </Row>

          <Row
            label={t('访客默认首页视图')}
            description={t('新访客首次打开监控页时默认采用的布局')}
            stack="auto"
          >
            <Segmented
              size="sm"
              value={defaultViewMode}
              onChange={(v) => setDefaultViewMode(v)}
              options={[
                { value: 'card', label: t('卡片'), icon: <LayoutGrid className="w-3.5 h-3.5" /> },
                { value: 'table', label: t('表格'), icon: <List className="w-3.5 h-3.5" /> },
              ]}
            />
          </Row>
        </Group>
      </div>

      <div className="flex flex-col gap-2">
        <div className="px-1 text-xs ph-text-3">{t('监控与数据策略')}</div>
        <Group>
          <Row
            label={t('公开只读访问')}
            description={t('关闭后，访问监控总览与节点详情均需先登录管理员账号')}
          >
            <Switch
              size="sm"
              checked={publicView}
              onChange={setPublicView}
              aria-label={t('公开只读访问')}
            />
          </Row>

          <Row
            label={t('节点离线判定超时')}
            description={t('超过该时长未收到心跳则判定离线（10–300 秒，无需重启）')}
            controlWidth={140}
          >
            <Input
              size="sm"
              type="number"
              min={10}
              max={300}
              value={offlineThreshold}
              onChange={setOfflineThreshold}
              suffix={<span className="text-xs ph-text-3">{t('秒')}</span>}
            />
          </Row>

          <Row
            label={t('历史数据保留期')}
            description={t('超出保留期的时序指标与拨测采样会自动清理（1–365 天）')}
            controlWidth={140}
          >
            <Input
              size="sm"
              type="number"
              min={1}
              max={365}
              value={retentionDays}
              onChange={setRetentionDays}
              suffix={<span className="text-xs ph-text-3">{t('天')}</span>}
            />
          </Row>
        </Group>
      </div>

      <div className="flex items-center justify-end gap-2 pt-1">
        {generalDirty && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={savingSettings}
            onClick={resetGeneralSettings}
          >
            {t('重置')}
          </Button>
        )}
        <Button type="submit" variant="primary" size="sm" loading={savingSettings}>
          <Save className="w-3.5 h-3.5" />
          {t('保存系统设置')}
        </Button>
      </div>
    </form>
  )

  const securityContent = (
    <div className="flex flex-col gap-5 pt-4">
      <div className="flex flex-col gap-2">
        <div className="px-1 text-xs ph-text-3">{t('当前会话')}</div>
        <Group>
          <Row
            leading={<Avatar name={username || 'admin'} size="md" />}
            label={
              <span className="inline-flex items-center gap-2">
                <span>{username || 'admin'}</span>
                <Badge tone="neutral">{t('系统管理员')}</Badge>
              </span>
            }
            description={tf('当前有效登录会话：{0} 个', sysInfo ? sysInfo.stats.active_sessions : '-')}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              loading={revoking}
              onClick={() => void handleRevokeOthers()}
            >
              <LogOut className="w-3.5 h-3.5" />
              {t('注销其他设备')}
            </Button>
          </Row>
        </Group>
      </div>

      <form onSubmit={handleUpdateAccount} className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <div className="px-1 text-xs ph-text-3">{t('修改登录凭证')}</div>
          <Group>
            <Row label={t('管理员用户名')} controlWidth={280} stack="auto">
              <Input
                size="sm"
                value={newUsername}
                onChange={setNewUsername}
                autoComplete="username"
              />
            </Row>

            <Row
              label={t('当前密码')}
              description={t('修改用户名或密码时必填，用于验证身份')}
              controlWidth={280}
              stack="auto"
            >
              <Input
                size="sm"
                type="password"
                value={currentPassword}
                onChange={setCurrentPassword}
                autoComplete="current-password"
                placeholder={t('输入当前密码')}
              />
            </Row>

            <Row
              label={t('新密码')}
              description={t('留空则不修改密码；修改密码会自动注销其他设备')}
              controlWidth={280}
              stack="auto"
            >
              <Input
                size="sm"
                type="password"
                value={newPassword}
                onChange={setNewPassword}
                autoComplete="new-password"
                placeholder={t('至少 6 位')}
              />
            </Row>

            <Row label={t('确认新密码')} controlWidth={280} stack="auto">
              <Input
                size="sm"
                type="password"
                value={confirmPassword}
                onChange={setConfirmPassword}
                autoComplete="new-password"
                placeholder={t('再次输入新密码')}
              />
            </Row>
          </Group>
        </div>

        {accountErr && <Alert tone="danger">{accountErr}</Alert>}

        <div className="flex justify-end">
          <Button type="submit" variant="primary" size="sm" loading={savingAccount}>
            {t('更新凭证')}
          </Button>
        </div>
      </form>
    </div>
  )

  const storageContent = (
    <div className="flex flex-col gap-5 pt-4">
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-2.5 sm:gap-3.5">
        <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
          <div className="text-[11px] ph-text-3 truncate">{t('SQLite 体积')}</div>
          <div className="text-base sm:text-lg font-medium ph-text mt-1 tabular whitespace-nowrap">
            {sysInfo ? formatBytes(sysInfo.stats.db_size_bytes) : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5">WAL</div>
        </div>
        <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
          <div className="text-[11px] ph-text-3 truncate">{t('指标采样记录')}</div>
          <div className="text-base sm:text-lg font-medium ph-text mt-1 tabular whitespace-nowrap">
            {sysInfo ? sysInfo.stats.metric_count.toLocaleString() : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5 truncate">
            {sysInfo ? `${sysInfo.stats.node_count} ${t('节点')}` : '—'}
          </div>
        </div>
        <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
          <div className="text-[11px] ph-text-3 truncate">{t('网络拨测记录')}</div>
          <div className="text-base sm:text-lg font-medium ph-text mt-1 tabular whitespace-nowrap">
            {sysInfo ? sysInfo.stats.probe_result_count.toLocaleString() : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5 truncate">
            {sysInfo ? `${sysInfo.stats.probe_target_count} ${t('拨测')}` : '—'}
          </div>
        </div>
        <div className="ph-card p-3.5 sm:px-4 sm:py-3.5 min-w-0">
          <div className="flex items-center justify-between gap-1">
            <span className="text-[11px] ph-text-3 truncate">{t('主控运行时长')}</span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              iconOnly
              onClick={() => void loadStats()}
              aria-label={t('刷新')}
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loadingStats ? 'animate-spin' : ''}`} />
            </Button>
          </div>
          <div className="text-base sm:text-lg font-medium ph-text mt-1 tabular whitespace-nowrap">
            {sysInfo ? formatUptime(sysInfo.uptime_sec) : '—'}
          </div>
          <div className="text-[11px] ph-text-3 mt-0.5 truncate">
            {sysInfo ? `v${sysInfo.version} (${sysInfo.commit.slice(0, 7)})` : '—'}
          </div>
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <div className="px-1 text-xs ph-text-3">{t('主控在线更新')}</div>
        {restartingNotice && <Alert tone="info">{restartingNotice}</Alert>}
        {updateInfo && !updateInfo.can_self_update && updateInfo.reason && (
          <Alert tone="warning">{updateInfo.reason}</Alert>
        )}
        <Group>
          <Row
            label={t('当前版本与检查')}
            description={
              <div className="flex flex-wrap items-center gap-2 mt-0.5">
                <span className="tabular">
                  {t('主控')} v{updateInfo?.current_version ?? sysInfo?.version ?? '—'}
                  {updateInfo?.agent_version ? ` · Agent v${updateInfo.agent_version}` : ''}
                  {updateInfo ? ` · ${updateInfo.os}/${updateInfo.arch}` : ''}
                </span>
                {checkResult &&
                  (checkResult.has_update ? (
                    <Badge tone="warning" variant="soft">
                      {tf('发现新版本 v{0}', checkResult.latest_version)}
                    </Badge>
                  ) : (
                    <Badge tone="success" variant="soft">
                      {t('已是最新')}
                    </Badge>
                  ))}
                {checkResult?.release_url && (
                  <a
                    href={checkResult.release_url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-[11px] text-[var(--ok-accent)] hover:underline"
                  >
                    Release
                    <ExternalLink className="w-3 h-3" />
                  </a>
                )}
              </div>
            }
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              loading={checkingUpdate}
              onClick={() => void handleCheckUpdate()}
            >
              <RefreshCw className="w-3.5 h-3.5" />
              {t('检查新版本')}
            </Button>
          </Row>

          <Row
            label={t('GitHub 加速镜像')}
            description={t('国内服务器可选择加速镜像，主控更新与托管 Agent 拉取共用此配置')}
            controlWidth={380}
            stack="auto"
          >
            <div className="space-y-2 w-full">
              <div className="flex items-center justify-end gap-2 w-full">
                <div className="flex-1 min-w-0">
                  <Select
                    size="sm"
                    block
                    value={
                      customMirrorMode
                        ? MIRROR_CUSTOM_VALUE
                        : normalizeMirrorCompare(updateMirror) === ''
                          ? MIRROR_DIRECT_VALUE
                          : isPresetMirror(updateMirror)
                            ? normalizeMirrorCompare(updateMirror)
                            : MIRROR_CUSTOM_VALUE
                    }
                    onChange={(v) => {
                      const val = String(v)
                      if (val === MIRROR_DIRECT_VALUE) {
                        setCustomMirrorMode(false)
                        setUpdateMirror('')
                      } else if (val === MIRROR_CUSTOM_VALUE) {
                        setCustomMirrorMode(true)
                      } else {
                        setCustomMirrorMode(false)
                        setUpdateMirror(val)
                      }
                    }}
                    aria-label={t('GitHub 镜像前缀')}
                    options={[
                      { value: MIRROR_DIRECT_VALUE, label: t('直连 GitHub（不使用镜像）') },
                      ...GITHUB_MIRROR_PRESETS.map((p) => ({
                        value: p.value,
                        label: p.label,
                      })),
                      { value: MIRROR_CUSTOM_VALUE, label: t('自定义镜像前缀...') },
                    ]}
                  />
                </div>
                <Button
                  type="button"
                  variant={mirrorDirty ? 'primary' : 'outline'}
                  size="sm"
                  className="shrink-0 whitespace-nowrap"
                  loading={savingMirror}
                  onClick={() => void handleSaveMirror()}
                >
                  <Save className="w-3.5 h-3.5" />
                  {t('保存')}
                </Button>
              </div>
              {customMirrorMode && (
                <Input
                  size="sm"
                  value={updateMirror}
                  onChange={setUpdateMirror}
                  placeholder={t('输入自定义 https:// 镜像前缀，如 https://gh-proxy.org/')}
                  clearable
                />
              )}
            </div>
          </Row>

          <Row
            label={t('从 GitHub 在线更新')}
            description={
              <div className="space-y-2">
                <div>{t('下载最新 Release 并严格校验 SHA-256 与二进制自检，完成后自动平滑重启')}</div>
                {controllerUpdateProgress && (
                  <div className="space-y-1 pt-0.5 max-w-md">
                    <div className="flex items-center justify-between gap-2 text-[11px] ph-text-2 tabular">
                      <span className="truncate">
                        {controllerUpdateProgress.stage === 'checksums'
                          ? t('正在获取校验清单 checksums.txt...')
                          : controllerUpdateProgress.stage === 'verifying'
                            ? t('正在校验 SHA-256 与主控二进制...')
                            : controllerUpdateProgress.stage === 'applying'
                              ? t('正在原子替换二进制并准备重启...')
                              : controllerUpdateProgress.stage === 'syncing_agent'
                                ? controllerUpdateProgress.totalBytes > 0
                                  ? tf(
                                      '正在同步托管 Agent ({0}/{1}) {2} · {3} / {4}',
                                      controllerUpdateProgress.index ?? 1,
                                      controllerUpdateProgress.total ?? 1,
                                      controllerUpdateProgress.name,
                                      formatBytes(controllerUpdateProgress.downloaded),
                                      formatBytes(controllerUpdateProgress.totalBytes),
                                    )
                                  : tf(
                                      '正在同步托管 Agent ({0}/{1}) {2}...',
                                      controllerUpdateProgress.index ?? 1,
                                      controllerUpdateProgress.total ?? 1,
                                      controllerUpdateProgress.name,
                                    )
                                : controllerUpdateProgress.totalBytes > 0
                                  ? tf(
                                      '正在下载 {0} · {1} / {2}',
                                      controllerUpdateProgress.name,
                                      formatBytes(controllerUpdateProgress.downloaded),
                                      formatBytes(controllerUpdateProgress.totalBytes),
                                    )
                                  : controllerUpdateProgress.downloaded > 0
                                    ? tf(
                                        '正在下载 {0} · {1}',
                                        controllerUpdateProgress.name,
                                        formatBytes(controllerUpdateProgress.downloaded),
                                      )
                                    : tf('正在连接下载 {0}...', controllerUpdateProgress.name)}
                      </span>
                      <span className="shrink-0 font-medium">
                        {controllerUpdateProgress.stage === 'checksums'
                          ? ''
                          : `${controllerUpdateProgress.percent}%`}
                      </span>
                    </div>
                    <Progress
                      size="sm"
                      value={
                        controllerUpdateProgress.stage === 'checksums'
                          ? 10
                          : controllerUpdateProgress.stage === 'verifying' ||
                              controllerUpdateProgress.stage === 'applying'
                            ? 100
                            : controllerUpdateProgress.totalBytes > 0
                              ? controllerUpdateProgress.percent
                              : 15
                      }
                      tone="accent"
                      noDoneState
                      label={t('主控更新进度')}
                    />
                  </div>
                )}
              </div>
            }
            controlWidth={380}
            stack="auto"
          >
            <div className="flex flex-wrap sm:flex-nowrap items-center justify-end gap-3 w-full">
              <label className="inline-flex items-center gap-2 text-xs ph-text-2 whitespace-nowrap cursor-pointer">
                <Switch
                  size="sm"
                  checked={syncAgentsOnUpdate}
                  onChange={setSyncAgentsOnUpdate}
                  disabled={updatingController}
                  aria-label={t('同步已托管 Agent 到主控')}
                />
                <span>{t('同步已托管 Agent')}</span>
              </label>
              <Button
                type="button"
                variant="primary"
                size="sm"
                className="shrink-0 whitespace-nowrap"
                disabled={!updateInfo?.can_self_update || updatingController}
                loading={updatingController && controllerUpdateMode === 'github'}
                onClick={() => setConfirmGitHubUpdate(true)}
              >
                <ArrowUpCircle className="w-3.5 h-3.5" />
                {t('在线拉取更新')}
              </Button>
            </div>
          </Row>

          <Row
            label={t('上传二进制热更新')}
            description={
              <div className="space-y-2">
                <div>
                  {tf(
                    '适合国内主控无法直连 GitHub 的场景：直接上传 {0}，校验通过后原子替换并平滑重启（旧文件备份为 .prev）',
                    expectedControllerAsset,
                  )}
                </div>
                {controllerUploadProgress && (
                  <div className="space-y-1 pt-0.5 max-w-md">
                    <div className="flex items-center justify-between gap-2 text-[11px] ph-text-2 tabular">
                      <span className="truncate">
                        {controllerUploadProgress.stage === 'verifying'
                          ? t('上传完成，正在校验并原子替换重启...')
                          : tf(
                              '正在上传 {0} · {1} / {2}',
                              controllerUploadProgress.fileName,
                              formatBytes(controllerUploadProgress.loaded),
                              formatBytes(controllerUploadProgress.total),
                            )}
                      </span>
                      <span className="shrink-0 font-medium">{controllerUploadProgress.percent}%</span>
                    </div>
                    <Progress
                      size="sm"
                      value={controllerUploadProgress.percent}
                      tone="accent"
                      noDoneState
                      label={t('上传更新进度')}
                    />
                  </div>
                )}
              </div>
            }
          >
            <input
              ref={controllerFileRef}
              type="file"
              className="hidden"
              disabled={!updateInfo?.can_self_update || updatingController}
              onChange={(e) => {
                const f = e.target.files?.[0] ?? null
                if (f) {
                  setControllerFile(f)
                  setConfirmUploadUpdate(true)
                }
                e.target.value = ''
              }}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="whitespace-nowrap"
              loading={updatingController && controllerUpdateMode === 'upload'}
              disabled={!updateInfo?.can_self_update || updatingController}
              onClick={() => controllerFileRef.current?.click()}
            >
              <Upload className="w-3.5 h-3.5" />
              {t('选择主控二进制')}
            </Button>
          </Row>
        </Group>
      </div>

      <div className="flex flex-col gap-2">
        <div className="px-1 flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs ph-text-3">{t('托管 Agent 二进制')}</span>
            <Badge tone="neutral" variant="soft">
              {tf('已托管 {0} / {1}', updateInfo?.hosted_agents.length ?? 0, agentCatalog.length)}
            </Badge>
            {outdatedAgentTargets.length > 0 && (
              <Badge tone="warning" variant="soft">
                {tf('{0} 项可更新', outdatedAgentTargets.length)}
              </Badge>
            )}
          </div>
          <div className="flex items-center gap-2.5 text-[11px]">
            <button
              type="button"
              onClick={() => setSelectedAgentTargets(allowedAgentTargets)}
              className="text-[var(--ok-accent-deep)] hover:underline cursor-pointer"
            >
              {t('全选')}
            </button>
            <button
              type="button"
              onClick={() =>
                setSelectedAgentTargets(['pharos-agent-linux-amd64', 'pharos-agent-linux-arm64'])
              }
              className="ph-text-3 hover:ph-text cursor-pointer"
            >
              {t('仅选 Linux')}
            </button>
            {selectedAgentTargets.length > 0 && (
              <button
                type="button"
                onClick={() => setSelectedAgentTargets([])}
                className="ph-text-3 hover:ph-text cursor-pointer"
              >
                {t('清空')}
              </button>
            )}
          </div>
        </div>
        <input
          ref={agentFileRef}
          type="file"
          className="hidden"
          disabled={uploadingAgent}
          onChange={(e) => {
            const f = e.target.files?.[0] ?? null
            if (f) void handleUploadAgentBinary(f)
            e.target.value = ''
          }}
        />
        <Group>
          <Row
            label={t('在线拉取子节点文件')}
            description={
              <div className="space-y-2">
                <div>
                  {targetAgentVer
                    ? tf(
                        '从 GitHub Releases 校验 SHA-256 拉取到 pharos-data/agents/（目标版本 v{0}，自动复用上方镜像前缀）',
                        targetAgentVer,
                      )
                    : t('从 GitHub Releases 校验 SHA-256 拉取到 pharos-data/agents/（自动复用上方镜像前缀）')}
                </div>
                {syncProgress && syncProgress.total > 1 && (() => {
                  const overallPct =
                    syncProgress.stage === 'checksums'
                      ? 2
                      : Math.min(
                          99,
                          Math.round(
                            ((syncProgress.completed + syncProgress.filePercent / 100) /
                              Math.max(1, syncProgress.total)) *
                              100,
                          ),
                        )
                  return (
                    <div className="space-y-1 pt-0.5 max-w-md">
                      <div className="flex items-center justify-between gap-2 text-[11px] ph-text-2 tabular">
                        <span className="truncate">
                          {syncProgress.stage === 'checksums'
                            ? t('正在获取校验清单 checksums.txt...')
                            : syncProgress.stage === 'verifying'
                              ? tf(
                                  '总进度 ({0}/{1}) · 校验 {2}...',
                                  syncProgress.currentIndex,
                                  syncProgress.total,
                                  syncProgress.currentName ?? '',
                                )
                              : tf(
                                  '总进度 ({0}/{1}) · {2}',
                                  syncProgress.currentIndex,
                                  syncProgress.total,
                                  syncProgress.currentName ?? '',
                                )}
                        </span>
                        <span className="shrink-0 font-medium">{overallPct}%</span>
                      </div>
                      <Progress
                        size="sm"
                        value={overallPct}
                        tone="accent"
                        noDoneState
                        label={t('拉取进度')}
                      />
                    </div>
                  )
                })()}
              </div>
            }
            controlWidth={460}
            stack="auto"
          >
            <div className="flex flex-wrap sm:flex-nowrap items-center justify-end gap-2">
              {selectedAgentTargets.length > 0 && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="whitespace-nowrap"
                  loading={syncingAgents && syncAction === 'selected'}
                  disabled={syncingAgents}
                  onClick={() => void handleSyncAgents('selected', selectedAgentTargets)}
                >
                  <CloudDownload className="w-3.5 h-3.5" />
                  {tf('拉取所选 ({0})', selectedAgentTargets.length)}
                </Button>
              )}
              {outdatedAgentTargets.length > 0 && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="whitespace-nowrap"
                  loading={syncingAgents && syncAction === 'outdated'}
                  disabled={syncingAgents}
                  onClick={() => void handleSyncAgents('outdated', outdatedAgentTargets)}
                >
                  <ArrowUpCircle className="w-3.5 h-3.5" />
                  {tf('更新可更新项 ({0})', outdatedAgentTargets.length)}
                </Button>
              )}
              <Button
                type="button"
                variant="primary"
                size="sm"
                className="whitespace-nowrap"
                loading={syncingAgents && syncAction === 'all'}
                disabled={syncingAgents}
                onClick={() => void handleSyncAgents('all')}
              >
                <CloudDownload className="w-3.5 h-3.5" />
                {t('拉取全部')}
              </Button>
            </div>
          </Row>

          {agentCatalog.map((item) => {
            const ag = hostedAgentMap.get(item.name)
            const agVer = (ag?.version ?? '').replace(/^v/, '')
            const hasUpdate = Boolean(
              ag && agVer && targetAgentVer && isSemverNewer(targetAgentVer, agVer),
            )
            const checked = selectedAgentTargets.includes(item.name)
            const isRowActiveSync = Boolean(
              syncProgress && syncProgress.currentName === item.name && !syncProgress.doneMap[item.name],
            )
            const isRowQueuedSync = Boolean(
              syncProgress &&
                syncProgress.targets.includes(item.name) &&
                syncProgress.currentName !== item.name &&
                !syncProgress.doneMap[item.name],
            )
            const rowSyncing =
              syncingAgents && syncAction === 'single' && syncingTargetName === item.name
            const rowDeleting = deletingTargetName === item.name

            return (
              <Row
                key={item.name}
                stack="auto"
                controlWidth={280}
                label={
                  <div className="flex items-center gap-2.5 min-w-0">
                    <button
                      type="button"
                      onClick={() => toggleAgentSelection(item.name)}
                      aria-pressed={checked}
                      aria-label={item.name}
                      className={`w-4 h-4 rounded-[4px] border flex items-center justify-center shrink-0 transition-colors cursor-pointer ${
                        checked
                          ? 'bg-[var(--ok-accent)] border-[var(--ok-accent)] text-[var(--ok-on-accent)]'
                          : 'border-[var(--ok-line-2)] hover:border-[var(--ok-accent)]'
                      }`}
                    >
                      {checked && <Check className="w-3 h-3 stroke-[2.5]" />}
                    </button>
                    <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                      <span className="text-xs font-medium ph-text">{item.label}</span>
                      <span className="text-[11px] ph-text-3 font-mono truncate">{item.name}</span>
                      {!ag ? (
                        <Badge tone="neutral" variant="soft">
                          {t('未托管')}
                        </Badge>
                      ) : !agVer ? (
                        <Badge tone="neutral" variant="soft">
                          {t('版本未知')}
                        </Badge>
                      ) : hasUpdate ? (
                        <Badge tone="warning" variant="soft">
                          {tf('v{0} → 可更新 v{1}', agVer, targetAgentVer)}
                        </Badge>
                      ) : (
                        <Badge tone="success" variant="soft">
                          {tf('v{0} · 最新', agVer)}
                        </Badge>
                      )}
                    </div>
                  </div>
                }
                description={
                  isRowActiveSync && syncProgress ? (
                    <div className="pl-6.5 space-y-1 max-w-md pt-0.5">
                      <div className="flex items-center justify-between gap-2 text-[11px] ph-text-2 tabular">
                        <span>
                          {syncProgress.stage === 'verifying'
                            ? t('校验 SHA-256 与平台签名中...')
                            : syncProgress.totalBytes > 0
                              ? `${formatBytes(syncProgress.downloaded)} / ${formatBytes(syncProgress.totalBytes)}`
                              : syncProgress.downloaded > 0
                                ? formatBytes(syncProgress.downloaded)
                                : t('正在获取校验清单 checksums.txt...')}
                        </span>
                        <span className="font-medium">
                          {syncProgress.stage === 'verifying' || syncProgress.totalBytes > 0
                            ? `${syncProgress.filePercent}%`
                            : ''}
                        </span>
                      </div>
                      <Progress
                        size="sm"
                        value={
                          syncProgress.stage === 'verifying'
                            ? 100
                            : syncProgress.totalBytes > 0
                              ? syncProgress.filePercent
                              : 15
                        }
                        tone="accent"
                        noDoneState
                        label={item.name}
                      />
                    </div>
                  ) : isRowQueuedSync ? (
                    <span className="pl-6.5 block ph-text-3">{t('等待拉取...')}</span>
                  ) : ag ? (
                    <span className="tabular pl-6.5 block">
                      {formatBytes(ag.size_bytes)} · SHA-256: {ag.sha256.slice(0, 12)}… ·{' '}
                      {new Date(ag.updated_at * 1000).toLocaleString()}
                    </span>
                  ) : (
                    <span className="pl-6.5 block">
                      {t('未托管于主控，该平台接入命令将默认从 GitHub Releases 下载')}
                    </span>
                  )
                }
              >
                <div className="flex items-center gap-1.5">
                  <Button
                    type="button"
                    variant={hasUpdate ? 'primary' : 'outline'}
                    size="sm"
                    loading={rowSyncing}
                    disabled={syncingAgents || uploadingAgent}
                    onClick={() => void handleSyncAgents('single', [item.name], item.name)}
                  >
                    <CloudDownload className="w-3.5 h-3.5" />
                    {hasUpdate ? t('更新') : ag ? t('重拉') : t('拉取')}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    loading={uploadingAgent && agentUploadTarget === item.name}
                    disabled={uploadingAgent || syncingAgents}
                    onClick={() => {
                      setAgentUploadTarget(item.name)
                      agentFileRef.current?.click()
                    }}
                  >
                    <Upload className="w-3.5 h-3.5" />
                    {t('上传')}
                  </Button>
                  {ag && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      iconOnly
                      loading={rowDeleting}
                      disabled={syncingAgents || uploadingAgent}
                      onClick={() => void handleDeleteAgentBinary(item.name)}
                      aria-label={t('删除托管文件')}
                    >
                      <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                    </Button>
                  )}
                </div>
              </Row>
            )
          })}
        </Group>
      </div>

      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">{t('维护与备份')}</div>
        <Group>
          <Row
            label={t('立即清理过期采样数据')}
            description={tf('按当前 {0} 天保留策略清理过期指标、拨测记录与失效会话，并截断 WAL 回收空间', retentionDays)}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              loading={pruning}
              onClick={() => void handlePrune()}
            >
              <Trash2 className="w-3.5 h-3.5" />
              {t('立即清理')}
            </Button>
          </Row>

          <Row
            label={t('导出配置与节点备份（JSON）')}
            description={t('导出系统设置、节点清单（含流量配额与账单）及拨测目标，自动剔除 Agent 密钥与登录凭证')}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                window.location.href = '/api/admin/system/export'
              }}
            >
              <Download className="w-3.5 h-3.5" />
              {t('下载 JSON')}
            </Button>
          </Row>

          <Row
            label={t('自动备份')}
            description={
              <span>
                {tf('每 {0} 小时自动备份 SQLite 到 {1}，保留最近 {2} 份', backupsInfo?.interval_hours ?? 24, backupsInfo?.directory ?? 'pharos-data/backups', backupsInfo?.keep_count ?? 7)}
              </span>
            }
          >
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" variant="outline" size="sm" loading={creatingBackup} onClick={() => void handleCreateBackup()}>
                <DatabaseBackup className="w-3.5 h-3.5" />
                {t('立即创建备份')}
              </Button>
              <Button
                type="button"
                variant="primary"
                size="sm"
                onClick={() => {
                  window.location.href = '/api/admin/system/backup'
                }}
              >
                <Download className="w-3.5 h-3.5" />
                {t('下载 SQLite 备份')}
              </Button>
            </div>
          </Row>

          <Row
            label={t('从备份恢复数据库')}
            description={t('上传 .db 备份会覆盖当前全部数据（自动保留 .pre-restore 副本），确定继续吗？')}
          >
            <div className="flex flex-wrap items-center gap-2">
              <input
                ref={restoreFileRef}
                type="file"
                accept=".db,.sqlite,application/octet-stream"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0] ?? null
                  setRestoreFile(f)
                  if (f) setConfirmRestore(true)
                  e.target.value = ''
                }}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                loading={restoring}
                onClick={() => restoreFileRef.current?.click()}
              >
                <Upload className="w-3.5 h-3.5" />
                {t('选择数据库文件')}
              </Button>
              {restoreFile && <span className="text-[11px] ph-text-3 max-w-44 truncate">{restoreFile.name}</span>}
            </div>
          </Row>
        </Group>
      </div>

      {backupsInfo && backupsInfo.backups.length > 0 && (
        <div className="space-y-2">
          <div className="px-1 text-xs ph-text-3">{t('最近备份')}</div>
          <Group>
            {backupsInfo.backups.slice(0, 5).map((b: BackupInfo) => (
              <Row
                key={b.name}
                label={<span className="tabular">{b.name}</span>}
                description={new Date(b.created_at * 1000).toLocaleString()}
              >
                <span className="text-xs ph-text-2 tabular">{formatBytes(b.size_bytes)}</span>
              </Row>
            ))}
          </Group>
        </div>
      )}

      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">{t('数据导出')}</div>
        <Group>
          <Row
            label={t('导出节点与账单 CSV')}
            description={t('导出节点实时指标、流量与账单为 CSV 表格')}
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                window.location.href = '/api/admin/system/export/csv?type=nodes'
              }}
            >
              <FileSpreadsheet className="w-3.5 h-3.5" />
              {t('导出 CSV')}
            </Button>
          </Row>

          <Row
            label={t('导出指标 CSV')}
            description={t('导出节点指标历史为 CSV')}
            controlWidth={320}
            stack="auto"
          >
            <div className="flex flex-wrap items-center gap-2">
              <div className="min-w-36">
                <Select
                  size="sm"
                  value={exportNodeId}
                  onChange={(v) => setExportNodeId(String(v))}
                  disabled={exportNodes.length === 0}
                  aria-label={t('节点')}
                  options={
                    exportNodes.length === 0
                      ? [{ value: '', label: t('暂无数据') }]
                      : exportNodes.map((n) => ({ value: n.id, label: n.name }))
                  }
                />
              </div>
              <div className="min-w-28">
                <Select
                  size="sm"
                  value={exportRange}
                  onChange={(v) => setExportRange(String(v))}
                  aria-label={t('时间范围')}
                  options={[
                    { value: '1h', label: t('1 小时') },
                    { value: '6h', label: t('6 小时') },
                    { value: '24h', label: t('24 小时') },
                    { value: '7d', label: t('7 天') },
                    { value: '30d', label: t('30 天') },
                  ]}
                />
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!exportNodeId}
                onClick={() => {
                  window.location.href = `/api/admin/system/export/csv?type=metrics&node_id=${encodeURIComponent(exportNodeId)}&range=${exportRange}`
                }}
              >
                <Download className="w-3.5 h-3.5" />
                {t('导出 CSV')}
              </Button>
            </div>
          </Row>
        </Group>
      </div>

      <div className="space-y-2">
        <div className="px-1 text-xs ph-text-3">{t('Prometheus 指标')}</div>
        <Group>
          <Row
            label={t('Prometheus 抓取地址')}
            stack="auto"
            description={
              <span className="inline-flex flex-wrap items-center gap-2 min-w-0">
                <Code className="break-all">{`${resolvedOrigin}/metrics`}</Code>
                <span className="text-[11px] ph-text-3">
                  {t('公开只读开启时无需认证，否则需管理员会话或 MCP Token')}
                </span>
              </span>
            }
          >
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                void navigator.clipboard.writeText(`${resolvedOrigin}/metrics`)
                toast.success(t('已复制 Prometheus 地址'))
              }}
            >
              <Copy className="w-3.5 h-3.5" />
              {t('复制地址')}
            </Button>
          </Row>
        </Group>
      </div>

      <ConfirmModal
        open={confirmRestore}
        title={t('从备份恢复数据库')}
        description={
          restoreFile
            ? tf('确认使用「{0}」覆盖当前全部数据吗？恢复后 Agent 需要重新连接。', restoreFile.name)
            : ''
        }
        confirmText={t('确认恢复')}
        danger
        loading={restoring}
        onConfirm={() => void handleRestore()}
        onClose={() => {
          if (!restoring) {
            setConfirmRestore(false)
            setRestoreFile(null)
          }
        }}
      />

      <ConfirmModal
        open={confirmGitHubUpdate}
        title={t('确认在线更新主控')}
        description={
          updateMirror.trim()
            ? tf('将通过镜像 {0} 拉取最新 Release 并重启主控（重启期间连接将短暂中断约 2 秒）。', updateMirror.trim())
            : t('将直接从 GitHub Releases 拉取最新版本并重启主控（重启期间连接将短暂中断约 2 秒）。')
        }
        confirmText={t('立即更新')}
        loading={updatingController}
        onConfirm={() => void handleGitHubUpdate()}
        onClose={() => {
          if (!updatingController) setConfirmGitHubUpdate(false)
        }}
      />

      <ConfirmModal
        open={confirmUploadUpdate}
        title={t('确认上传并热更新主控')}
        description={
          controllerFile
            ? tf(
                '将上传「{0}」({1})，通过 ELF 与 version 自检后替换当前主控并平滑重启。',
                controllerFile.name,
                formatBytes(controllerFile.size),
              )
            : ''
        }
        confirmText={t('上传并更新')}
        loading={updatingController}
        onConfirm={() => void handleUploadControllerUpdate()}
        onClose={() => {
          if (!updatingController) {
            setConfirmUploadUpdate(false)
            setControllerFile(null)
          }
        }}
      />
    </div>
  )

  return (
    <div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Tabs
          className="ph-tabs-header-only"
          label="系统设置分组"
          value={section}
          onChange={(v) => onSectionChange(v as SettingsSection)}
          items={[
            { value: 'general', label: t('常规设置'), content: null },
            { value: 'security', label: t('账号安全'), content: null },
            { value: 'storage', label: t('存储维护'), content: null },
          ]}
        />
        {section === 'general' && (
          <div className="flex items-center gap-2">
            {generalDirty && (
              <Badge tone="warning" variant="soft">
                {t('有未保存更改')}
              </Badge>
            )}
            <Button
              type="button"
              variant="primary"
              size="sm"
              loading={savingSettings}
              onClick={() => void saveGeneralSettings()}
            >
              <Save className="w-3.5 h-3.5" />
              {t('保存系统设置')}
            </Button>
          </div>
        )}
      </div>
      <div role="tabpanel">
        {section === 'general'
          ? generalContent
          : section === 'security'
            ? securityContent
            : storageContent}
      </div>
    </div>
  )
}
