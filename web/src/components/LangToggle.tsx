import { Languages } from 'lucide-react'
import { Button } from 'oink-ui'
import { useI18n } from '../i18n'

export function LangToggle() {
  const { lang, toggleLang, t } = useI18n()
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      iconOnly
      onClick={toggleLang}
      title={t('语言')}
      aria-label={t('语言')}
    >
      <span className="inline-flex items-center gap-1 text-[11px] tabular">
        <Languages className="w-3.5 h-3.5" />
        <span className="hidden sm:inline">{lang === 'zh' ? '中' : 'EN'}</span>
      </span>
    </Button>
  )
}
