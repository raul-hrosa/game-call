import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ChatPanel from './ChatPanel'
import { avatarColor } from './avatar'

const playChat = vi.fn()
const dispatch = vi.fn()
const send = vi.fn()
let chatMessages: unknown[] = []

vi.mock('./sounds', () => ({ playChat: () => playChat() }))
vi.mock('@livekit/components-react', () => ({
  useChat: () => ({ chatMessages, send, isSending: false }),
  useLocalParticipant: () => ({ localParticipant: { identity: 'Eu-1' } }),
  useMaybeLayoutContext: () => ({ widget: { dispatch } }),
  ChatToggle: ({ children }: { children: React.ReactNode }) => <button>{children}</button>,
  ChatCloseIcon: () => <i />,
  formatChatMessageLinks: (m: string) => m,
}))

const fetchMock = vi.fn()
const history = [
  { id: 'h1', identity: 'Ana-1', name: 'Ana', message: 'mensagem antiga', at: 1_700_000_000_000 },
  { id: 'h2', identity: 'Eu-1', name: 'Eu', message: 'minha antiga', at: 1_700_000_060_000 },
]

function live(id: string, identity: string, message: string) {
  return { id, timestamp: Date.now(), message, from: { identity, name: identity.split('-')[0] } }
}

beforeEach(() => {
  chatMessages = []
  playChat.mockClear()
  dispatch.mockClear()
  send.mockReset()
  fetchMock.mockReset()
  fetchMock.mockImplementation(async (url: string) =>
    url.startsWith('/api/chat?') ? new Response(JSON.stringify({ messages: history }), { status: 200 }) : new Response(null, { status: 204 }),
  )
  vi.stubGlobal('fetch', fetchMock)
})

describe('ChatPanel', () => {
  it('mostra as mensagens anteriores do servidor ao abrir, sem tocar aviso', async () => {
    render(<ChatPanel token="tok" open />)
    expect(await screen.findByText('mensagem antiga')).toBeInTheDocument()
    expect(screen.getByText('minha antiga')).toBeInTheDocument()
    expect(playChat).not.toHaveBeenCalled()
    expect(fetchMock.mock.calls[0][1].headers.Authorization).toBe('Bearer tok')
  })

  it('as minhas ficam à direita (local) e as dos outros à esquerda (remote), cada uma na cor do avatar', async () => {
    render(<ChatPanel token="tok" open />)
    const theirs = (await screen.findByText('mensagem antiga')).closest('li')!
    const mine = screen.getByText('minha antiga').closest('li')!
    expect(theirs).toHaveAttribute('data-lk-message-origin', 'remote')
    expect(mine).toHaveAttribute('data-lk-message-origin', 'local')
    expect(theirs.style.getPropertyValue('--chat-color')).toBe(avatarColor('Ana-1'))
    expect(mine.style.getPropertyValue('--chat-color')).toBe(avatarColor('Eu-1'))
    expect(theirs).toHaveTextContent('Ana') // o nome de quem escreveu
    expect(mine).not.toHaveTextContent('Eu') // as minhas não repetem o meu nome
  })

  it('mensagem ao vivo de outra pessoa toca o aviso e, com o chat fechado, conta no selo', async () => {
    const { rerender } = render(<ChatPanel token="tok" open={false} />)
    chatMessages = [live('l1', 'Beto-2', 'oi!')]
    rerender(<ChatPanel token="tok" open={false} />)
    expect(await screen.findByText('oi!')).toBeInTheDocument()
    expect(playChat).toHaveBeenCalledTimes(1)
    expect(dispatch).toHaveBeenLastCalledWith({ msg: 'unread_msg', count: 1 })
    chatMessages = [...chatMessages, live('l2', 'Beto-2', 'tudo bem?')]
    rerender(<ChatPanel token="tok" open={false} />)
    expect(dispatch).toHaveBeenLastCalledWith({ msg: 'unread_msg', count: 2 })
  })

  it('com o chat aberto toca o aviso mas não mexe no selo', async () => {
    const { rerender } = render(<ChatPanel token="tok" open />)
    chatMessages = [live('l1', 'Beto-2', 'oi!')]
    rerender(<ChatPanel token="tok" open />)
    expect(playChat).toHaveBeenCalledTimes(1)
    expect(dispatch).not.toHaveBeenCalled()
  })

  it('mensagem minha não toca aviso', () => {
    const { rerender } = render(<ChatPanel token="tok" open />)
    chatMessages = [live('l1', 'Eu-1', 'falei')]
    rerender(<ChatPanel token="tok" open />)
    expect(playChat).not.toHaveBeenCalled()
  })

  it('mensagem que chegou ao vivo e já está no histórico aparece uma vez só', async () => {
    chatMessages = [live('h1', 'Ana-1', 'mensagem antiga')]
    render(<ChatPanel token="tok" open />)
    await screen.findByText('minha antiga')
    expect(screen.getAllByText('mensagem antiga')).toHaveLength(1)
  })

  it('enviar manda pelo LiveKit e guarda no servidor', async () => {
    send.mockResolvedValue({ id: 'novo1' })
    render(<ChatPanel token="tok" open />)
    await userEvent.type(screen.getByLabelText('Mensagem'), '  olá pessoal ')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    expect(send).toHaveBeenCalledWith('olá pessoal')
    await act(async () => {})
    const post = fetchMock.mock.calls.find((c) => c[0] === '/api/chat' && c[1]?.method === 'POST')!
    expect(JSON.parse(post[1].body)).toEqual({ id: 'novo1', message: 'olá pessoal' })
    expect(screen.getByLabelText('Mensagem')).toHaveValue('')
  })

  it('mensagem vazia não envia', async () => {
    render(<ChatPanel token="tok" open />)
    await userEvent.type(screen.getByLabelText('Mensagem'), '   ')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    expect(send).not.toHaveBeenCalled()
  })

  it('se o histórico falhar, o chat abre vazio e funciona', async () => {
    fetchMock.mockRejectedValue(new TypeError('rede'))
    render(<ChatPanel token="tok" open />)
    expect(await screen.findByLabelText('Mensagem')).toBeInTheDocument()
    expect(screen.queryByText('mensagem antiga')).not.toBeInTheDocument()
  })
})
