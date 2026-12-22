import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AdminPage from './AdminPage'

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status })

type RoomJSON = { slug: string; name: string; max_participants: number; open: boolean; created_at: number; active: number }
const room = (over: Partial<RoomJSON> = {}): RoomJSON => ({
  slug: 'abc123', name: 'Jogatina', max_participants: 0, open: true, created_at: 1_700_000_000_000, active: 2, ...over,
})

const mockedFetch = vi.fn()
let rooms: RoomJSON[]

/** Simula o backend: guarda as salas e responde às rotas de /api/admin. */
function backend() {
  mockedFetch.mockImplementation(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) : {}
    if (url === '/api/admin/login') return json(200, { token: 'tok' })
    if (url.startsWith('/api/admin/sessions')) return json(200, { sessions: [], next_before: null })
    if (url === '/api/admin/rooms' && method === 'GET') return json(200, { rooms })
    if (url === '/api/admin/rooms' && method === 'POST') {
      const created = room({ slug: body.slug || 'novo1234', name: body.name, max_participants: body.max_participants, active: 0 })
      rooms = [created, ...rooms]
      return json(201, created)
    }
    const m = /^\/api\/admin\/rooms\/([^/]+)(\/end)?$/.exec(url)
    if (m) {
      const i = rooms.findIndex((r) => r.slug === m[1])
      if (method === 'DELETE') {
        rooms.splice(i, 1)
        return new Response(null, { status: 204 })
      }
      if (m[2]) rooms[i] = { ...rooms[i], open: false }
      else rooms[i] = { ...rooms[i], ...(body.open !== undefined && { open: body.open }), ...(body.name && { name: body.name }) }
      return json(200, rooms[i])
    }
    throw new Error(`fetch inesperado: ${method} ${url}`)
  })
}

const calls = (method: string, url: string) =>
  mockedFetch.mock.calls.filter((c) => (c[1]?.method ?? 'GET') === method && c[0] === url)

async function openAdmin() {
  render(<AdminPage />)
  await userEvent.type(screen.getByLabelText('Senha de administrador'), 'senha-admin')
  await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
  await screen.findByRole('heading', { name: 'Salas' })
}

beforeEach(() => {
  rooms = [room()]
  mockedFetch.mockReset()
  backend()
  vi.stubGlobal('fetch', mockedFetch)
})
afterEach(() => vi.unstubAllGlobals())

describe('AdminRooms', () => {
  it('lista as salas com o link, quem está na chamada, o limite e o estado', async () => {
    await openAdmin()
    const row = (await screen.findByText('Jogatina')).closest('article')!
    expect(within(row).getByLabelText('Link de Jogatina')).toHaveValue(`${window.location.origin}/r/abc123`)
    expect(within(row).getByText('2')).toBeInTheDocument()
    expect(within(row).getByText('sem limite')).toBeInTheDocument()
    expect(within(row).getByText('Aberta')).toBeInTheDocument()
  })

  it('cria uma sala com nome, senha e limite e mostra o link novo', async () => {
    await openAdmin()
    const form = screen.getByRole('form', { name: 'Nova sala' })
    await userEvent.type(within(form).getByLabelText('Nome da sala'), 'Filmes')
    await userEvent.type(within(form).getByLabelText('Senha da sala'), 'segredo')
    await userEvent.clear(within(form).getByLabelText(/Limite de pessoas/))
    await userEvent.type(within(form).getByLabelText(/Limite de pessoas/), '5')
    await userEvent.click(within(form).getByRole('button', { name: 'Criar sala' }))

    expect(await screen.findByLabelText('Link de Filmes')).toHaveValue(`${window.location.origin}/r/novo1234`)
    expect(JSON.parse(calls('POST', '/api/admin/rooms')[0][1].body)).toMatchObject({
      name: 'Filmes', password: 'segredo', max_participants: 5,
    })
    expect(screen.getByRole('status')).toHaveTextContent('Sala "Filmes" criada')
  })

  it('não deixa criar sala com senha curta', async () => {
    await openAdmin()
    const form = screen.getByRole('form', { name: 'Nova sala' })
    await userEvent.type(within(form).getByLabelText('Nome da sala'), 'Filmes')
    await userEvent.type(within(form).getByLabelText('Senha da sala'), 'abc')
    expect(within(form).getByRole('button', { name: 'Criar sala' })).toBeDisabled()
  })

  it('fecha e reabre a sala', async () => {
    await openAdmin()
    await userEvent.click(await screen.findByRole('button', { name: 'Fechar Jogatina' }))
    expect(await screen.findByText('Fechada')).toBeInTheDocument()
    expect(JSON.parse(calls('PATCH', '/api/admin/rooms/abc123')[0][1].body)).toMatchObject({ open: false })
    await userEvent.click(screen.getByRole('button', { name: 'Abrir Jogatina' }))
    expect(await screen.findByText('Aberta')).toBeInTheDocument()
  })

  it('encerrar pede confirmação; só depois derruba e fecha a sala', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    await openAdmin()
    const btn = await screen.findByRole('button', { name: 'Encerrar Jogatina' })
    await userEvent.click(btn)
    expect(calls('POST', '/api/admin/rooms/abc123/end')).toHaveLength(0)
    await userEvent.click(btn)
    expect(await screen.findByText('Fechada')).toBeInTheDocument()
    expect(calls('POST', '/api/admin/rooms/abc123/end')).toHaveLength(1)
    confirm.mockRestore()
  })

  it('apagar pede confirmação e tira a sala da lista', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await openAdmin()
    await userEvent.click(await screen.findByRole('button', { name: 'Apagar Jogatina' }))
    expect(await screen.findByText(/Nenhuma sala criada ainda/)).toBeInTheDocument()
    expect(calls('DELETE', '/api/admin/rooms/abc123')).toHaveLength(1)
  })

  it('edita o nome e só manda a senha se foi digitada', async () => {
    await openAdmin()
    await userEvent.click(await screen.findByRole('button', { name: 'Editar Jogatina' }))
    const form = screen.getByRole('form', { name: 'Editar Jogatina' })
    await userEvent.clear(within(form).getByLabelText('Nome'))
    await userEvent.type(within(form).getByLabelText('Nome'), 'Cinema')
    await userEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    expect(await screen.findByText('Cinema')).toBeInTheDocument()
    const sent = JSON.parse(calls('PATCH', '/api/admin/rooms/abc123')[0][1].body)
    expect(sent.name).toBe('Cinema')
    expect(sent.password).toBeUndefined()
  })

  it('copia o link para a área de transferência', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    await openAdmin()
    await userEvent.click(await screen.findByRole('button', { name: 'Copiar link de Jogatina' }))
    expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/r/abc123`)
    expect(await screen.findByText('Copiado!')).toBeInTheDocument()
  })
})
