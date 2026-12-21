import * as Sentry from '@sentry/react'

let started = false

// Nomes dos erros de getUserMedia: permissão negada, sem dispositivo, em uso e
// restrição impossível. (MediaDeviceFailure.getFailure não serve: devolve
// "Other" para qualquer Error com nome, e isso engoliria bugs de verdade.)
const DEVICE_ERROR_NAMES = new Set([
  'NotAllowedError',
  'PermissionDeniedError',
  'NotFoundError',
  'DevicesNotFoundError',
  'NotReadableError',
  'TrackStartError',
  'OverconstrainedError',
])

function isDeviceError(err: unknown): boolean {
  return typeof err === 'object' && err !== null && DEVICE_ERROR_NAMES.has((err as { name?: string }).name ?? '')
}

type Scrubbable = {
  request?: {
    url?: string
    headers?: Record<string, string>
    query_string?: unknown
    cookies?: unknown
    data?: unknown
  }
  user?: unknown
}

const SENSITIVE_HEADERS = /^(authorization|cookie|set-cookie)$/i

// scrubEvent tira do evento tudo que possa identificar alguém ou carregar
// segredos: query e fragmento da URL, cookies, corpo, cabeçalhos de autorização
// e o usuário.
export function scrubEvent<T extends Scrubbable>(event: T): T {
  const req = event.request
  if (req) {
    if (req.url) req.url = req.url.split('#')[0].split('?')[0]
    delete req.query_string
    delete req.cookies
    delete req.data
    if (req.headers) {
      for (const k of Object.keys(req.headers)) {
        if (SENSITIVE_HEADERS.test(k)) delete req.headers[k]
      }
    }
  }
  delete event.user
  return event
}

// initErrorReporting inicia o Sentry. Sem DSN não inicia nada (nenhum tráfego).
// A privacidade é explícita, sem depender do padrão do SDK: nada de usuário,
// cookies, cabeçalhos, corpos nem query; sem tracing, sem replay (é um app de
// videochamada) e sem migalhas de pão, que registrariam cliques e textos.
export function initErrorReporting(dsn: string | undefined, mode: string): boolean {
  if (!dsn || !dsn.trim()) return false
  Sentry.init({
    dsn: dsn.trim(),
    environment: mode,
    dataCollection: {
      userInfo: false,
      cookies: false,
      httpHeaders: false,
      httpBodies: [],
      urlQueryParams: false,
    },
    beforeSend: scrubEvent,
    beforeBreadcrumb: () => null,
  })
  started = true
  return true
}

// reportError envia um erro já tratado pelo app (por exemplo, falha de conexão
// do LiveKit). Sem o SDK iniciado não faz nada. Erros de câmera e microfone
// (permissão negada, sem dispositivo, em uso) não são bugs: ficam só no
// histórico do admin, não no Sentry.
export function reportError(err: unknown): void {
  if (!started) return
  if (isDeviceError(err)) return
  Sentry.captureException(err)
}
