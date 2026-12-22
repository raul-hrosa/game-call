import { useRoomContext } from '@livekit/components-react'
import { RoomEvent, Track } from 'livekit-client'
import { useEffect } from 'react'
import { playJoin, playMicOff, playMicOn } from './sounds'

type Listener = (...args: never[]) => void
type RoomLike = {
  on(event: string, fn: Listener): unknown
  off(event: string, fn: Listener): unknown
}
type Sounds = { join: () => void; micOn: () => void; micOff: () => void }

/**
 * Liga os sons aos eventos da sala e devolve a função que desfaz o vínculo.
 * - Alguém entrou: toca para quem já estava na sala (quem entra não ouve a si mesmo).
 * - Microfone ligado/desligado: toca só para quem mexeu no próprio microfone.
 */
export function bindRoomSounds(room: RoomLike, sounds: Sounds): () => void {
  const handlers: [string, Listener][] = [
    [RoomEvent.ParticipantConnected, () => sounds.join()],
    [
      RoomEvent.TrackMuted,
      (pub: { source?: Track.Source }, participant: { isLocal?: boolean }) => {
        if (participant?.isLocal && pub?.source === Track.Source.Microphone) sounds.micOff()
      },
    ],
    [
      RoomEvent.TrackUnmuted,
      (pub: { source?: Track.Source }, participant: { isLocal?: boolean }) => {
        if (participant?.isLocal && pub?.source === Track.Source.Microphone) sounds.micOn()
      },
    ],
  ] as [string, Listener][]
  for (const [event, fn] of handlers) room.on(event, fn)
  return () => {
    for (const [event, fn] of handlers) room.off(event, fn)
  }
}

const sounds: Sounds = { join: playJoin, micOn: playMicOn, micOff: playMicOff }

/** Não desenha nada: só toca os sons da sala enquanto está montado dentro do LiveKitRoom. */
export default function RoomSounds() {
  const room = useRoomContext()
  useEffect(() => bindRoomSounds(room, sounds), [room])
  return null
}
