import {
  ChatCloseIcon,
  ChatToggle,
  formatChatMessageLinks,
  useChat,
  useLocalParticipant,
  useMaybeLayoutContext,
} from '@livekit/components-react'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { fetchChatHistory, postChatMessage, type ChatHistoryItem } from './api'
import { avatarColor } from './avatar'
import { mergeLines, type ChatLine } from './chatLines'
import { playChat } from './sounds'

const MAX_LENGTH = 2000

const fmtTime = (at: number) => new Date(at).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })

type Props = {
  /** token de sala: é a credencial para ler e gravar o histórico no servidor */
  token: string
  open: boolean
}

/**
 * Chat de texto da sala. As mensagens viajam pelo LiveKit (só chegam a quem está
 * na sala); cada remetente também as guarda no servidor, e quem entra depois lê
 * essas anteriores logo ao abrir a sala. Cada balão e nome usam a cor do avatar
 * de quem escreveu. Mensagens novas de outras pessoas tocam um aviso e, com o
 * chat fechado, somam no selo do botão.
 */
export default function ChatPanel({ token, open }: Props) {
  const { chatMessages, send, isSending } = useChat()
  const { localParticipant } = useLocalParticipant()
  const layout = useMaybeLayoutContext()
  const [history, setHistory] = useState<ChatLine[]>([])
  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const seen = useRef(new Set<string>())
  const unread = useRef(0)
  const myIdentity = localParticipant?.identity

  useEffect(() => {
    let cancelled = false
    void fetchChatHistory(token).then((items: ChatHistoryItem[]) => {
      if (!cancelled) setHistory(items.map((i) => ({ ...i })))
    })
    return () => {
      cancelled = true
    }
  }, [token])

  const live = useMemo<ChatLine[]>(
    () =>
      chatMessages.map((m) => ({
        id: m.id ?? `${m.timestamp}|${m.from?.identity ?? ''}`,
        identity: m.from?.identity ?? '',
        name: m.from?.name || m.from?.identity || '',
        message: m.message,
        at: m.timestamp,
      })),
    [chatMessages],
  )
  const lines = useMemo(() => mergeLines(history, live), [history, live])

  // Aviso das mensagens novas de outras pessoas (as ao vivo; o histórico nunca avisa).
  const dispatch = layout?.widget.dispatch
  useEffect(() => {
    let fresh = 0
    for (const l of live) {
      if (seen.current.has(l.id)) continue
      seen.current.add(l.id)
      if (l.identity !== myIdentity) fresh++
    }
    if (fresh === 0) return
    playChat()
    if (!open) {
      unread.current += fresh
      dispatch?.({ msg: 'unread_msg', count: unread.current })
    }
  }, [live, myIdentity, open, dispatch])

  useEffect(() => {
    if (open) unread.current = 0 // o LiveKit zera o selo ao abrir
  }, [open])

  useEffect(() => {
    const list = listRef.current
    if (list) list.scrollTop = list.scrollHeight
  }, [lines.length, open])

  async function submit(e: FormEvent) {
    e.preventDefault()
    const input = inputRef.current
    const text = input?.value.trim()
    if (!input || !text) return
    const sent = await send(text)
    input.value = ''
    input.focus()
    if (sent?.id) void postChatMessage(token, sent.id, text)
  }

  return (
    <div className="lk-chat" style={{ display: open ? 'grid' : 'none' }}>
      <div className="lk-chat-header">
        Mensagens
        <ChatToggle className="lk-close-button" aria-label="Fechar chat">
          <ChatCloseIcon />
        </ChatToggle>
      </div>
      <ul className="lk-list lk-chat-messages" ref={listRef}>
        {lines.map((l) => {
          const mine = l.identity === myIdentity
          return (
            <li
              key={l.id}
              className="lk-chat-entry"
              data-lk-message-origin={mine ? 'local' : 'remote'}
              // a cor de quem escreveu, a mesma do avatar dele (ver .lk-chat-entry no CSS)
              style={{ '--chat-color': avatarColor(l.identity) } as React.CSSProperties}
            >
              <span className="lk-meta-data">
                {!mine && <strong className="lk-participant-name">{l.name}</strong>}
                <span className="lk-timestamp">{fmtTime(l.at)}</span>
              </span>
              <span className="lk-message-body">{formatChatMessageLinks(l.message)}</span>
            </li>
          )
        })}
      </ul>
      <form className="lk-chat-form" onSubmit={(e) => void submit(e)}>
        <input
          className="lk-form-control lk-chat-form-input"
          ref={inputRef}
          type="text"
          maxLength={MAX_LENGTH}
          disabled={isSending}
          placeholder="Digite uma mensagem..."
          aria-label="Mensagem"
          onInput={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
          onKeyUp={(e) => e.stopPropagation()}
        />
        <button type="submit" className="lk-button lk-chat-form-button" disabled={isSending}>
          Enviar
        </button>
      </form>
    </div>
  )
}
