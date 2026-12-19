import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, fetchToken } from './api'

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
    const res = await fetchToken('Rafa', 'segredo')
    expect(res).toEqual({ token: 'abc', url: 'wss://x' })
    const [url, init] = fn.mock.calls[0]
    expect(url).toBe('/api/token')
    expect(init.method).toBe('POST')
    expect(init.headers['Content-Type']).toBe('application/json')
    expect(JSON.parse(init.body)).toEqual({ name: 'Rafa', password: 'segredo' })
  })

  it('401 vira ApiError "Senha incorreta."', async () => {
    mockFetch(401, { error: 'x' })
    await expect(fetchToken('Rafa', 'errada')).rejects.toMatchObject({
      name: 'ApiError',
      status: 401,
      message: 'Senha incorreta.',
    })
  })

  it('429 vira ApiError de muitas tentativas', async () => {
    mockFetch(429, {})
    const err = await fetchToken('Rafa', 'x').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(429)
    expect(err.message).toBe('Muitas tentativas. Aguarde um minuto.')
  })

  it('falha de rede vira ApiError status 0', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('network')))
    await expect(fetchToken('Rafa', 'x')).rejects.toMatchObject({
      status: 0,
      message: 'Não foi possível falar com o servidor.',
    })
  })
})
