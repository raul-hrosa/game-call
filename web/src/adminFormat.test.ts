import { describe, expect, it } from 'vitest'
import type { AdminEvent } from './api'
import { describeEvent, formatDuration } from './adminFormat'

const min = 60_000

describe('formatDuration', () => {
  it.each([
    [0, '0 s'],
    [-5000, '0 s'],
    [45_000, '45 s'],
    [59_999, '59 s'],
    [12 * min, '12 min'],
    [59 * min + 59_000, '59 min'],
    [60 * min, '1 h 00 min'],
    [2 * 60 * min + 5 * min, '2 h 05 min'],
    [10 * 60 * min + 30 * min, '10 h 30 min'],
  ])('%i ms -> %s', (ms, want) => {
    expect(formatDuration(ms)).toBe(want)
  })
})

function ev(type: string, detail: Record<string, string> = {}): AdminEvent {
  return { type, at: new Date(0), detail }
}

describe('describeEvent', () => {
  it.each([
    [ev('reconnecting'), 'Conexão caiu, tentando reconectar'],
    [ev('reconnected'), 'Conexão voltou'],
    [ev('connection_quality', { quality: 'poor' }), 'Qualidade da conexão: ruim'],
    [ev('connection_quality', { quality: 'excellent' }), 'Qualidade da conexão: ótima'],
    [ev('media_error', { kind: 'audioinput', reason: 'PermissionDenied' }), 'Erro de microfone: permissão negada'],
    [ev('media_error', { kind: 'videoinput', reason: 'NotFound' }), 'Erro de câmera: dispositivo não encontrado'],
    [ev('media_error', { kind: 'unknown', reason: 'DeviceInUse' }), 'Erro de dispositivo: dispositivo em uso'],
    [ev('media_error', {}), 'Erro de dispositivo: erro desconhecido'],
    [ev('device_changed', { kind: 'videoinput' }), 'Trocou de câmera'],
    [ev('device_changed', { kind: 'audioinput' }), 'Trocou de microfone'],
    [ev('device_changed', { kind: 'audiooutput' }), 'Trocou de saída de áudio'],
    [ev('algo_novo'), 'algo_novo'],
  ])('%#', (event, want) => {
    expect(describeEvent(event)).toBe(want)
  })
})
