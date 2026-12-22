/** Uma linha da conversa, venha do histórico do servidor ou do LiveKit ao vivo. */
export type ChatLine = { id: string; identity: string; name: string; message: string; at: number }

/**
 * Junta o histórico (do servidor) e as mensagens ao vivo numa lista só: primeiro o
 * histórico, depois as ao vivo que ainda não estão nele. O id é o da mensagem no
 * LiveKit, igual nas duas origens, então uma mensagem que chegou ao vivo e também
 * já constava do histórico aparece uma vez só.
 */
export function mergeLines(history: ChatLine[], live: ChatLine[]): ChatLine[] {
  const seen = new Set<string>()
  const out: ChatLine[] = []
  for (const line of [...history, ...live]) {
    if (seen.has(line.id)) continue
    seen.add(line.id)
    out.push(line)
  }
  return out
}
