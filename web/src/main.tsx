import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import 'oink-ui/styles.css'
import { OinkProvider, Toaster } from 'oink-ui'
import './index.css'
import { App } from './App'
import { ErrorBoundary } from './components/ErrorBoundary'
import { I18nProvider, useI18n } from './i18n'

if ('serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    void navigator.serviceWorker.register('/sw.js').catch(() => {
      // PWA shell caching is best-effort only.
    })
  })
}

function Root() {
  const { lang } = useI18n()
  return (
    <OinkProvider
      defaultTheme="system"
      defaultAccent="#4B6B8A"
      storageKey="pharos_oink_ui"
      locale={lang === 'en' ? 'en-US' : 'zh-CN'}
    >
      <ErrorBoundary>
        <App />
      </ErrorBoundary>
      <Toaster position="bottom-right" />
    </OinkProvider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nProvider>
      <Root />
    </I18nProvider>
  </StrictMode>,
)
