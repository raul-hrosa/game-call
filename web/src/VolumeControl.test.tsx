import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Track } from 'livekit-client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import VolumeControl from './VolumeControl'
import { getVolume, setVolume } from './volume'

function fakeParticipant(name = 'Ana') {
  return { name, identity: `${name}-abcd`, setVolume: vi.fn() } as never
}

beforeEach(() => localStorage.clear())

describe('VolumeControl', () => {
  it('aplica o volume guardado ao montar', () => {
    setVolume('Ana', 'mic', { level: 0.3, muted: false })
    const p = fakeParticipant()
    render(<VolumeControl participant={p} source={Track.Source.Microphone} />)
    expect((p as { setVolume: ReturnType<typeof vi.fn> }).setVolume).toHaveBeenCalledWith(0.3, Track.Source.Microphone)
  })

  it('o slider muda o volume do participante e guarda', async () => {
    const p = fakeParticipant()
    render(<VolumeControl participant={p} source={Track.Source.Microphone} />)
    await userEvent.click(screen.getByRole('button', { name: 'Volume de Ana' }))
    const slider = screen.getByRole('slider', { name: 'Volume de Ana' })
    fireEvent.change(slider, { target: { value: '0' } })
    expect((p as { setVolume: ReturnType<typeof vi.fn> }).setVolume).toHaveBeenLastCalledWith(0, Track.Source.Microphone)
    expect(getVolume('Ana', 'mic').level).toBe(0)
  })

  it('Silenciar para mim zera o áudio e mantém o nível; reativar restaura', async () => {
    setVolume('Ana', 'mic', { level: 0.6, muted: false })
    const p = fakeParticipant()
    const sv = (p as { setVolume: ReturnType<typeof vi.fn> }).setVolume
    render(<VolumeControl participant={p} source={Track.Source.Microphone} />)
    await userEvent.click(screen.getByRole('button', { name: 'Volume de Ana' }))
    await userEvent.click(screen.getByRole('button', { name: 'Silenciar para mim' }))
    expect(sv).toHaveBeenLastCalledWith(0, Track.Source.Microphone)
    expect(getVolume('Ana', 'mic')).toEqual({ level: 0.6, muted: true })
    await userEvent.click(screen.getByRole('button', { name: 'Reativar o som' }))
    expect(sv).toHaveBeenLastCalledWith(0.6, Track.Source.Microphone)
  })

  it('tela compartilhada usa a origem ScreenShareAudio', () => {
    setVolume('Ana', 'screen', { level: 0.5, muted: false })
    const p = fakeParticipant()
    render(<VolumeControl participant={p} source={Track.Source.ScreenShareAudio} />)
    expect((p as { setVolume: ReturnType<typeof vi.fn> }).setVolume).toHaveBeenCalledWith(0.5, Track.Source.ScreenShareAudio)
  })

  it('marca o ícone como ativo quando alterado ou silenciado', () => {
    setVolume('Ana', 'mic', { level: 0.5, muted: false })
    render(<VolumeControl participant={fakeParticipant()} source={Track.Source.Microphone} />)
    expect(screen.getByRole('button', { name: 'Volume de Ana' }).closest('.vol')).toHaveClass('vol--active')
  })
})
