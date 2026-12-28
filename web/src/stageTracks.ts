import { isTrackReference, type TrackReferenceOrPlaceholder } from '@livekit/components-core'
import { Track } from 'livekit-client'

/**
 * O palco mostra só o que tem imagem: toda tela compartilhada e as câmeras que
 * estão ligadas. Quem está sem câmera (placeholder) ou com ela desligada fica só
 * na lista de participantes.
 */
export function hasVideo(t: TrackReferenceOrPlaceholder): boolean {
  if (t.source === Track.Source.ScreenShare) return true
  return isTrackReference(t) && !t.publication.isMuted
}
