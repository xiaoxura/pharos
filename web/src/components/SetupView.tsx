import { useState, type FormEvent } from 'react'
import { Alert, Button, Input, toast } from 'oink-ui'
import { api } from '../api'
import type { BootstrapStatus } from '../types'
import { Logo } from './Logo'
import { ThemeToggle } from './ThemeToggle'

interface Props {
  onCompleted: (status: BootstrapStatus) => void
}

export function SetupView({ onCompleted }: Props) {
  const [siteName, setSiteName] = useState('Pharos')
  const [publicUrl, setPublicUrl] = useState(() => window.location.origin)
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    setError('')

    if (username.trim().length < 2) {
      setError('管理员用户名至少需要 2 个字符')
      return
    }
    if (password.length < 6) {
      setError('密码至少需要 6 位')
      return
    }
    if (password !== confirm) {
      setError('两次输入的密码不一致')
      return
    }

    setSubmitting(true)
    try {
      const status = await api.setup({
        site_name: siteName.trim() || 'Pharos',
        public_url: publicUrl.trim(),
        username: username.trim(),
        password,
      })
      toast.success('初始化完成，欢迎使用 Pharos')
      onCompleted(status)
    } catch (err) {
      setError(err instanceof Error ? err.message : '初始化失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="min-h-screen flex items-center justify-center ph-canvas px-4 py-12 relative">
      <div className="absolute top-4 right-4">
        <ThemeToggle />
      </div>

      <div className="w-full max-w-sm">
        <div className="flex flex-col items-center text-center mb-7">
          <div className="w-11 h-11 rounded-[var(--ok-r-2)] ph-brand-mark flex items-center justify-center mb-4">
            <Logo className="w-6 h-6" />
          </div>
          <h1 className="text-xl font-medium tracking-tight ph-text">初始化 Pharos</h1>
          <p className="text-xs ph-text-2 mt-1.5">
            首次运行安装模式，请创建管理员账号以开始使用
          </p>
        </div>

        <form onSubmit={handleSubmit} className="ph-card p-6 space-y-4">
          <div>
            <label className="block text-xs ph-text-2 mb-1.5">站点名称</label>
            <Input size="sm" value={siteName} onChange={setSiteName} placeholder="Pharos" />
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">访问地址（域名 / IP）</label>
            <Input
              size="sm"
              value={publicUrl}
              onChange={setPublicUrl}
              placeholder="https://probe.example.com 或 http://1.2.3.4:28080"
            />
            <p className="text-[11px] ph-text-3 mt-1.5 leading-relaxed">
              用于拼接节点一键安装命令与 MCP 端点地址，初始化后可随时在系统设置中修改。
            </p>
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">管理员账号</label>
            <Input
              size="sm"
              value={username}
              onChange={setUsername}
              autoComplete="username"
              required
            />
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">管理员密码</label>
            <Input
              size="sm"
              type="password"
              value={password}
              onChange={setPassword}
              autoComplete="new-password"
              placeholder="至少 6 位"
              required
            />
          </div>

          <div>
            <label className="block text-xs ph-text-2 mb-1.5">确认密码</label>
            <Input
              size="sm"
              type="password"
              value={confirm}
              onChange={setConfirm}
              autoComplete="new-password"
              placeholder="再次输入密码"
              required
            />
          </div>

          {error && <Alert tone="danger">{error}</Alert>}

          <Button type="submit" variant="primary" size="md" block loading={submitting}>
            完成安装并进入面板
          </Button>
        </form>
      </div>
    </div>
  )
}
