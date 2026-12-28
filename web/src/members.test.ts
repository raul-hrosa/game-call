import { describe, expect, it } from 'vitest'
import { isAfk } from './members'

describe('isAfk', () => {
  it('só o valor 1 conta', () => {
    expect(isAfk({ afk: '1' })).toBe(true)
    expect(isAfk({ afk: '' })).toBe(false)
    expect(isAfk({ afk: 'true' })).toBe(false)
    expect(isAfk(undefined)).toBe(false)
  })
})
