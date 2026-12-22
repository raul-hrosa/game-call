import { FocusLayout, ParticipantTile, useIsMuted, useTrackRefContext } from '@livekit/components-react'
import type { TrackReferenceOrPlaceholder } from '@livekit/components-core'
import { Track, type RemoteParticipant } from 'livekit-client'
import Avatar from './Avatar'
import { avatarColor } from './avatar'
import VolumeControl from './VolumeControl'

/** Controle de volume de um card; não aparece no card do próprio usuário. */
export function VolumeBadge({ trackRef }: { trackRef: TrackReferenceOrPlaceholder }) {
  const { participant, source } = trackRef
  if (participant.isLocal) return null
  const audioSource =
    source === Track.Source.ScreenShare ? Track.Source.ScreenShareAudio : Track.Source.Microphone
  return <VolumeControl participant={participant as RemoteParticipant} source={audioSource} />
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

/** Card padrão do LiveKit com o controle de volume e o avatar por cima. */
export default function VolumeTile() {
  const trackRef = useTrackRefContext()
  const tile = useAvatarTile(trackRef)
  return (
    <div className={tile.className} style={tile.style}>
      <ParticipantTile />
      {tile.avatar}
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
      <VolumeBadge trackRef={trackRef} />
    </div>
  )
}
