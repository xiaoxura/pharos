import { useState, type FormEvent } from 'react'
import { Copy, KeyRound, Plus, Shield, ShieldAlert, Trash2 } from 'lucide-react'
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
import type { MCPScope, MCPToken, MCPTokenCreated } from '../types'
import { resolveEndpoint } from '../utils/url'
import { Modal } from './Modal'

function formatDateTime(iso?: string): string {
  if (!iso) return '尚未使用'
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
  { name: 'get_node_metrics', desc: '查询 1h / 6h / 24h / 7d 历史资源与网速趋势及均值 / 峰值' },
  { name: 'get_node_probes', desc: '查询节点到各拨测目标的延迟（ms）与丢包率统计' },
  { name: 'list_probes', desc: '查看已配置的网络拨测任务列表' },
  { name: 'get_settings', desc: '查看站点名称、公开策略与数据保留天数' },
]

const ADMIN_TOOLS = [
  { name: 'create_node', desc: '新建监控节点并直接返回一键部署命令' },
  { name: 'update_node', desc: '增量修改节点配置、校准流量配额或更新续费到期日' },
  { name: 'delete_node', desc: '删除节点及其历史数据（需 confirm=true 二次确认）' },
  { name: 'get_node_deploy_command', desc: '获取指定节点的一键安装脚本与 agent config.yml' },
  { name: 'rotate_node_token', desc: '重置节点 Agent 密钥并断开旧连接（需 confirm=true）' },
  { name: 'create_probe / update_probe / delete_probe', desc: '增删改网络拨测目标并实时广播给在线 Agent' },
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
  const [toggling, setToggling] = useState(false)
  const { origin, fromConfig } = resolveEndpoint(publicUrl)
  const endpoint = `${origin}/mcp`

  function copy(text: string, label: string) {
    void navigator.clipboard.writeText(text)
    toast.success(`已复制${label}`)
  }

  async function handleToggle(next: boolean) {
    setToggling(true)
    try {
      await onToggleEnabled(next)
      toast.success(next ? '已启用 MCP 服务' : '已停用 MCP 服务')
    } finally {
      setToggling(false)
    }
  }

  return (
    <div className="space-y-5">
      {/* Endpoint & Toggle Group */}
      <Group>
        <Row
          label={
            <span className="inline-flex items-center gap-2">
              <span>MCP 服务（AI Agent 接入）</span>
              <Badge tone={enabled ? 'success' : 'neutral'} dot>
                {enabled ? '已启用' : '已停用'}
              </Badge>
            </span>
          }
          description="标准 Streamable HTTP（JSON-RPC 2.0）端点，支持 Claude Code、Cursor、Kettu、Windsurf 等 AI Agent 通过令牌查看或管理服务器"
        >
          <Switch
            size="sm"
            checked={enabled}
            disabled={toggling}
            onChange={(next) => void handleToggle(next)}
            aria-label="启用 MCP 服务"
          />
        </Row>

        <Row
          label="Streamable HTTP 端点地址"
          description={
            <span className="inline-flex flex-wrap items-center gap-2">
              <Code>{endpoint}</Code>
              {!fromConfig && <span className="text-[11px] ph-text-3">未设置公开域名，暂用当前地址</span>}
            </span>
          }
        >
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => copy(endpoint, '端点地址')}
          >
            <Copy className="w-3.5 h-3.5" />
            复制端点
          </Button>
        </Row>
      </Group>

      {/* Tokens Table Card */}
      <div className="ph-card overflow-hidden">
        <div className="px-5 py-3.5 border-b ph-border flex items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-medium ph-text">访问令牌（API Tokens）</h2>
            <p className="text-xs ph-text-3 mt-0.5">
              建议为日常巡检 AI 分配「只读」令牌，仅在需要自动增删节点或拨测时分配「管理」令牌
            </p>
          </div>
          <Badge tone="neutral">{tokens.length} 个</Badge>
        </div>

        <div className="overflow-x-auto">
          {loading ? (
            <div className="py-12 text-center text-xs ph-text-3">加载中...</div>
          ) : tokens.length === 0 ? (
            <div className="py-8">
              <EmptyState
                size="sm"
                icon={<KeyRound className="w-5 h-5" />}
                title="还没有创建 MCP 访问令牌"
                description="创建令牌后会生成可直接粘贴到 AI Agent 的配置片段"
                actions={
                  <Button type="button" variant="primary" size="sm" onClick={onOpenCreate}>
                    <Plus className="w-3.5 h-3.5" />
                    创建第一个令牌
                  </Button>
                }
              />
            </div>
          ) : (
            <table className="w-full text-left border-collapse ph-table">
              <thead>
                <tr className="text-xs">
                  <th className="py-2.5 px-5">名称</th>
                  <th className="py-2.5 px-4">令牌前缀</th>
                  <th className="py-2.5 px-4">权限范围</th>
                  <th className="py-2.5 px-4">最近使用</th>
                  <th className="py-2.5 px-4">创建时间</th>
                  <th className="py-2.5 px-5 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="text-xs">
                {tokens.map((t) => (
                  <tr key={t.id} className="ph-row-hover transition-colors">
                    <td className="py-3 px-5 font-medium ph-text">{t.name}</td>
                    <td className="py-3 px-4">
                      <Code>{t.prefix}</Code>
                    </td>
                    <td className="py-3 px-4">
                      {t.scope === 'admin' ? (
                        <Badge tone="warning">
                          <ShieldAlert className="w-3 h-3 mr-1" />
                          完全管理
                        </Badge>
                      ) : (
                        <Badge tone="neutral">
                          <Shield className="w-3 h-3 mr-1" />
                          只读查看
                        </Badge>
                      )}
                    </td>
                    <td className="py-3 px-4 ph-text-2 tabular">{formatDateTime(t.last_used_at)}</td>
                    <td className="py-3 px-4 ph-text-3 tabular">{formatDateTime(t.created_at)}</td>
                    <td className="py-3 px-5 text-right">
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => onRequestDelete(t)}
                      >
                        <Trash2 className="w-3.5 h-3.5 text-[var(--ok-danger)]" />
                        吊销
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>

      {/* Capabilities Reference */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="ph-card p-5">
          <div className="flex items-center justify-between mb-3.5 pb-2.5 border-b ph-border">
            <h3 className="text-xs font-medium ph-text">只读能力（read & admin）</h3>
            <span className="text-[11px] ph-text-3">7 工具 · 3 资源 · 巡检 Prompt</span>
          </div>
          <ul className="space-y-2.5 text-xs">
            {READ_TOOLS.map((item) => (
              <li key={item.name} className="flex flex-col gap-0.5">
                <Code className="w-fit text-[11px]">{item.name}</Code>
                <span className="text-[11px] ph-text-2">{item.desc}</span>
              </li>
            ))}
          </ul>
        </div>

        <div className="ph-card p-5">
          <div className="flex items-center justify-between mb-3.5 pb-2.5 border-b ph-border">
            <h3 className="text-xs font-medium ph-text">管理能力（仅 admin 令牌）</h3>
            <Badge tone="warning">服务端强制鉴权</Badge>
          </div>
          <ul className="space-y-2.5 text-xs">
            {ADMIN_TOOLS.map((item) => (
              <li key={item.name} className="flex flex-col gap-0.5">
                <Code className="w-fit text-[11px]">{item.name}</Code>
                <span className="text-[11px] ph-text-2">{item.desc}</span>
              </li>
            ))}
          </ul>
        </div>
      </div>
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
      setError('请填写令牌名称')
      return
    }
    setSubmitting(true)
    setError('')
    try {
      const res = await api.adminCreateMCPToken({ name: name.trim(), scope })
      setCreated(res)
      toast.success('MCP 访问令牌已生成')
      onCreated()
    } catch (err) {
      setError(err instanceof Error ? err.message : '创建令牌失败')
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
      title={created ? 'MCP 令牌已创建' : '创建 MCP 访问令牌'}
      subtitle={
        created
          ? '明文令牌仅显示这一次，请立即复制保存。'
          : '为 AI Agent 签发独立的只读或管理令牌。'
      }
      onClose={resetAndClose}
      maxWidth={created ? 'xl' : 'md'}
    >
      {created ? (
        <div className="space-y-4">
          <Alert tone="warning">
            请立即复制下方令牌，关闭弹窗后服务端仅保留哈希值，无法再次查看明文。
          </Alert>

          <CodeBlock
            title={`Bearer Token（${created.scope === 'admin' ? '完全管理' : '只读查看'}）`}
            language="text"
            wrap
            code={created.token}
            onCopy={() => toast.success('已复制 Bearer Token')}
          />

          <div className="space-y-2.5">
            <Segmented
              size="sm"
              value={configTab}
              onChange={(v) => setConfigTab(v)}
              options={[
                { value: 'http', label: 'Streamable HTTP（推荐）' },
                { value: 'stdio', label: 'CLI Stdio 桥接' },
              ]}
            />
            <CodeBlock
              title="MCP 客户端配置片段"
              language="json"
              code={configTab === 'http' ? httpConfigJSON : stdioConfigJSON}
              onCopy={() => toast.success('已复制客户端配置')}
            />
          </div>

          <div className="flex justify-end pt-1">
            <Button type="button" variant="primary" size="sm" onClick={resetAndClose}>
              我已保存，关闭
            </Button>
          </div>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4">
          {error && <Alert tone="danger">{error}</Alert>}

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">令牌名称</label>
            <Input
              size="sm"
              value={name}
              onChange={setName}
              placeholder="例如：Claude Code / 巡检助手 / Cursor"
              autoFocus
            />
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">权限范围</label>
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
                  只读查看
                </div>
                <p className="text-[11px] ph-text-2 mt-1 leading-relaxed">
                  查看节点、历史指标、拨测延迟与账单概览，禁止任何修改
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
                  完全管理
                </div>
                <p className="text-[11px] ph-text-2 mt-1 leading-relaxed">
                  含全部查看能力，并可增删改节点、拨测目标、校准流量与设置
                </p>
              </button>
            </div>
          </div>

          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="soft" size="sm" onClick={resetAndClose}>
              取消
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={submitting}>
              生成令牌
            </Button>
          </div>
        </form>
      )}
    </Modal>
  )
}
