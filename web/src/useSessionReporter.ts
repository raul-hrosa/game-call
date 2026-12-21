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
  const handlers: [string, Listener][] = [
    [RoomEvent.Reconnecting, () => reporter.track('reconnecting')],
    [RoomEvent.Reconnected, () => reporter.track('reconnected')],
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
    return () => {
      unbind()
      void reporter.flush()
      reporter.stop()
    }
  }, [room, token])
}

/** Componente sem visual que liga o hook dentro da sala. */
export function SessionReporter({ token }: { token: string }) {
  useSessionReporter(token)
  return null
}
