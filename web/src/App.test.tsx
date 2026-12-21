import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'

vi.mock('@livekit/components-react', () => ({
  PreJoin: ({ onSubmit }: { onSubmit: (c: unknown) => void }) => (
    <button
      onClick={() =>
        onSubmit({ username: 'Rafa', videoEnabled: false, audioEnabled: true, videoDeviceId: '', audioDeviceId: '' })
      }
    >
      Entrar
    </button>
  ),
  LiveKitRoom: ({ onDisconnected }: { onDisconnected: () => void }) => (
    <div data-testid="room">
      <button onClick={onDisconnected}>sair</button>
    </div>
  ),
  VideoConference: () => null,
}))

const mockedFetch = vi.fn()

function respond(status: number, body: unknown = {}) {
  mockedFetch.mockImplementation(async () => new Response(JSON.stringify(body), { status }))
}

beforeEach(() => {
  mockedFetch.mockReset()
  vi.stubGlobal('fetch', mockedFetch)
})
afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  it('/admin/ (com a barra final) também abre a área do administrador', () => {
    window.history.pushState({}, '', '/admin/')
    try {
      render(<App />)
      expect(screen.getByLabelText('Senha de administrador')).toBeInTheDocument()
    } finally {
      window.history.pushState({}, '', '/')
    }
  })

  it('entra na sala com a senha correta', async () => {
    respond(200, { token: 't', url: 'wss://x' })
    render(<App />)
    await userEvent.type(screen.getByLabelText('Senha da sala'), 'segredo')
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByTestId('room')).toBeInTheDocument()
    expect(JSON.parse(mockedFetch.mock.calls[0][1].body)).toEqual({ name: 'Rafa', password: 'segredo' })
  })

  it('senha errada mostra o erro e mantém o PreJoin montado', async () => {
    respond(401)
    render(<App />)
    await userEvent.type(screen.getByLabelText('Senha da sala'), 'errada')
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByText('Senha incorreta.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Entrar' })).toBeInTheDocument()
    expect(screen.getByLabelText('Senha da sala')).toHaveValue('errada')
    expect(screen.queryByTestId('room')).not.toBeInTheDocument()
  })

  it('senha vazia não chama a API', async () => {
    render(<App />)
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByText('Digite a senha da sala.')).toBeInTheDocument()
    expect(mockedFetch).not.toHaveBeenCalled()
  })

  it('ao desconectar volta para a entrada', async () => {
    respond(200, { token: 't', url: 'wss://x' })
    render(<App />)
    await userEvent.type(screen.getByLabelText('Senha da sala'), 'segredo')
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    await userEvent.click(await screen.findByRole('button', { name: 'sair' }))
    expect(screen.getByLabelText('Senha da sala')).toBeInTheDocument()
    expect(screen.queryByTestId('room')).not.toBeInTheDocument()
  })

  it('em /admin mostra o login do administrador em vez da entrada da sala', () => {
    window.history.pushState({}, '', '/admin')
    try {
      render(<App />)
      expect(screen.getByLabelText('Senha de administrador')).toBeInTheDocument()
      expect(screen.queryByLabelText('Senha da sala')).not.toBeInTheDocument()
    } finally {
      window.history.pushState({}, '', '/')
    }
  })
})
