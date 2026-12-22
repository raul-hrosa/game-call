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
  403: 'Esta sala está fechada.',
  404: 'Sala não encontrada.',
  409: 'A sala está cheia.',
  429: 'Muitas tentativas. Aguarde um minuto.',
}

export type RoomInfo = { name: string; open: boolean }

/** Nome e estado da sala do link (/r/<código>). 404 = o link não existe (mais). */
export async function fetchRoomInfo(slug: string): Promise<RoomInfo> {
  let res: Response
  try {
    res = await fetch(`${base}/api/rooms/${encodeURIComponent(slug)}`)
  } catch {
    throw new ApiError(0, 'Não foi possível falar com o servidor.')
  }
  if (!res.ok) throw new ApiError(res.status, messages[res.status] ?? 'Erro no servidor. Tente de novo.')
  return (await res.json()) as RoomInfo
}

export async function fetchToken(room: string, name: string, password: string): Promise<TokenResponse> {
  let res: Response
  try {
    res = await fetch(`${base}/api/token`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ room, name, password }),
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
  room: string // código (slug) da sala; vazio nas sessões anteriores às salas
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
  if (res.status === 204) return null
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
  room: string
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
      room: s.room ?? '',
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

export type AdminRoom = {
  slug: string
  name: string
  maxParticipants: number // 0 = sem limite
  open: boolean
  createdAt: Date
  active: number // pessoas na chamada agora (sessões abertas)
}

type RoomJSON = {
  slug: string
  name: string
  max_participants: number
  open: boolean
  created_at: number
  active: number
}

const toRoom = (r: RoomJSON): AdminRoom => ({
  slug: r.slug,
  name: r.name,
  maxParticipants: r.max_participants,
  open: r.open,
  createdAt: new Date(r.created_at),
  active: r.active,
})

const jsonInit = (method: string, token: string, body?: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
  body: body === undefined ? undefined : JSON.stringify(body),
})

export async function fetchAdminRooms(token: string): Promise<AdminRoom[]> {
  const body = (await adminCall('/api/admin/rooms', bearer(token), EXPIRED)) as { rooms: RoomJSON[] }
  return body.rooms.map(toRoom)
}

export type NewRoom = { name: string; password: string; slug?: string; maxParticipants: number }

export async function createAdminRoom(token: string, room: NewRoom): Promise<AdminRoom> {
  const body = await adminCall(
    '/api/admin/rooms',
    jsonInit('POST', token, {
      name: room.name,
      password: room.password,
      slug: room.slug || undefined,
      max_participants: room.maxParticipants,
    }),
    EXPIRED,
  )
  return toRoom(body as RoomJSON)
}

export type RoomChanges = { name?: string; password?: string; maxParticipants?: number; open?: boolean }

export async function updateAdminRoom(token: string, slug: string, changes: RoomChanges): Promise<AdminRoom> {
  const body = await adminCall(
    `/api/admin/rooms/${encodeURIComponent(slug)}`,
    jsonInit('PATCH', token, {
      name: changes.name,
      password: changes.password,
      max_participants: changes.maxParticipants,
      open: changes.open,
    }),
    EXPIRED,
  )
  return toRoom(body as RoomJSON)
}

/** Fecha a sala (ninguém novo entra) e derruba quem está nela. */
export async function endAdminRoom(token: string, slug: string): Promise<AdminRoom> {
  const body = await adminCall(`/api/admin/rooms/${encodeURIComponent(slug)}/end`, jsonInit('POST', token), EXPIRED)
  return toRoom(body as RoomJSON)
}

export async function deleteAdminRoom(token: string, slug: string): Promise<void> {
  await adminCall(`/api/admin/rooms/${encodeURIComponent(slug)}`, jsonInit('DELETE', token), EXPIRED)
}

export type ChatHistoryItem = { id: string; identity: string; name: string; message: string; at: number }

/** Mensagens anteriores do chat da sala do token, da mais antiga para a mais nova. Nunca lança: sem histórico, o chat só começa vazio. */
export async function fetchChatHistory(token: string): Promise<ChatHistoryItem[]> {
  try {
    const res = await fetch(`${base}/api/chat?limit=100`, { headers: { Authorization: `Bearer ${token}` } })
    if (!res.ok) return []
    const body = (await res.json()) as { messages?: ChatHistoryItem[] }
    return body.messages ?? []
  } catch {
    return []
  }
}

/** Guarda no servidor uma mensagem já enviada pelo LiveKit, para quem entrar depois a ver. Nunca lança. */
export async function postChatMessage(token: string, id: string, message: string): Promise<void> {
  try {
    await fetch(`${base}/api/chat`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ id, message }),
    })
  } catch {
    // a mensagem já chegou a quem está na sala; só o histórico perde esta
  }
}
