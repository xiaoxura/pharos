import { Languages } from 'lucide-react'
import { Button } from 'oink-ui'
import { useI18n } from '../i18n'

export function LangToggle() {
  const { lang, toggleLang, t } = useI18n()
  const label = lang === 'zh' ? 'Switch to English' : '切换到中文'
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      iconOnly
      onClick={toggleLang}
      title={label}
      aria-label={t('语言')}
    >
      <Languages className="w-3.5 h-3.5" />
    </Button>
  )
}
