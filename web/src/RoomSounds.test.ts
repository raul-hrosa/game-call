import { RoomEvent, Track } from 'livekit-client'
import { describe, expect, it, vi } from 'vitest'
import { bindRoomSounds } from './RoomSounds'

function fakeRoom() {
  const handlers = new Map<string, (...a: never[]) => void>()
  return {
    on: (e: string, fn: (...a: never[]) => void) => void handlers.set(e, fn),
    off: (e: string) => void handlers.delete(e),
    emit: (e: string, ...args: unknown[]) => (handlers.get(e) as (...a: unknown[]) => void)?.(...args),
    handlers,
  }
}

function setup() {
  const room = fakeRoom()
  const sounds = { join: vi.fn(), micOn: vi.fn(), micOff: vi.fn() }
  const unbind = bindRoomSounds(room, sounds)
  return { room, sounds, unbind }
}

const mic = { source: Track.Source.Microphone }
const cam = { source: Track.Source.Camera }

describe('bindRoomSounds', () => {
  it('toca o som de entrada quando alguém entra na sala', () => {
    const { room, sounds } = setup()
    room.emit(RoomEvent.ParticipantConnected, { identity: 'Ana-1' })
    expect(sounds.join).toHaveBeenCalledTimes(1)
  })

  it('toca o som do microfone só quando o próprio usuário liga ou desliga', () => {
    const { room, sounds } = setup()
    room.emit(RoomEvent.TrackMuted, mic, { isLocal: true })
    room.emit(RoomEvent.TrackUnmuted, mic, { isLocal: true })
    expect(sounds.micOff).toHaveBeenCalledTimes(1)
    expect(sounds.micOn).toHaveBeenCalledTimes(1)
  })

  it('não toca quando outra pessoa mexe no microfone dela', () => {
    const { room, sounds } = setup()
    room.emit(RoomEvent.TrackMuted, mic, { isLocal: false })
    room.emit(RoomEvent.TrackUnmuted, mic, { isLocal: false })
    expect(sounds.micOff).not.toHaveBeenCalled()
    expect(sounds.micOn).not.toHaveBeenCalled()
  })

  it('não toca para a câmera nem para a tela', () => {
    const { room, sounds } = setup()
    room.emit(RoomEvent.TrackMuted, cam, { isLocal: true })
    room.emit(RoomEvent.TrackUnmuted, { source: Track.Source.ScreenShare }, { isLocal: true })
    expect(sounds.micOff).not.toHaveBeenCalled()
    expect(sounds.micOn).not.toHaveBeenCalled()
  })

  it('desfaz os vínculos ao desmontar', () => {
    const { room, unbind } = setup()
    unbind()
    expect(room.handlers.size).toBe(0)
  })
})
