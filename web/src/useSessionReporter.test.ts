import { ConnectionQuality, RoomEvent } from 'livekit-client'
import { describe, expect, it, vi } from 'vitest'
import { bindRoomEvents } from './useSessionReporter'

type Fn = (...args: never[]) => void

/** Emissor mínimo com a mesma forma de on/off/emit que a Room do LiveKit usa. */
class FakeRoom {
  private handlers = new Map<string, Set<Fn>>()
  on(event: string, fn: Fn) {
    if (!this.handlers.has(event)) this.handlers.set(event, new Set())
    this.handlers.get(event)!.add(fn)
    return this
  }
  off(event: string, fn: Fn) {
    this.handlers.get(event)?.delete(fn)
    return this
  }
  emit(event: string, ...args: unknown[]) {
    this.handlers.get(event)?.forEach((fn) => (fn as (...a: unknown[]) => void)(...args))
  }
}

function setup() {
  const room = new FakeRoom()
  const reporter = { track: vi.fn() }
  const unbind = bindRoomEvents(room, reporter)
  return { room, reporter, unbind }
}

describe('bindRoomEvents', () => {
  it('traduz reconexões', () => {
    const { room, reporter } = setup()
    room.emit(RoomEvent.Reconnecting)
    room.emit(RoomEvent.Reconnected)
    expect(reporter.track.mock.calls).toEqual([['reconnecting'], ['reconnected']])
  })

  it('só relata a qualidade do participante local', () => {
    const { room, reporter } = setup()
    room.emit(RoomEvent.ConnectionQualityChanged, ConnectionQuality.Poor, { isLocal: false })
    expect(reporter.track).not.toHaveBeenCalled()
    room.emit(RoomEvent.ConnectionQualityChanged, ConnectionQuality.Poor, { isLocal: true })
    expect(reporter.track).toHaveBeenCalledWith('connection_quality', { quality: 'poor' })
  })

  it('erro de dispositivo leva o motivo e o tipo, sem rótulo', () => {
    const { room, reporter } = setup()
    const err = Object.assign(new Error('Permission denied by system'), { name: 'NotAllowedError' })
    room.emit(RoomEvent.MediaDevicesError, err, 'videoinput')
    expect(reporter.track).toHaveBeenCalledWith('media_error', { reason: 'PermissionDenied', kind: 'videoinput' })
    room.emit(RoomEvent.MediaDevicesError, new Error('estranho'))
    expect(reporter.track).toHaveBeenLastCalledWith('media_error', { reason: 'Other', kind: 'unknown' })
  })

  it('troca de dispositivo manda só o tipo, nunca o id', () => {
    const { room, reporter } = setup()
    room.emit(RoomEvent.ActiveDeviceChanged, 'audioinput', 'ID-SECRETO-DO-DISPOSITIVO')
    expect(reporter.track).toHaveBeenCalledWith('device_changed', { kind: 'audioinput' })
    expect(JSON.stringify(reporter.track.mock.calls)).not.toContain('ID-SECRETO')
  })

  it('desfazer o vínculo para de relatar', () => {
    const { room, reporter, unbind } = setup()
    unbind()
    room.emit(RoomEvent.Reconnecting)
    expect(reporter.track).not.toHaveBeenCalled()
  })
})
