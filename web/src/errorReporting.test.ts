import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@sentry/react', () => ({
  init: vi.fn(),
  captureException: vi.fn(),
}))

// O módulo guarda se o SDK foi iniciado; cada teste pega uma cópia nova dele
// (e do mock do Sentry) para um teste não vazar para o outro.
let Sentry: typeof import('@sentry/react')
let initErrorReporting: typeof import('./errorReporting').initErrorReporting
let reportError: typeof import('./errorReporting').reportError
let scrubEvent: typeof import('./errorReporting').scrubEvent

beforeEach(async () => {
  vi.resetModules()
  Sentry = await import('@sentry/react')
  ;({ initErrorReporting, reportError, scrubEvent } = await import('./errorReporting'))
})

describe('initErrorReporting', () => {
  it('sem DSN não inicia o SDK e devolve false', () => {
    expect(initErrorReporting(undefined, 'production')).toBe(false)
    expect(initErrorReporting('', 'production')).toBe(false)
    expect(initErrorReporting('   ', 'production')).toBe(false)
    expect(Sentry.init).not.toHaveBeenCalled()
  })

  it('com DSN inicia com a privacidade explícita', () => {
    expect(initErrorReporting('https://public@o1.ingest.sentry.io/2', 'production')).toBe(true)
    expect(Sentry.init).toHaveBeenCalledTimes(1)
    const opts = vi.mocked(Sentry.init).mock.calls[0][0] as Record<string, unknown>
    expect(opts.dsn).toBe('https://public@o1.ingest.sentry.io/2')
    expect(opts.environment).toBe('production')
    expect(opts.dataCollection).toEqual({
      userInfo: false,
      cookies: false,
      httpHeaders: false,
      httpBodies: [],
      urlQueryParams: false,
    })
    // sem tracing nem replay
    expect(opts.tracesSampleRate ?? 0).toBe(0)
    expect(opts.replaysSessionSampleRate ?? 0).toBe(0)
    expect(opts.replaysOnErrorSampleRate ?? 0).toBe(0)
    expect(JSON.stringify(opts.integrations ?? [])).not.toMatch(/replay|tracing/i)
    // o beforeSend é a limpeza, e nenhuma migalha de pão passa
    expect(opts.beforeSend).toBe(scrubEvent)
    const beforeBreadcrumb = opts.beforeBreadcrumb as (b: unknown) => unknown
    expect(beforeBreadcrumb({ category: 'ui.click', message: 'input#nome' })).toBeNull()
  })
})

describe('scrubEvent', () => {
  it('remove query, fragmento, usuário, dados, cookies e cabeçalhos sensíveis', () => {
    const event = {
      message: 'm',
      request: {
        url: 'https://x.app/sala?nome=Rafa#a',
        query_string: 'nome=Rafa',
        cookies: { a: 'b' },
        data: { password: 'segredo' },
        headers: { Authorization: 'Bearer s', cookie: 'a=b', 'Set-Cookie': 'c=d', 'X-A': 'ok' },
      },
      user: { email: 'a@b.c', ip_address: '1.2.3.4' },
    }
    const out = scrubEvent(event)
    expect(out.request?.url).toBe('https://x.app/sala')
    expect(out.request?.query_string).toBeUndefined()
    expect(out.request?.cookies).toBeUndefined()
    expect(out.request?.data).toBeUndefined()
    expect(out.request?.headers).toEqual({ 'X-A': 'ok' })
    expect(out.user).toBeUndefined()
    expect(JSON.stringify(out)).not.toMatch(/Rafa|segredo|a@b\.c|1\.2\.3\.4/)
  })

  it('evento sem request nem usuário não quebra', () => {
    expect(scrubEvent({ message: 'm', user: undefined })).toEqual({ message: 'm' })
  })
})

describe('reportError', () => {
  it('sem ter iniciado não envia nada', () => {
    reportError(new Error('x'))
    expect(Sentry.captureException).not.toHaveBeenCalled()
  })

  it('depois de iniciar envia a exceção', () => {
    initErrorReporting('https://public@o1.ingest.sentry.io/2', 'test')
    const err = new Error('x')
    reportError(err)
    expect(Sentry.captureException).toHaveBeenCalledWith(err)
  })

  it('erros de câmera e microfone não são enviados (ficam só no histórico)', () => {
    initErrorReporting('https://public@o1.ingest.sentry.io/2', 'test')
    for (const name of ['NotAllowedError', 'NotFoundError', 'NotReadableError', 'OverconstrainedError']) {
      reportError(new DOMException('dispositivo', name))
    }
    expect(Sentry.captureException).not.toHaveBeenCalled()
  })
})
