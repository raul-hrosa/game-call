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
 * Relata eventos da chamada ao backend. Usa o token da sala como credencial e
 * nunca lança: falhar aqui não pode atrapalhar a conversa.
 */
export async function sendEvents(token: string, events: ClientEvent[]): Promise<void> {
  try {
    await fetch(`${base}/api/events`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ events }),
      keepalive: true,
    })
  } catch {
    // sem rede: o evento se perde, e tudo bem
  }
}
