import '@kanri/design-system/theme.css'
import '@kanri/app-shell/app-shell.css'
import './styles/desktop.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { DesktopDualWindowApp } from './App.tsx'

const container = document.getElementById('root')
if (container) {
  createRoot(container).render(
    <StrictMode>
      <DesktopDualWindowApp />
    </StrictMode>,
  )
}
