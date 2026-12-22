import { describe, expect, it } from 'vitest'
import { avatarColor, initials } from './avatar'

describe('initials', () => {
  it.each([
    ['Ana Souza', 'AS'],
    ['ana', 'AN'],
    ['  maria   da   silva ', 'MS'],
    ['Z', 'Z'],
    ['élio', 'ÉL'],
    ['', '?'],
    ['   ', '?'],
    ['!!!', '?'],
  ])('%j vira %j', (name, want) => expect(initials(name)).toBe(want))
})

describe('avatarColor', () => {
  it('é estável para a mesma chave', () => {
    expect(avatarColor('Ana-1a2b')).toBe(avatarColor('Ana-1a2b'))
  })
  it('varia entre pessoas diferentes', () => {
    const colors = new Set(['Ana-1', 'Beto-2', 'Cris-3', 'Davi-4', 'Eva-5', 'Fabi-6', 'Gil-7', 'Hugo-8'].map(avatarColor))
    expect(colors.size).toBeGreaterThan(3)
  })
  it('devolve uma cor hexadecimal', () => {
    expect(avatarColor('x')).toMatch(/^#[0-9a-f]{6}$/)
  })
})
