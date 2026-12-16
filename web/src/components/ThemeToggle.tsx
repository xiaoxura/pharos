import type { MouseEvent } from 'react'
import { Moon, Sun } from 'lucide-react'
import { Button, useOink } from 'oink-ui'

export function ThemeToggle() {
  const { resolvedTheme, setTheme } = useOink()
  const isDark = resolvedTheme === 'dark'

  function handleToggle(e: MouseEvent<HTMLButtonElement>) {
    setTheme(isDark ? 'light' : 'dark', { x: e.clientX, y: e.clientY })
  }

  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      iconOnly
      onClick={handleToggle}
      aria-label={isDark ? '切换到浅色模式' : '切换到深色模式'}
      title={isDark ? '切换到浅色模式' : '切换到深色模式'}
    >
      {isDark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
    </Button>
  )
}
