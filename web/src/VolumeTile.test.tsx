import { render, screen } from '@testing-library/react'
import { Track } from 'livekit-client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import VolumeTile from './VolumeTile'

let trackRef: unknown

vi.mock('@livekit/components-react', () => ({
  ParticipantTile: () => <div data-testid="tile" />,
  useTrackRefContext: () => trackRef,
}))

const participant = (isLocal: boolean) => ({ name: 'Ana', identity: 'Ana-1', isLocal, setVolume: vi.fn() })

beforeEach(() => localStorage.clear())

describe('VolumeTile', () => {
  it('card remoto de câmera mostra o volume do microfone', () => {
    trackRef = { participant: participant(false), source: Track.Source.Camera }
    render(<VolumeTile />)
    expect(screen.getByTestId('tile')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Volume de Ana' })).toBeInTheDocument()
  })

  it('card remoto de tela mostra o volume da tela', () => {
    trackRef = { participant: participant(false), source: Track.Source.ScreenShare }
    render(<VolumeTile />)
    expect(screen.getByRole('button', { name: 'Volume da tela de Ana' })).toBeInTheDocument()
  })

  it('o próprio card não tem controle de volume', () => {
    trackRef = { participant: participant(true), source: Track.Source.Camera }
    render(<VolumeTile />)
    expect(screen.queryByRole('button', { name: /Volume/ })).not.toBeInTheDocument()
  })
})
