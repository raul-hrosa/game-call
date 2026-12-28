/** Atributo do participante que marca "ausente" (AFK). Só o valor '1' vale. */
export const AFK_ATTR = 'afk'

export function isAfk(attributes?: Record<string, string>): boolean {
  return attributes?.[AFK_ATTR] === '1'
}
