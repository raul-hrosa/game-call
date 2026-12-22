import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, fetchRoomInfo, fetchToken, sendEvents } from './api'

function mockFetch(status: number, body: unknown) {
  const fn = vi.fn().mockResolvedValue(
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }),
  )
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => vi.unstubAllGlobals())

describe('fetchToken', () => {
  it('envia POST /api/token com JSON e devolve token e url', async () => {
    const fn = mockFetch(200, { token: 'abc', url: 'wss://x' })
    const res = await fetchToken('sala', 'Rafa', 'segredo')
    expect(res).toEqual({ token: 'abc', url: 'wss://x' })
    const [url, init] = fn.mock.calls[0]
    expect(url).toBe('/api/token')
    expect(init.method).toBe('POST')
    expect(init.headers['Content-Type']).toBe('application/json')
    expect(JSON.parse(init.body)).toEqual({ room: 'sala', name: 'Rafa', password: 'segredo' })
  })

  it('401 vira ApiError "Senha incorreta."', async () => {
    mockFetch(401, { error: 'x' })
    await expect(fetchToken('sala', 'Rafa', 'errada')).rejects.toMatchObject({
      name: 'ApiError',
      status: 401,
      message: 'Senha incorreta.',
    })
  })

  it('429 vira ApiError de muitas tentativas', async () => {
    mockFetch(429, {})
    const err = await fetchToken('sala', 'Rafa', 'x').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(429)
    expect(err.message).toBe('Muitas tentativas. Aguarde um minuto.')
  })

  it('falha de rede vira ApiError status 0', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('network')))
    await expect(fetchToken('sala', 'Rafa', 'x')).rejects.toMatchObject({
      status: 0,
      message: 'Não foi possível falar com o servidor.',
    })
  })
})

describe('fetchToken (erros da sala)', () => {
  it.each([
    [403, 'Esta sala está fechada.'],
    [409, 'A sala está cheia.'],
  ])('%i vira "%s"', async (status, message) => {
    mockFetch(status, {})
    await expect(fetchToken('sala', 'Rafa', 'x')).rejects.toMatchObject({ status, message })
  })
})

describe('fetchRoomInfo', () => {
  it('busca o nome e o estado da sala pelo código', async () => {
    const fn = mockFetch(200, { name: 'Jogatina', open: true })
    expect(await fetchRoomInfo('abc 1')).toEqual({ name: 'Jogatina', open: true })
    expect(fn.mock.calls[0][0]).toBe('/api/rooms/abc%201')
  })

  it('404 vira "Sala não encontrada."', async () => {
    mockFetch(404, {})
    await expect(fetchRoomInfo('x')).rejects.toMatchObject({ status: 404, message: 'Sala não encontrada.' })
  })
})

describe('sendEvents', () => {
  const events = [{ id: 'a', type: 'reconnected' as const, at: 1 }]

  it('manda POST /api/events com Authorization e keepalive', async () => {
    const fn = mockFetch(202, {})
    await sendEvents('tok', events)
    const [url, init] = fn.mock.calls[0]
    expect(url).toBe('/api/events')
    expect(init.method).toBe('POST')
    expect(init.headers.Authorization).toBe('Bearer tok')
    expect(init.keepalive).toBe(true)
    expect(JSON.parse(init.body)).toEqual({ events })
  })

  it('devolve true quando entregue ou recusado de forma definitiva (4xx)', async () => {
    mockFetch(202, {})
    await expect(sendEvents('tok', events)).resolves.toBe(true)
    mockFetch(400, {})
    await expect(sendEvents('tok', events)).resolves.toBe(true) // reenviar não adiantaria
    mockFetch(401, {})
    await expect(sendEvents('tok', events)).resolves.toBe(true)
  })

  it('devolve false, sem lançar, com a rede fora, 5xx ou 429', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('network')))
    await expect(sendEvents('tok', events)).resolves.toBe(false)
    mockFetch(500, {})
    await expect(sendEvents('tok', events)).resolves.toBe(false)
    mockFetch(429, {})
    await expect(sendEvents('tok', events)).resolves.toBe(false)
  })
})
