import { FocusLayout, ParticipantTile, useIsMuted, useParticipantAttributes, useTrackRefContext } from '@livekit/components-react'
import type { TrackReferenceOrPlaceholder } from '@livekit/components-core'
import { Track, type RemoteParticipant } from 'livekit-client'
import Avatar from './AvatarCircle'
import { avatarColor } from './avatar'
import { isAfk } from './members'
import VolumeControl from './VolumeControl'

/**
 * Volume do áudio da tela compartilhada de outra pessoa. O volume da voz fica
 * na barra lateral; o próprio usuário e os cards de câmera não têm controle aqui.
 */
export function VolumeBadge({ trackRef }: { trackRef: TrackReferenceOrPlaceholder }) {
  const { participant, source } = trackRef
  if (participant.isLocal || source !== Track.Source.ScreenShare) return null
  return <VolumeControl participant={participant as RemoteParticipant} source={Track.Source.ScreenShareAudio} />
}

/** Selo "AFK" no card de câmera de quem está ausente. */
export function AfkBadge({ trackRef }: { trackRef: TrackReferenceOrPlaceholder }) {
  const { attributes } = useParticipantAttributes({ participant: trackRef.participant })
  if (trackRef.source !== Track.Source.Camera || !isAfk(attributes)) return null
  return <span className="afk-badge">AFK</span>
}

/**
 * Câmera desligada (ou sem câmera): no lugar do ícone padrão do LiveKit vai o
 * avatar com as iniciais, e o fundo do card ganha um tom da cor da pessoa.
 */
function useAvatarTile(trackRef: TrackReferenceOrPlaceholder) {
  const cameraOff = useIsMuted(trackRef)
  const show = trackRef.source === Track.Source.Camera && cameraOff
  const { participant } = trackRef
  return {
    className: show ? 'tile-wrap tile-wrap--avatar' : 'tile-wrap',
    // a cor da pessoa tinge o fundo do card (ver .tile-wrap--avatar no CSS)
    style: show ? ({ '--avatar-color': avatarColor(participant.identity) } as React.CSSProperties) : undefined,
    avatar: show ? <Avatar name={participant.name || participant.identity} colorKey={participant.identity} /> : null,
  }
}

/** Card padrão do LiveKit com o avatar, o selo de AFK e o volume da tela por cima. */
export default function VolumeTile() {
  const trackRef = useTrackRefContext()
  const tile = useAvatarTile(trackRef)
  return (
    <div className={tile.className} style={tile.style}>
      <ParticipantTile />
      {tile.avatar}
      <AfkBadge trackRef={trackRef} />
      <VolumeBadge trackRef={trackRef} />
    </div>
  )
}

/** O card em destaque (fixado ou tela compartilhada), com o mesmo avatar e controle de volume. */
export function FocusTile({ trackRef }: { trackRef: TrackReferenceOrPlaceholder }) {
  const tile = useAvatarTile(trackRef)
  return (
    <div className={`${tile.className} tile-wrap--focus`} style={tile.style}>
      <FocusLayout trackRef={trackRef} />
      {tile.avatar}
      <AfkBadge trackRef={trackRef} />
      <VolumeBadge trackRef={trackRef} />
    </div>
  )
}
