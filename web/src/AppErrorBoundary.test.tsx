import { render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AppErrorBoundary from './AppErrorBoundary'

function Quebrado(): never {
  throw new Error('quebrou ao renderizar')
}

describe('AppErrorBoundary', () => {
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
  })
  afterEach(() => vi.restoreAllMocks())

  it('mostra a tela de erro quando um filho lança, mesmo sem o Sentry iniciado', () => {
    render(
      <AppErrorBoundary>
        <Quebrado />
      </AppErrorBoundary>,
    )
    expect(screen.getByText(/algo deu errado/i)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /recarregar/i })).toBeInTheDocument()
  })

  it('sem erro mostra os filhos', () => {
    render(
      <AppErrorBoundary>
        <p>tudo certo</p>
      </AppErrorBoundary>,
    )
    expect(screen.getByText('tudo certo')).toBeInTheDocument()
    expect(screen.queryByText(/algo deu errado/i)).not.toBeInTheDocument()
  })
})
