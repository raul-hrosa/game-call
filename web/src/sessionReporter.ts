import type { ClientEvent } from './api'

type EventType = ClientEvent['type']

export type Reporter = {
  track(type: EventType, detail?: Record<string, string>): void
  flush(): Promise<void>
  stop(): void
}

type Options = {
  send: (events: ClientEvent[]) => Promise<void>
  now: () => number
  newId: () => string
  flushEvery?: number
  maxBatch?: number
}

const QUALITY_MIN_GAP = 10_000

/**
 * Junta eventos em lotes e os envia ao atingir maxBatch ou a cada flushEvery.
 * A qualidade da conexão oscila muito: só vale quando muda e no máximo uma vez
 * a cada 10 s; um valor que chegou cedo demais espera o próximo flush.
 * Falha no envio descarta o lote em silêncio.
 */
export function createReporter({ send, now, newId, flushEvery = 5000, maxBatch = 10 }: Options): Reporter {
  let queue: ClientEvent[] = []
  let lastQuality: string | undefined
  let lastQualityAt = -Infinity
  let pendingQuality: string | undefined

  function push(type: EventType, detail?: Record<string, string>) {
    queue.push({ id: newId(), type, at: now(), detail })
  }

  function releaseQuality() {
    if (pendingQuality === undefined) return
    if (pendingQuality === lastQuality) {
      pendingQuality = undefined
      return
    }
    if (now() - lastQualityAt < QUALITY_MIN_GAP) return
    push('connection_quality', { quality: pendingQuality })
    lastQuality = pendingQuality
    lastQualityAt = now()
    pendingQuality = undefined
  }

  async function flush() {
    releaseQuality()
    if (queue.length === 0) return
    const batch = queue
    queue = []
    try {
      await send(batch)
    } catch {
      // o lote é descartado: relatar é opcional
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
    if (queue.length >= maxBatch) void flush()
  }

  return { track, flush, stop: () => clearInterval(timer) }
}
