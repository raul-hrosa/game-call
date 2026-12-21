import { MediaDeviceFailure, RoomEvent, type Participant, type ConnectionQuality } from 'livekit-client'
import { useRoomContext } from '@livekit/components-react'
import { useEffect } from 'react'
import { sendEvents } from './api'
import { createReporter, type Reporter } from './sessionReporter'

type Listener = (...args: never[]) => void
type RoomLike = {
  on(event: string, fn: Listener): unknown
  off(event: string, fn: Listener): unknown
}

/**
 * Liga os eventos da sala ao reporter e devolve a função que desfaz o vínculo.
 * Nunca envia ids nem rótulos de dispositivo: só o tipo (câmera, microfone...).
 */
export function bindRoomEvents(room: RoomLike, reporter: Pick<Reporter, 'track'>): () => void {
  // O LiveKit emite SignalReconnecting numa queda curta (a conexão é retomada) e
  // Reconnecting quando a mídia também precisa refazer; os dois podem vir na
  // mesma interrupção. Registra-se só o primeiro de cada interrupção.
  let interrupted = false
  const onInterrupted = () => {
    if (interrupted) return
    interrupted = true
    reporter.track('reconnecting')
  }
  const handlers: [string, Listener][] = [
    [RoomEvent.SignalReconnecting, onInterrupted],
    [RoomEvent.Reconnecting, onInterrupted],
    [
      RoomEvent.Reconnected,
      () => {
        interrupted = false
        reporter.track('reconnected')
      },
    ],
    [RoomEvent.Disconnected, () => { interrupted = false }],
    [
      RoomEvent.ConnectionQualityChanged,
      (quality: ConnectionQuality, participant: Pick<Participant, 'isLocal'>) => {
        if (participant?.isLocal) reporter.track('connection_quality', { quality: String(quality) })
      },
    ],
    [
      RoomEvent.MediaDevicesError,
      (error: Error, kind?: MediaDeviceKind) => {
        reporter.track('media_error', { reason: MediaDeviceFailure.getFailure(error) ?? 'Other', kind: kind ?? 'unknown' })
      },
    ],
    [RoomEvent.ActiveDeviceChanged, (kind: MediaDeviceKind) => reporter.track('device_changed', { kind })],
  ] as [string, Listener][]
  for (const [event, fn] of handlers) room.on(event, fn)
  return () => {
    for (const [event, fn] of handlers) room.off(event, fn)
  }
}

/**
 * Manda o que está pendente quando a página vai embora (fechar a aba, navegar,
 * esconder no celular). Sem isso, até 5 s de eventos se perdiam. O envio usa
 * keepalive, então sobrevive ao descarregamento da página. Devolve o desvínculo.
 */
export function bindPageExit(
  win: Pick<EventTarget, 'addEventListener' | 'removeEventListener'>,
  doc: Pick<EventTarget, 'addEventListener' | 'removeEventListener'> & { visibilityState: DocumentVisibilityState },
  flush: (opts: { final: true }) => unknown,
): () => void {
  const onPageHide = () => void flush({ final: true })
  const onVisibility = () => {
    if (doc.visibilityState === 'hidden') void flush({ final: true })
  }
  win.addEventListener('pagehide', onPageHide)
  doc.addEventListener('visibilitychange', onVisibility)
  return () => {
    win.removeEventListener('pagehide', onPageHide)
    doc.removeEventListener('visibilitychange', onVisibility)
  }
}

/** Relata ao backend o que acontece na chamada. Deve ficar dentro de <LiveKitRoom>. */
export function useSessionReporter(token: string) {
  const room = useRoomContext()
  useEffect(() => {
    const reporter = createReporter({
      send: (events) => sendEvents(token, events),
      now: () => Date.now(),
      newId: () => crypto.randomUUID(),
    })
    const unbind = bindRoomEvents(room, reporter)
    const unbindExit = bindPageExit(window, document, (opts) => reporter.flush(opts))
    return () => {
      unbind()
      unbindExit()
      void reporter.flush({ final: true })
      reporter.stop()
    }
  }, [room, token])
}

/** Componente sem visual que liga o hook dentro da sala. */
export function SessionReporter({ token }: { token: string }) {
  useSessionReporter(token)
  return null
}
