import { Component, type ErrorInfo, type ReactNode } from 'react'

interface Props {
  children: ReactNode
}

interface State {
  hasError: boolean
  message: string
}

export class ErrorBoundary extends Component<Props, State> {
  state: State = { hasError: false, message: '' }

  static getDerivedStateFromError(error: Error): State {
    return {
      hasError: true,
      message: error?.message || 'Unexpected rendering error',
    }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('Pharos UI error:', error, info)
  }

  render() {
    if (!this.state.hasError) {
      return this.props.children
    }
    return (
      <div className="min-h-screen flex items-center justify-center ph-canvas px-4">
        <div className="ph-card max-w-md w-full p-6 space-y-4 text-center">
          <h1 className="text-base font-medium ph-text">页面渲染出现异常</h1>
          <p className="text-xs ph-text-3 break-all">{this.state.message}</p>
          <div className="flex items-center justify-center gap-2">
            <button
              type="button"
              className="px-3 py-1.5 text-xs rounded border border-[var(--ok-border)] ph-text hover:opacity-80 cursor-pointer"
              onClick={() => {
                window.location.href = '/'
              }}
            >
              返回首页
            </button>
            <button
              type="button"
              className="px-3 py-1.5 text-xs rounded bg-[var(--ok-accent)] text-white hover:opacity-90 cursor-pointer"
              onClick={() => {
                window.location.reload()
              }}
            >
              刷新页面
            </button>
          </div>
        </div>
      </div>
    )
  }
}
