import { beforeEach, describe, expect, it } from 'vitest'
import { getVolume, setVolume, effectiveVolume } from './volume'

beforeEach(() => localStorage.clear())

describe('volume store', () => {
  it('padrão é 100% e sem mudo', () => {
    expect(getVolume('Ana', 'mic')).toEqual({ level: 1, muted: false })
  })

  it('guarda por nome e origem', () => {
    setVolume('Ana', 'mic', { level: 0.4, muted: false })
    setVolume('Ana', 'screen', { level: 0.8, muted: true })
    expect(getVolume('Ana', 'mic')).toEqual({ level: 0.4, muted: false })
    expect(getVolume('Ana', 'screen')).toEqual({ level: 0.8, muted: true })
    expect(getVolume('Bruno', 'mic')).toEqual({ level: 1, muted: false })
  })

  it('limita o nível a 0..1', () => {
    setVolume('Ana', 'mic', { level: 3, muted: false })
    expect(getVolume('Ana', 'mic').level).toBe(1)
    setVolume('Ana', 'mic', { level: -1, muted: false })
    expect(getVolume('Ana', 'mic').level).toBe(0)
  })

  it('armazenamento corrompido volta ao padrão', () => {
    localStorage.setItem('vc.volumes.v1', '{nope')
    expect(getVolume('Ana', 'mic')).toEqual({ level: 1, muted: false })
  })

  it('effectiveVolume é 0 quando silenciado', () => {
    expect(effectiveVolume({ level: 0.7, muted: true })).toBe(0)
    expect(effectiveVolume({ level: 0.7, muted: false })).toBe(0.7)
  })
})
