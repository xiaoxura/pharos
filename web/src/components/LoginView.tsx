import { useEffect, useState, type FormEvent } from 'react'
import { X } from 'lucide-react'
import { api } from '../api'
import { Logo } from './Logo'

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

  useEffect(() => {
    if (fullPage || !onClose) return
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === 'Escape') onClose?.()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [fullPage, onClose])

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await api.login({ username: username.trim(), password })
      onSuccess(res.username)
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败')
    } finally {
      setLoading(false)
    }
  }

  const card = (
    <div className="w-full max-w-sm bg-white border border-zinc-200 rounded-xl p-6 shadow-lg relative">
      {!fullPage && onClose && (
        <button
          type="button"
          onClick={onClose}
          className="absolute top-4 right-4 text-zinc-400 hover:text-zinc-700 transition-colors cursor-pointer"
          aria-label="关闭"
        >
          <X className="w-4 h-4" />
        </button>
      )}
      <div className="flex items-center gap-2.5 mb-5">
        <div className="w-8 h-8 rounded-lg bg-zinc-900 text-white flex items-center justify-center">
          <Logo className="w-4 h-4" />
        </div>
        <div>
          <h2 className="text-base font-semibold text-zinc-900 leading-tight">{siteName}</h2>
          <p className="text-xs text-zinc-500">管理员登录</p>
        </div>
      </div>

      <form onSubmit={handleSubmit} className="space-y-3.5">
        <div>
          <label className="block text-xs font-medium text-zinc-600 mb-1.5">用户名</label>
          <input
            type="text"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="username"
            required
            autoFocus
            className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm focus:outline-none focus:border-zinc-900 transition-colors"
          />
        </div>
        <div>
          <label className="block text-xs font-medium text-zinc-600 mb-1.5">密码</label>
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
            required
            className="w-full h-9 px-3 rounded-lg border border-zinc-200 text-sm focus:outline-none focus:border-zinc-900 transition-colors"
          />
        </div>

        {error && (
          <div className="text-xs text-rose-600 bg-rose-50 border border-rose-200/80 rounded-lg px-3 py-2">
            {error}
          </div>
        )}

        <button
          type="submit"
          disabled={loading}
          className="w-full h-9 rounded-lg bg-zinc-900 text-white text-sm font-medium hover:bg-zinc-800 disabled:opacity-50 transition-colors cursor-pointer"
        >
          {loading ? '登录中...' : '登录'}
        </button>
      </form>
    </div>
  )

  if (fullPage) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-zinc-50 px-4">{card}</div>
    )
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/30 backdrop-blur-[1px] px-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose?.()
      }}
    >
      {card}
    </div>
  )
}
