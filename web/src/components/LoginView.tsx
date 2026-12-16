import { useState, type FormEvent } from 'react'
import { Alert, Button, Dialog, Input, toast } from 'oink-ui'
import { api } from '../api'
import { Logo } from './Logo'
import { ThemeToggle } from './ThemeToggle'

interface Props {
  siteName: string
  fullPage?: boolean
  onSuccess: (username: string) => void
  onClose?: () => void
}

export function LoginView({ siteName, fullPage = false, onSuccess, onClose }: Props) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await api.login({ username: username.trim(), password })
      toast.success(`欢迎回来，${res.username}`)
      onSuccess(res.username)
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败')
    } finally {
      setLoading(false)
    }
  }

  const formBody = (
    <form onSubmit={handleSubmit} className="space-y-4">
      <div>
        <label className="block text-xs ph-text-2 mb-1.5">用户名</label>
        <Input
          size="sm"
          value={username}
          onChange={setUsername}
          autoComplete="username"
          required
          autoFocus
        />
      </div>
      <div>
        <label className="block text-xs ph-text-2 mb-1.5">密码</label>
        <Input
          size="sm"
          type="password"
          value={password}
          onChange={setPassword}
          autoComplete="current-password"
          required
        />
      </div>

      {error && <Alert tone="danger">{error}</Alert>}

      <Button type="submit" variant="primary" size="md" block loading={loading}>
        登录
      </Button>
    </form>
  )

  if (fullPage) {
    return (
      <div className="min-h-screen flex items-center justify-center ph-canvas px-4 relative">
        <div className="absolute top-4 right-4">
          <ThemeToggle />
        </div>
        <div className="w-full max-w-sm ph-card p-6">
          <div className="flex items-center gap-2.5 mb-5">
            <div className="w-8 h-8 rounded-[var(--ok-r-1)] ph-brand-mark flex items-center justify-center">
              <Logo className="w-4 h-4" />
            </div>
            <div>
              <h2 className="text-base font-medium ph-text leading-tight">{siteName}</h2>
              <p className="text-xs ph-text-3">管理员登录</p>
            </div>
          </div>
          {formBody}
        </div>
      </div>
    )
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose?.()
      }}
      title={siteName}
      description="管理员登录"
      icon={<Logo className="w-4 h-4" />}
      tone="neutral"
      size={380}
      closable
    >
      <div className="pt-1">{formBody}</div>
    </Dialog>
  )
}
