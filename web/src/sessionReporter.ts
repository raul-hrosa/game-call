import type { ClientEvent } from './api'

type EventType = ClientEvent['type']

export type Reporter = {
  track(type: EventType, detail?: Record<string, string>): void
  /** final: a página está saindo, então o último valor de qualidade não espera os 10 s. */
  flush(opts?: { final?: boolean }): Promise<void>
  stop(): void
}

type Options = {
  /** true = entregue (ou inútil reenviar); false = tentar de novo depois */
  send: (events: ClientEvent[]) => Promise<boolean>
  now: () => number
  newId: () => string
  flushEvery?: number
  maxBatch?: number
}

const QUALITY_MIN_GAP = 10_000
const MAX_PENDING = 100

/**
 * Junta eventos em lotes e os envia ao atingir maxBatch ou a cada flushEvery.
 * A qualidade da conexão oscila muito: só vale quando muda e no máximo uma vez
 * a cada 10 s; um valor que chegou cedo demais espera o próximo flush.
 * Se o envio falha (rede fora, por exemplo) o lote volta para o começo da fila e
 * sai de novo no próximo ciclo; o servidor ignora ids repetidos. Guardam-se no
 * máximo 100 eventos, descartando os mais antigos.
 */
export function createReporter({ send, now, newId, flushEvery = 5000, maxBatch = 10 }: Options): Reporter {
  let queue: ClientEvent[] = []
  let lastQuality: string | undefined
  let lastQualityAt = -Infinity
  let pendingQuality: string | undefined
  let lastFailAt = -Infinity

  function push(type: EventType, detail?: Record<string, string>) {
    queue.push({ id: newId(), type, at: now(), detail })
  }

  function releaseQuality(final = false) {
    if (pendingQuality === undefined) return
    if (pendingQuality === lastQuality) {
      pendingQuality = undefined
      return
    }
    if (!final && now() - lastQualityAt < QUALITY_MIN_GAP) return
    push('connection_quality', { quality: pendingQuality })
    lastQuality = pendingQuality
    lastQualityAt = now()
    pendingQuality = undefined
  }

  async function flush({ final = false }: { final?: boolean } = {}) {
    releaseQuality(final)
    if (queue.length === 0) return
    const batch = queue
    queue = []
    let delivered = false
    try {
      delivered = await send(batch)
    } catch {
      // trata como falha
    }
    if (!delivered) {
      lastFailAt = now()
      queue = [...batch, ...queue].slice(-MAX_PENDING)
    }
  }

  const timer = setInterval(() => void flush(), flushEvery)

  function track(type: EventType, detail?: Record<string, string>) {
    if (type === 'connection_quality') {
      pendingQuality = detail?.quality
      releaseQuality()
    } else {
      push(type, detail)
    }
    // depois de uma falha só o relógio tenta de novo: evita martelar a rede fora do ar
    if (queue.length >= maxBatch && now() - lastFailAt >= flushEvery) void flush()
  }

  return { track, flush, stop: () => clearInterval(timer) }
}
