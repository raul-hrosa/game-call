import { ParticipantTile, useTrackRefContext } from '@livekit/components-react'
import type { TrackReferenceOrPlaceholder } from '@livekit/components-core'
import { Track, type RemoteParticipant } from 'livekit-client'
import VolumeControl from './VolumeControl'

/** Controle de volume de um card; não aparece no card do próprio usuário. */
export function VolumeBadge({ trackRef }: { trackRef: TrackReferenceOrPlaceholder }) {
  const { participant, source } = trackRef
  if (participant.isLocal) return null
  const audioSource =
    source === Track.Source.ScreenShare ? Track.Source.ScreenShareAudio : Track.Source.Microphone
  return <VolumeControl participant={participant as RemoteParticipant} source={audioSource} />
}

/** Card padrão do LiveKit com o controle de volume por cima. */
export default function VolumeTile() {
  const trackRef = useTrackRefContext()
  return (
    <div className="tile-wrap">
      <ParticipantTile />
      <VolumeBadge trackRef={trackRef} />
    </div>
  )
}
