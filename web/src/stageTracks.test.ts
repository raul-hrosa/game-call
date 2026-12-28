import { Track } from 'livekit-client'
import { describe, expect, it } from 'vitest'
import { hasVideo } from './stageTracks'

const participant = { identity: 'Ana-1' }
const camera = (muted: boolean) => ({
  participant,
  source: Track.Source.Camera,
  publication: { isMuted: muted, trackSid: 'TR_1', source: Track.Source.Camera },
})

describe('hasVideo', () => {
  it('câmera ligada entra no palco', () => {
    expect(hasVideo(camera(false) as never)).toBe(true)
  })
  it('câmera desligada fica de fora', () => {
    expect(hasVideo(camera(true) as never)).toBe(false)
  })
  it('quem nunca ligou a câmera (placeholder) fica de fora', () => {
    expect(hasVideo({ participant, source: Track.Source.Camera } as never)).toBe(false)
  })
  it('tela compartilhada sempre entra', () => {
    expect(hasVideo({ participant, source: Track.Source.ScreenShare } as never)).toBe(true)
  })
})
