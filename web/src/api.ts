export type TokenResponse = { token: string; url: string }

export type ClientEvent = {
  id: string
  type: 'reconnecting' | 'reconnected' | 'connection_quality' | 'media_error' | 'device_changed'
  at: number // ms Unix, relógio do navegador
  detail?: Record<string, string>
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

const base = import.meta.env.VITE_API_URL ?? ''

const messages: Record<number, string> = {
  400: 'Confira o nome informado.',
  401: 'Senha incorreta.',
  429: 'Muitas tentativas. Aguarde um minuto.',
}

export async function fetchToken(name: string, password: string): Promise<TokenResponse> {
  let res: Response
  try {
    res = await fetch(`${base}/api/token`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, password }),
    })
  } catch {
    throw new ApiError(0, 'Não foi possível falar com o servidor.')
  }
  if (!res.ok) {
    throw new ApiError(res.status, messages[res.status] ?? 'Erro no servidor. Tente de novo.')
  }
  return (await res.json()) as TokenResponse
}

/**
 * Relata eventos da chamada ao backend, com o token da sala como credencial.
 * Nunca lança. Devolve true se não adianta reenviar (entregue, ou recusado com
 * 4xx) e false se vale tentar de novo (rede fora, 5xx, 429).
 */
export async function sendEvents(token: string, events: ClientEvent[]): Promise<boolean> {
  try {
    const res = await fetch(`${base}/api/events`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ events }),
      keepalive: true,
    })
    return !(res.status >= 500 || res.status === 429)
  } catch {
    return false
  }
}

export type AdminSession = {
  id: number
  name: string
  identity: string
  joinedAt: Date
  leftAt: Date | null // null = em andamento
  endReason: string // 'left' | 'aborted' | 'timeout' | 'reconciled' | ''
  reconnects: number
  mediaErrors: number
}

export type AdminEvent = { type: string; at: Date; detail: Record<string, string> }

const EXPIRED = 'Sessão expirada. Entre de novo.'

async function adminCall(path: string, init: RequestInit, unauthorized: string): Promise<unknown> {
  let res: Response
  try {
    res = await fetch(`${base}${path}`, init)
  } catch {
    throw new ApiError(0, 'Não foi possível falar com o servidor.')
  }
  if (!res.ok) {
    const msg = res.status === 401 ? unauthorized : (messages[res.status] ?? 'Erro no servidor. Tente de novo.')
    throw new ApiError(res.status, msg)
  }
  return res.json()
}

const bearer = (token: string) => ({ headers: { Authorization: `Bearer ${token}` } })

export async function adminLogin(password: string): Promise<string> {
  const body = (await adminCall(
    '/api/admin/login',
    { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ password }) },
    'Senha incorreta.',
  )) as { token: string }
  return body.token
}

type SessionJSON = {
  id: number
  name: string
  identity: string
  joined_at: number
  left_at: number | null
  end_reason: string
  reconnects: number
  media_errors: number
}

export async function fetchAdminSessions(
  token: string,
  before?: number,
): Promise<{ sessions: AdminSession[]; nextBefore: number | null }> {
  const query = before ? `?before=${before}` : ''
  const body = (await adminCall(`/api/admin/sessions${query}`, bearer(token), EXPIRED)) as {
    sessions: SessionJSON[]
    next_before: number | null
  }
  return {
    nextBefore: body.next_before,
    sessions: body.sessions.map((s) => ({
      id: s.id,
      name: s.name,
      identity: s.identity,
      joinedAt: new Date(s.joined_at),
      leftAt: s.left_at === null ? null : new Date(s.left_at),
      endReason: s.end_reason,
      reconnects: s.reconnects,
      mediaErrors: s.media_errors,
    })),
  }
}

export async function fetchAdminSessionEvents(token: string, id: number): Promise<AdminEvent[]> {
  const body = (await adminCall(`/api/admin/sessions/${id}/events`, bearer(token), EXPIRED)) as {
    events: { type: string; at: number; detail: Record<string, string> }[]
  }
  return body.events.map((e) => ({ type: e.type, at: new Date(e.at), detail: e.detail ?? {} }))
}
