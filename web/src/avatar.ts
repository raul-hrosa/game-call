// Cores e iniciais dos avatares: só para distinguir as pessoas num relance.

/** Iniciais do nome: duas palavras viram a primeira letra de cada; uma palavra, as duas primeiras letras. */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  if (words.length === 0) return '?'
  const letters = (w: string) => Array.from(w).filter((c) => /[\p{L}\p{N}]/u.test(c))
  const first = letters(words[0])
  if (words.length === 1) return (first.slice(0, 2).join('') || '?').toLocaleUpperCase('pt-BR')
  const last = letters(words[words.length - 1])
  return ((first[0] ?? '') + (last[0] ?? '') || '?').toLocaleUpperCase('pt-BR')
}

// Cores bem separadas entre si (fundo escuro com letra clara; todas com contraste ≥ 4,5:1).
const PALETTE = [
  '#b91c1c', '#c2410c', '#a16207', '#4d7c0f', '#047857',
  '#0e7490', '#1d4ed8', '#6d28d9', '#a21caf', '#be185d',
]

/** Cor do avatar, sempre a mesma para a mesma chave (a identidade da pessoa). */
export function avatarColor(key: string): string {
  let h = 0
  for (const c of key) h = (Math.imul(h, 31) + (c.codePointAt(0) ?? 0)) >>> 0
  return PALETTE[h % PALETTE.length]
}
