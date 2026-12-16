import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import 'oink-ui/styles.css'
import { OinkProvider, Toaster } from 'oink-ui'
import './index.css'
import { App } from './App'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <OinkProvider
      defaultTheme="system"
      defaultAccent="#4B6B8A"
      storageKey="pharos_oink_ui"
      locale="zh-CN"
    >
      <App />
      <Toaster position="bottom-right" />
    </OinkProvider>
  </StrictMode>,
)
