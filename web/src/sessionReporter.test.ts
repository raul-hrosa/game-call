import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ClientEvent } from './api'
import { createReporter } from './sessionReporter'

let nowMs = 1_700_000_000_000
let idSeq = 0
const send = vi.fn<(e: ClientEvent[]) => Promise<boolean>>()

function make(opts: { maxBatch?: number; flushEvery?: number } = {}) {
  return createReporter({ send, now: () => nowMs, newId: () => `id${++idSeq}`, ...opts })
}

beforeEach(() => {
  vi.useFakeTimers()
  nowMs = 1_700_000_000_000
  idSeq = 0
  send.mockReset()
  send.mockResolvedValue(true)
})
afterEach(() => vi.useRealTimers())

describe('createReporter', () => {
  it('agrupa até o lote e então envia', async () => {
    const r = make({ maxBatch: 3 })
    r.track('reconnecting')
    r.track('reconnected', { a: 'b' })
    expect(send).not.toHaveBeenCalled()
    r.track('device_changed', { kind: 'audioinput' })
    expect(send).toHaveBeenCalledTimes(1)
    expect(send.mock.calls[0][0]).toEqual([
      { id: 'id1', type: 'reconnecting', at: nowMs, detail: undefined },
      { id: 'id2', type: 'reconnected', at: nowMs, detail: { a: 'b' } },
      { id: 'id3', type: 'device_changed', at: nowMs, detail: { kind: 'audioinput' } },
    ])
    r.stop()
  })

  it('envia o que sobrou a cada flushEvery', async () => {
    const r = make({ flushEvery: 5000 })
    r.track('reconnecting')
    expect(send).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(5000)
    expect(send).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(5000)
    expect(send).toHaveBeenCalledTimes(1) // nada novo, nada enviado
    r.stop()
  })

  it('flush manda o restante e stop para o relógio', async () => {
    const r = make()
    r.track('media_error', { kind: 'videoinput', reason: 'PermissionDenied' })
    await r.flush()
    expect(send).toHaveBeenCalledTimes(1)
    r.stop()
    r.track('reconnecting')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(send).toHaveBeenCalledTimes(1)
  })

  it('connection_quality repetido não é enviado', async () => {
    const r = make()
    r.track('connection_quality', { quality: 'good' })
    nowMs += 60_000
    r.track('connection_quality', { quality: 'good' })
    await r.flush()
    expect(send.mock.calls[0][0]).toHaveLength(1)
    r.stop()
  })

  it('connection_quality respeita 10 s sem perder o último valor', async () => {
    const r = make()
    r.track('connection_quality', { quality: 'excellent' })
    nowMs += 3_000
    r.track('connection_quality', { quality: 'poor' }) // cedo demais: espera
    await r.flush()
    expect(send.mock.calls[0][0].map((e) => e.detail)).toEqual([{ quality: 'excellent' }])
    nowMs += 8_000 // 11 s depois do primeiro
    await r.flush()
    expect(send).toHaveBeenCalledTimes(2)
    expect(send.mock.calls[1][0].map((e) => e.detail)).toEqual([{ quality: 'poor' }])
    r.stop()
  })

  it('flush final manda o último valor de qualidade sem esperar os 10 s', async () => {
    const r = make()
    r.track('connection_quality', { quality: 'excellent' })
    nowMs += 3_000
    r.track('connection_quality', { quality: 'poor' }) // cedo demais: ficaria retido
    await r.flush({ final: true })
    expect(send.mock.calls[0][0].map((e) => e.detail)).toEqual([{ quality: 'excellent' }, { quality: 'poor' }])
    r.stop()
  })

  it('falha de envio mantém o lote e o reenvia com os mesmos ids', async () => {
    send.mockResolvedValueOnce(false)
    const r = make({ maxBatch: 2, flushEvery: 5000 })
    r.track('reconnecting')
    r.track('reconnected') // dispara o envio que falha
    await vi.advanceTimersByTimeAsync(0)
    expect(send).toHaveBeenCalledTimes(1)
    const first = send.mock.calls[0][0]
    await vi.advanceTimersByTimeAsync(5000)
    expect(send).toHaveBeenCalledTimes(2)
    expect(send.mock.calls[1][0]).toEqual(first)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(send).toHaveBeenCalledTimes(2) // entregue: não repete
    r.stop()
  })

  it('send que lança também é tratado como falha, sem erro para fora', async () => {
    send.mockRejectedValueOnce(new Error('rede'))
    const r = make()
    r.track('reconnecting')
    await expect(r.flush()).resolves.toBeUndefined()
    await r.flush()
    expect(send).toHaveBeenCalledTimes(2)
    expect(send.mock.calls[1][0].map((e) => e.id)).toEqual(['id1'])
    r.stop()
  })

  it('guarda no máximo 100 eventos pendentes, descartando os mais antigos', async () => {
    send.mockResolvedValue(false)
    const r = make({ maxBatch: 1000 })
    for (let i = 0; i < 150; i++) r.track('reconnecting')
    await r.flush() // falha: devolve à fila, já limitada
    await r.flush()
    const retried = send.mock.calls[1][0]
    expect(retried).toHaveLength(100)
    expect(retried[0].id).toBe('id51')
    expect(retried[99].id).toBe('id150')
    r.stop()
  })
})
