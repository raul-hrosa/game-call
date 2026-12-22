import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AdminPage from './AdminPage'

const T0 = 1_700_000_000_000

type Sess = {
  id: number
  name: string
  room: string
  identity: string
  joined_at: number
  left_at: number | null
  end_reason: string
  reconnects: number
  media_errors: number
}

const sess = (id: number, over: Partial<Sess> = {}): Sess => ({
  id, name: `p${id}`, room: '', identity: `p${id}-x`, joined_at: T0, left_at: null, end_reason: '', reconnects: 0, media_errors: 0, ...over,
})

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status })

const mockedFetch = vi.fn()
beforeEach(() => {
  mockedFetch.mockReset()
  vi.stubGlobal('fetch', mockedFetch)
})
afterEach(() => vi.unstubAllGlobals())

/** roteia o fetch simulado por método + caminho (sem a query). */
function route(handlers: Record<string, (url: string, init?: RequestInit) => Response>) {
  handlers = { 'GET /api/admin/rooms': () => json(200, { rooms: [] }), ...handlers }
  mockedFetch.mockImplementation(async (url: string, init?: RequestInit) => {
    const key = `${init?.method ?? 'GET'} ${url.split('?')[0]}`
    const h = handlers[key]
    if (!h) throw new Error(`fetch inesperado: ${key}`)
    return h(url, init)
  })
}

async function login(password = 'senha-admin') {
  await userEvent.type(screen.getByLabelText('Senha de administrador'), password)
  await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
}

describe('AdminPage', () => {
  it('senha errada mostra o erro e continua no login', async () => {
    route({ 'POST /api/admin/login': () => json(401, { error: 'x' }) })
    render(<AdminPage />)
    await login('errada')
    expect(await screen.findByText('Senha incorreta.')).toBeInTheDocument()
    expect(screen.getByLabelText('Senha de administrador')).toBeInTheDocument()
  })

  it('login ok lista as sessões: aberta "em andamento", fechada com duração e motivo', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 'tok-admin' }),
      'GET /api/admin/sessions': () =>
        json(200, {
          sessions: [
            sess(2, { name: 'Ana' }),
            sess(1, { name: 'Rafa', left_at: T0 + 45_000, end_reason: 'left', reconnects: 2, media_errors: 1 }),
          ],
          next_before: null,
        }),
    })
    render(<AdminPage />)
    await login()
    const ana = (await screen.findByText('Ana')).closest('tr')!
    expect(within(ana).getByText('em andamento')).toBeInTheDocument()
    const rafa = screen.getByText('Rafa').closest('tr')!
    expect(within(rafa).getByText('45 s')).toBeInTheDocument()
    expect(within(rafa).getByText('Saiu')).toBeInTheDocument()
    expect(mockedFetch.mock.calls[1][1].headers.Authorization).toBe('Bearer tok-admin')
  })

  it('sessão reconciliada aparece como saída estimada', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 'tok-admin' }),
      'GET /api/admin/sessions': () =>
        json(200, {
          sessions: [sess(1, { name: 'Bia', left_at: T0 + 90_000, end_reason: 'reconciled' })],
          next_before: null,
        }),
    })
    render(<AdminPage />)
    await login()
    const bia = (await screen.findByText('Bia')).closest('tr')!
    expect(within(bia).getByText('Saiu (estimado)')).toBeInTheDocument()
  })

  it('Atualizar recarrega a lista desde a primeira página', async () => {
    let calls = 0
    route({
      'POST /api/admin/login': () => json(200, { token: 'tok-admin' }),
      'GET /api/admin/sessions': () => {
        calls++
        return json(200, {
          sessions: calls === 1 ? [sess(1, { name: 'Ana' })] : [sess(2, { name: 'Caio' }), sess(1, { name: 'Ana' })],
          next_before: null,
        })
      },
    })
    render(<AdminPage />)
    await login()
    await screen.findByText('Ana')
    expect(screen.queryByText('Caio')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Atualizar' }))
    expect(await screen.findByText('Caio')).toBeInTheDocument()
    expect(screen.getAllByText('Ana')).toHaveLength(1) // recarregou, não acrescentou
  })

  it('nome com HTML aparece como texto, sem criar elementos', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 't' }),
      'GET /api/admin/sessions': () =>
        json(200, { sessions: [sess(1, { name: '<img src=x onerror=alert(1)>' })], next_before: null }),
    })
    const { container } = render(<AdminPage />)
    await login()
    expect(await screen.findByText('<img src=x onerror=alert(1)>')).toBeInTheDocument()
    expect(container.querySelector('img')).toBeNull()
  })

  it('clicar numa sessão abre a linha do tempo dos eventos', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 't' }),
      'GET /api/admin/sessions': () => json(200, { sessions: [sess(7, { name: 'Rafa' })], next_before: null }),
      'GET /api/admin/sessions/7/events': () =>
        json(200, {
          events: [
            { type: 'reconnecting', at: T0 + 1000, detail: {} },
            { type: 'media_error', at: T0 + 2000, detail: { kind: 'audioinput', reason: 'PermissionDenied' } },
          ],
        }),
    })
    render(<AdminPage />)
    await login()
    await userEvent.click(await screen.findByRole('button', { name: 'Rafa' }))
    expect(await screen.findByText('Conexão caiu, tentando reconectar')).toBeInTheDocument()
    expect(screen.getByText('Erro de microfone: permissão negada')).toBeInTheDocument()
  })

  it('"Carregar mais" usa next_before e acrescenta à lista', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 't' }),
      'GET /api/admin/sessions': (url) =>
        url.includes('before=2')
          ? json(200, { sessions: [sess(1, { name: 'Velha' })], next_before: null })
          : json(200, { sessions: [sess(3, { name: 'Nova' }), sess(2, { name: 'Meio' })], next_before: 2 }),
    })
    render(<AdminPage />)
    await login()
    await userEvent.click(await screen.findByRole('button', { name: 'Carregar mais' }))
    expect(await screen.findByText('Velha')).toBeInTheDocument()
    expect(screen.getByText('Nova')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Carregar mais' })).not.toBeInTheDocument()
  })

  it('401 na lista volta para o login com aviso', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 't' }),
      'GET /api/admin/sessions': () => json(401, { error: 'x' }),
    })
    render(<AdminPage />)
    await login()
    await waitFor(() => expect(screen.getByText('Sessão expirada. Entre de novo.')).toBeInTheDocument())
    expect(screen.getByLabelText('Senha de administrador')).toBeInTheDocument()
  })

  it('"Sair" volta ao login e esquece o token', async () => {
    route({
      'POST /api/admin/login': () => json(200, { token: 't' }),
      'GET /api/admin/sessions': () => json(200, { sessions: [], next_before: null }),
    })
    render(<AdminPage />)
    await login()
    await userEvent.click(await screen.findByRole('button', { name: 'Sair' }))
    expect(screen.getByLabelText('Senha de administrador')).toBeInTheDocument()
  })
})
