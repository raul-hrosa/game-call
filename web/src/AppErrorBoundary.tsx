import * as Sentry from '@sentry/react'
import type { ReactNode } from 'react'

function ErrorFallback() {
  return (
    <div className="join app-error" role="alert">
      <h1>Algo deu errado</h1>
      <p>Recarregue a página para tentar de novo.</p>
      <button type="button" onClick={() => window.location.reload()}>
        Recarregar
      </button>
    </div>
  )
}

// AppErrorBoundary mostra uma tela de erro simples quando a árvore quebra ao
// renderizar, e (com o Sentry iniciado) reporta o erro. Funciona sem o SDK.
export default function AppErrorBoundary({ children }: { children: ReactNode }) {
  return <Sentry.ErrorBoundary fallback={<ErrorFallback />}>{children}</Sentry.ErrorBoundary>
}
