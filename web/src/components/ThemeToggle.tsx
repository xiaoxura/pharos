import type { MouseEvent } from 'react'
import { Moon, Sun } from 'lucide-react'
import { Button, useOink } from 'oink-ui'
import { useI18n } from '../i18n'

export function ThemeToggle() {
  const { resolvedTheme, setTheme } = useOink()
  const { t } = useI18n()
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
      aria-label={isDark ? t('切换到浅色模式') : t('切换到深色模式')}
      title={isDark ? t('切换到浅色模式') : t('切换到深色模式')}
    >
      {isDark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
    </Button>
  )
}
