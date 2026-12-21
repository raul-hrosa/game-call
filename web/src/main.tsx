import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './theme.css'
import App from './App.tsx'
import AppErrorBoundary from './AppErrorBoundary.tsx'
import { initErrorReporting } from './errorReporting.ts'

initErrorReporting(import.meta.env.VITE_SENTRY_DSN, import.meta.env.MODE)

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AppErrorBoundary>
      <App />
    </AppErrorBoundary>
  </StrictMode>,
)
