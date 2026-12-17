import { useState, type FormEvent } from 'react'
import { ChevronDown, Copy, KeyRound, Plus, Shield, ShieldAlert, Trash2 } from 'lucide-react'
import {
  Alert,
  Badge,
  Button,
  Code,
  CodeBlock,
  EmptyState,
  Group,
  Input,
  Row,
  Segmented,
  Switch,
  toast,
} from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { MCPScope, MCPToken, MCPTokenCreated } from '../types'
import { resolveEndpoint } from '../utils/url'
import { Modal } from './Modal'
import { TablePagination, usePagination } from './TablePagination'

function formatDateTime(iso: string | undefined, unusedLabel: string): string {
  if (!iso) return unusedLabel
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

interface PanelProps {
  enabled: boolean
  publicUrl?: string
  tokens: MCPToken[]
  loading: boolean
  onToggleEnabled: (next: boolean) => Promise<void>
  onOpenCreate: () => void
  onRequestDelete: (t: MCPToken) => void
}

const READ_TOOLS = [
  { name: 'get_cluster_summary', desc: '集群全局健康、在线数、月支出与自动异常预警' },
  { name: 'list_nodes', desc: '按分组 / 地区 / 在线状态筛选节点列表与实时指标' },
  { name: 'get_node_detail', desc: '按 ID 或名称查看单台节点详情、IP、流量与近 1h 拨测' },
  { name: 'get_node_metrics', desc: '查询 1h / 6h / 24h / 7d / 30d 历史资源与网速趋势及均值 / 峰值' },
  { name: 'get_node_probes', desc: '查询节点到各拨测目标的延迟（ms）与丢包率统计' },
  { name: 'list_probes', desc: '查看已配置的网络拨测任务列表' },
  { name: 'list_alerts', desc: '查看进行中的活跃告警与历史触发/恢复记录' },
  { name: 'list_incidents', desc: '查看当前事件、公告与维护窗口状态' },
  { name: 'get_settings', desc: '查看站点名称、公开策略与数据保留天数' },
]

const ADMIN_TOOLS = [
  { name: 'create_node', desc: '新建监控节点并直接返回一键部署命令' },
  { name: 'update_node', desc: '增量修改节点配置、校准流量配额或更新续费到期日' },
  { name: 'delete_node', desc: '删除节点及其历史数据（需 confirm=true 二次确认）' },
  { name: 'get_node_deploy_command', desc: '获取指定节点的一键安装脚本与 agent config.yml' },
  { name: 'rotate_node_token', desc: '重置节点 Agent 密钥并断开旧连接（需 confirm=true）' },
  { name: 'trigger_node_update', desc: '通过 WebSocket 主动向指定或全部在线旧版本节点下发立即更新指令' },
  { name: 'create_probe / update_probe / delete_probe', desc: '增删改网络拨测目标（TCP / HTTP / ICMP / DNS / TLS）并实时广播给在线 Agent' },
  { name: 'create_incident / update_incident / delete_incident', desc: '创建或结束维护窗口、事件与首页公告' },
  { name: 'update_settings', desc: '修改站点名称、访问地址、离线超时与保留天数' },
]

export function MCPPanel({
  enabled,
  publicUrl,
  tokens,
  loading,
  onToggleEnabled,
  onOpenCreate,
  onRequestDelete,
}: PanelProps) {
  const { t, tf } = useI18n()
  const [toggling, setToggling] = useState(false)
  const { origin, fromConfig } = resolveEndpoint(publicUrl)
  const endpoint = `${origin}/mcp`
  const tokenPager = usePagination(tokens, 10)

  function copy(text: string, label: string) {
    void navigator.clipboard.writeText(text)
    toast.success(tf('已复制{0}', label))
  }

  async function handleToggle(next: boolean) {
    setToggling(true)
    try {
      await onToggleEnabled(next)
      toast.success(next ? t('已启用 MCP 服务') : t('已停用 MCP 服务'))
    } finally {
      setToggling(false)
    }
  }

  return (
    <div className="flex flex-col gap-5">
      {/* Endpoint & Toggle Group */}
      <Group>
        <Row
          label={
            <span className="inline-flex items-center gap-2">
              <span>{t('MCP 服务（AI Agent 接入）')}</span>
              <Badge tone={enabled ? 'success' : 'neutral'} dot>
                {enabled ? t('已启用') : t('已停用')}
              </Badge>
            </span>
          }
          description={t('标准 Streamable HTTP（JSON-RPC 2.0）端点，支持 Claude Code、Cursor、Kettu、Windsurf 等 AI Agent 通过令牌查看或管理服务器')}
        >
          <Switch
            size="sm"
            checked={enabled}
            disabled={toggling}
            onChange={(next) => void handleToggle(next)}
            aria-label={t('启用 MCP 服务')}
          />
        </Row>

        <Row
          label={t('Streamable HTTP 端点地址')}
          stack="auto"
          description={
            <span className="inline-flex flex-wrap items-center gap-2 min-w-0">
              <Code className="break-all">{endpoint}</Code>
              {!fromConfig && <span className="text-[11px] ph-text-3">{t('未设置公开域名，暂用当前地址')}</span>}
            </span>
          }
        >
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => copy(endpoint, t('端点地址'))}
          >
            <Copy className="w-3.5 h-3.5" />
            {t('复制端点')}
          </Button>
        </Row>
      </Group>

      {/* Tokens Table Card */}
      <div className="ph-card overflow-hidden">
        <div className="px-4 sm:px-5 py-3.5 border-b ph-border flex items-center justify-between gap-2">
          <div className="min-w-0">
            <h2 className="text-sm font-medium ph-text">{t('访问令牌（API Tokens）')}</h2>
            <p className="text-xs ph-text-3 mt-0.5">
              {t('建议为日常巡检 AI 分配「只读」令牌，仅在需要自动增删节点或拨测时分配「管理」令牌')}
            </p>
          </div>
          <Badge tone="neutral">{tokens.length}</Badge>
        </div>

        <div>
          {loading ? (
            <div className="py-12 text-center text-xs ph-text-3">{t('加载中...')}</div>
          ) : tokens.length === 0 ? (
            <div className="py-8">
              <EmptyState
                size="sm"
                icon={<KeyRound className="w-5 h-5" />}
                title={t('还没有创建 MCP 访问令牌')}
                description={t('创建令牌后会生成可直接粘贴到 AI Agent 的配置片段')}
                actions={
                  <Button type="button" variant="primary" size="sm" onClick={onOpenCreate}>
                    <Plus className="w-3.5 h-3.5" />
                    {t('创建第一个令牌')}
                  </Button>
                }
              />
            </div>
          ) : (
            <>
              {/* Mobile Token Cards */}
              <div className="md:hidden divide-y" style={{ borderColor: 'var(--ok-line)' }}>
                {tokenPager.items.map((tok) => (
                  <div key={tok.id} className="p-4 space-y-2.5">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-medium text-sm ph-text break-words">{tok.name}</span>
                          {tok.scope === 'admin' ? (
                            <Badge tone="warning">
                              <ShieldAlert className="w-3 h-3 mr-1" />
                              {t('完全管理')}
                            </Badge>
                          ) : (
                            <Badge tone="neutral">
                              <Shield className="w-3 h-3 mr-1" />
                              {t('只读查看')}
                            </Badge>
                          )}
                        </div>
                        <Code className="text-[11px]">{tok.prefix}</Code>
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => onRequestDelete(tok)}
                      >
                        <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                        {t('吊销')}
                      </Button>
                    </div>
                    <div className="text-[11px] ph-text-3 tabular flex flex-wrap gap-x-3 gap-y-0.5">
                      <span>{t('最近使用')}：{formatDateTime(tok.last_used_at, t('尚未使用'))}</span>
                      <span>{t('创建时间')}：{formatDateTime(tok.created_at, t('尚未使用'))}</span>
                    </div>
                  </div>
                ))}
              </div>

              {/* Desktop Token Table */}
              <div className="hidden md:block overflow-x-auto">
                <table className="w-full text-left border-collapse ph-table">
                  <thead>
                    <tr className="text-xs">
                      <th className="py-2.5 px-5">{t('名称')}</th>
                      <th className="py-2.5 px-4">{t('令牌前缀')}</th>
                      <th className="py-2.5 px-4">{t('权限范围')}</th>
                      <th className="py-2.5 px-4">{t('最近使用')}</th>
                      <th className="py-2.5 px-4">{t('创建时间')}</th>
                      <th className="py-2.5 px-5 text-right">{t('操作')}</th>
                    </tr>
                  </thead>
                  <tbody className="text-xs">
                    {tokenPager.items.map((tok) => (
                      <tr key={tok.id} className="ph-row-hover transition-colors">
                        <td className="py-3 px-5 font-medium ph-text">{tok.name}</td>
                        <td className="py-3 px-4">
                          <Code>{tok.prefix}</Code>
                        </td>
                        <td className="py-3 px-4">
                          {tok.scope === 'admin' ? (
                            <Badge tone="warning">
                              <ShieldAlert className="w-3 h-3 mr-1" />
                              {t('完全管理')}
                            </Badge>
                          ) : (
                            <Badge tone="neutral">
                              <Shield className="w-3 h-3 mr-1" />
                              {t('只读查看')}
                            </Badge>
                          )}
                        </td>
                        <td className="py-3 px-4 ph-text-2 tabular">{formatDateTime(tok.last_used_at, t('尚未使用'))}</td>
                        <td className="py-3 px-4 ph-text-3 tabular">{formatDateTime(tok.created_at, t('尚未使用'))}</td>
                        <td className="py-3 px-5 text-right">
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => onRequestDelete(tok)}
                          >
                            <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                            {t('吊销')}
                          </Button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <TablePagination
                total={tokenPager.total}
                page={tokenPager.page}
                pageSize={tokenPager.pageSize}
                onPageChange={tokenPager.setPage}
                onPageSizeChange={tokenPager.setPageSize}
              />
            </>
          )}
        </div>
      </div>

      {/* Collapsible Capabilities Reference */}
      <details className="ph-card group">
        <summary className="px-4 sm:px-5 py-3.5 flex items-center justify-between gap-2 cursor-pointer list-none select-none">
          <div className="flex flex-wrap items-center gap-2 min-w-0">
            <span className="text-sm font-medium ph-text">{t('MCP 工具能力清单')}</span>
            <span className="text-xs ph-text-3">{t('9 只读 · 9 管理 · 3 资源 · 巡检 Prompt')}</span>
          </div>
          <ChevronDown className="w-4 h-4 ph-text-3 shrink-0 transition-transform group-open:rotate-180" />
        </summary>
        <div className="px-4 sm:px-5 pb-5 pt-2 border-t ph-border grid grid-cols-1 lg:grid-cols-2 gap-5">
          <div>
            <div className="flex items-center justify-between mb-3 pb-2 border-b ph-border">
              <h3 className="text-xs font-medium ph-text">{t('只读能力（read & admin）')}</h3>
              <span className="text-[11px] ph-text-3">{t('9 工具 · 3 资源 · 巡检 Prompt')}</span>
            </div>
            <ul className="space-y-2.5 text-xs">
              {READ_TOOLS.map((item) => (
                <li key={item.name} className="flex flex-col gap-0.5">
                  <Code className="w-fit text-[11px]">{item.name}</Code>
                  <span className="text-[11px] ph-text-2">{t(item.desc)}</span>
                </li>
              ))}
            </ul>
          </div>

          <div>
            <div className="flex items-center justify-between mb-3 pb-2 border-b ph-border">
              <h3 className="text-xs font-medium ph-text">{t('管理能力（仅 admin 令牌）')}</h3>
              <Badge tone="warning">{t('服务端强制鉴权')}</Badge>
            </div>
            <ul className="space-y-2.5 text-xs">
              {ADMIN_TOOLS.map((item) => (
                <li key={item.name} className="flex flex-col gap-0.5">
                  <Code className="w-fit text-[11px]">{item.name}</Code>
                  <span className="text-[11px] ph-text-2">{t(item.desc)}</span>
                </li>
              ))}
            </ul>
          </div>
        </div>
      </details>
    </div>
  )
}

interface CreateModalProps {
  open: boolean
  publicUrl?: string
  onClose: () => void
  onCreated: () => void
}

export function MCPTokenCreateModal({ open, publicUrl, onClose, onCreated }: CreateModalProps) {
  const { t } = useI18n()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<MCPScope>('read')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [created, setCreated] = useState<MCPTokenCreated | null>(null)
  const [configTab, setConfigTab] = useState<'http' | 'stdio'>('http')

  const { origin } = resolveEndpoint(publicUrl)
  const endpoint = `${origin}/mcp`

  function resetAndClose() {
    setName('')
    setScope('read')
    setError('')
    setCreated(null)
    setConfigTab('http')
    onClose()
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError(t('请填写令牌名称'))
      return
    }
    setSubmitting(true)
    setError('')
    try {
      const res = await api.adminCreateMCPToken({ name: name.trim(), scope })
      setCreated(res)
      toast.success(t('MCP 访问令牌已生成'))
      onCreated()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('创建令牌失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const httpConfigJSON = created
    ? JSON.stringify(
        {
          mcpServers: {
            pharos: {
              type: 'http',
              url: endpoint,
              headers: {
                Authorization: `Bearer ${created.token}`,
              },
            },
          },
        },
        null,
        2,
      )
    : ''

  const stdioConfigJSON = created
    ? JSON.stringify(
        {
          mcpServers: {
            pharos: {
              command: 'pharos',
              args: ['mcp', '--url', origin, '--token', created.token],
            },
          },
        },
        null,
        2,
      )
    : ''

  return (
    <Modal
      open={open}
      title={created ? t('MCP 令牌已创建') : t('创建 MCP 访问令牌')}
      subtitle={
        created
          ? t('明文令牌仅显示这一次，请立即复制保存。')
          : t('为 AI Agent 签发独立的只读或管理令牌。')
      }
      onClose={resetAndClose}
      maxWidth={created ? 'xl' : 'md'}
    >
      {created ? (
        <div className="space-y-4">
          <Alert tone="warning">
            {t('请立即复制下方令牌，关闭弹窗后服务端仅保留哈希值，无法再次查看明文。')}
          </Alert>

          <CodeBlock
            title={`Bearer Token（${created.scope === 'admin' ? t('完全管理') : t('只读查看')}）`}
            language="text"
            wrap
            code={created.token}
            onCopy={() => toast.success(t('已复制 Bearer Token'))}
          />

          <div className="space-y-2.5">
            <Segmented
              size="sm"
              value={configTab}
              onChange={(v) => setConfigTab(v)}
              options={[
                { value: 'http', label: t('Streamable HTTP（推荐）') },
                { value: 'stdio', label: t('CLI Stdio 桥接') },
              ]}
            />
            <CodeBlock
              title={t('MCP 客户端配置片段')}
              language="json"
              code={configTab === 'http' ? httpConfigJSON : stdioConfigJSON}
              onCopy={() => toast.success(t('已复制客户端配置'))}
            />
          </div>

          <div className="flex justify-end pt-1">
            <Button type="button" variant="primary" size="sm" onClick={resetAndClose}>
              {t('我已保存，关闭')}
            </Button>
          </div>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4">
          {error && <Alert tone="danger">{error}</Alert>}

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">{t('令牌名称')}</label>
            <Input
              size="sm"
              value={name}
              onChange={setName}
              placeholder={t('例如：Claude Code / 巡检助手 / Cursor')}
              autoFocus
            />
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">{t('权限范围')}</label>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <button
                type="button"
                onClick={() => setScope('read')}
                className={`p-3.5 rounded-[var(--ok-r-2)] border text-left transition-colors cursor-pointer ${
                  scope === 'read'
                    ? 'border-[var(--ok-accent)] bg-[var(--ok-well)]'
                    : 'ph-border bg-[var(--ok-card)] hover:bg-[var(--ok-hover)]'
                }`}
              >
                <div className="flex items-center gap-1.5 text-xs font-medium ph-text">
                  <Shield className="w-3.5 h-3.5" />
                  {t('只读查看')}
                </div>
                <p className="text-[11px] ph-text-2 mt-1 leading-relaxed">
                  {t('查看节点、历史指标、拨测延迟与账单概览，禁止任何修改')}
                </p>
              </button>

              <button
                type="button"
                onClick={() => setScope('admin')}
                className={`p-3.5 rounded-[var(--ok-r-2)] border text-left transition-colors cursor-pointer ${
                  scope === 'admin'
                    ? 'border-[var(--ok-accent)] bg-[var(--ok-well)]'
                    : 'ph-border bg-[var(--ok-card)] hover:bg-[var(--ok-hover)]'
                }`}
              >
                <div className="flex items-center gap-1.5 text-xs font-medium ph-text">
                  <ShieldAlert className="w-3.5 h-3.5 text-[var(--ok-warning)]" />
                  {t('完全管理')}
                </div>
                <p className="text-[11px] ph-text-2 mt-1 leading-relaxed">
                  {t('含全部查看能力，并可增删改节点、拨测目标、校准流量与设置')}
                </p>
              </button>
            </div>
          </div>

          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="soft" size="sm" onClick={resetAndClose}>
              {t('取消')}
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={submitting}>
              {t('生成令牌')}
            </Button>
          </div>
        </form>
      )}
    </Modal>
  )
}
