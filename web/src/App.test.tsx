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

/** responde ao /api/token com (status, body); a sala "sala" existe e está aberta. */
function respond(status: number, body: unknown = {}) {
  mockedFetch.mockImplementation(async (url: string) =>
    url.startsWith('/api/rooms/')
      ? url.endsWith('/sala')
        ? new Response(JSON.stringify({ name: 'Jogatina', open: true }), { status: 200 })
        : new Response('{}', { status: 404 })
      : new Response(JSON.stringify(body), { status }),
  )
}

beforeEach(() => {
  mockedFetch.mockReset()
  vi.stubGlobal('fetch', mockedFetch)
  respond(200)
  window.history.pushState({}, '', '/r/sala')
})
afterEach(() => {
  vi.unstubAllGlobals()
  window.history.pushState({}, '', '/')
})

/** espera a página de entrada (o nome da sala vem da API). */
const joinPage = () => screen.findByLabelText('Senha da sala')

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
    await userEvent.type(await joinPage(), 'segredo')
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByTestId('room')).toBeInTheDocument()
    const tokenCall = mockedFetch.mock.calls.find((c) => c[0] === '/api/token')
    expect(JSON.parse(tokenCall![1].body)).toEqual({ room: 'sala', name: 'Rafa', password: 'segredo' })
  })

  it('senha errada mostra o erro e mantém o PreJoin montado', async () => {
    respond(401)
    render(<App />)
    await userEvent.type(await joinPage(), 'errada')
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByText('Senha incorreta.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Entrar' })).toBeInTheDocument()
    expect(screen.getByLabelText('Senha da sala')).toHaveValue('errada')
    expect(screen.queryByTestId('room')).not.toBeInTheDocument()
  })

  it('senha vazia não pede o token', async () => {
    render(<App />)
    await joinPage()
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByText('Digite a senha da sala.')).toBeInTheDocument()
    expect(mockedFetch.mock.calls.some((c) => c[0] === '/api/token')).toBe(false)
  })

  it('mostra o nome da sala do link', async () => {
    render(<App />)
    expect(await screen.findByRole('heading', { name: 'Jogatina' })).toBeInTheDocument()
  })

  it('link de sala que não existe mostra o erro e não pede senha', async () => {
    window.history.pushState({}, '', '/r/nao-existe')
    render(<App />)
    expect(await screen.findByText('Sala não encontrada.')).toBeInTheDocument()
    expect(screen.queryByLabelText('Senha da sala')).not.toBeInTheDocument()
  })

  it('sem link de sala pede para usar o link', () => {
    window.history.pushState({}, '', '/')
    render(<App />)
    expect(screen.getByText(/use o link da sala/i)).toBeInTheDocument()
    expect(screen.queryByLabelText('Senha da sala')).not.toBeInTheDocument()
  })

  it('sala fechada avisa na entrada', async () => {
    mockedFetch.mockImplementation(async () => new Response(JSON.stringify({ name: 'Jogatina', open: false }), { status: 200 }))
    render(<App />)
    expect(await screen.findByText('Esta sala está fechada no momento.')).toBeInTheDocument()
  })

  it('ao desconectar volta para a entrada', async () => {
    respond(200, { token: 't', url: 'wss://x' })
    render(<App />)
    await userEvent.type(await joinPage(), 'segredo')
    await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    await userEvent.click(await screen.findByRole('button', { name: 'sair' }))
    expect(await joinPage()).toBeInTheDocument()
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
