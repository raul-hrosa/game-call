export type TokenResponse = { token: string; url: string }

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
