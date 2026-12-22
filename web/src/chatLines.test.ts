import { describe, expect, it } from 'vitest'
import { mergeLines, type ChatLine } from './chatLines'

const line = (id: string, message = id): ChatLine => ({ id, identity: 'Ana-1', name: 'Ana', message, at: 1 })

describe('mergeLines', () => {
  it('histórico primeiro, depois as ao vivo', () => {
    expect(mergeLines([line('a'), line('b')], [line('c')]).map((l) => l.id)).toEqual(['a', 'b', 'c'])
  })

  it('uma mensagem que está nas duas origens aparece uma vez (vale a do histórico)', () => {
    const out = mergeLines([line('a', 'do servidor')], [line('a', 'ao vivo'), line('b')])
    expect(out.map((l) => l.id)).toEqual(['a', 'b'])
    expect(out[0].message).toBe('do servidor')
  })

  it('sem histórico mostra só as ao vivo, e vice-versa', () => {
    expect(mergeLines([], [line('a')])).toHaveLength(1)
    expect(mergeLines([line('a')], [])).toHaveLength(1)
    expect(mergeLines([], [])).toEqual([])
  })
})
