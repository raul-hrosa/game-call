import { render, screen } from '@testing-library/react'
import { Track } from 'livekit-client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import VolumeTile from './VolumeTile'

let trackRef: unknown
let cameraOff = false
let attributes: Record<string, string> = {}

vi.mock('@livekit/components-react', () => ({
  ParticipantTile: () => <div data-testid="tile" />,
  useTrackRefContext: () => trackRef,
  useIsMuted: () => cameraOff,
  useParticipantAttributes: () => ({ attributes }),
}))

const participant = (isLocal: boolean) => ({ name: 'Ana', identity: 'Ana-1', isLocal, setVolume: vi.fn() })

beforeEach(() => {
  localStorage.clear()
  cameraOff = false
  attributes = {}
})

describe('VolumeTile', () => {
  it('card de câmera não tem controle de volume (fica na barra lateral)', () => {
    trackRef = { participant: participant(false), source: Track.Source.Camera }
    render(<VolumeTile />)
    expect(screen.getByTestId('tile')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Volume/ })).not.toBeInTheDocument()
  })

  it('card remoto de tela mostra o volume da tela', () => {
    trackRef = { participant: participant(false), source: Track.Source.ScreenShare }
    render(<VolumeTile />)
    expect(screen.getByRole('button', { name: 'Volume da tela de Ana' })).toBeInTheDocument()
  })

  it('a própria tela não tem controle de volume', () => {
    trackRef = { participant: participant(true), source: Track.Source.ScreenShare }
    render(<VolumeTile />)
    expect(screen.queryByRole('button', { name: /Volume/ })).not.toBeInTheDocument()
  })

  it('câmera desligada mostra o avatar com as iniciais', () => {
    cameraOff = true
    trackRef = { participant: { ...participant(true), name: 'Ana Souza' }, source: Track.Source.Camera }
    render(<VolumeTile />)
    expect(screen.getByRole('img', { name: 'Avatar de Ana Souza' })).toHaveTextContent('AS')
    // o fundo do card usa a mesma cor do avatar
    const wrap = screen.getByTestId('tile').parentElement!
    expect(wrap.style.getPropertyValue('--avatar-color')).toMatch(/^#[0-9a-f]{6}$/)
  })

  it('câmera ligada não mostra avatar', () => {
    trackRef = { participant: participant(false), source: Track.Source.Camera }
    render(<VolumeTile />)
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
  })

  it('a tela compartilhada nunca mostra avatar', () => {
    cameraOff = true
    trackRef = { participant: participant(false), source: Track.Source.ScreenShare }
    render(<VolumeTile />)
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
  })

  it('card de câmera de quem está AFK ganha o selo; o de tela não', () => {
    attributes = { afk: '1' }
    trackRef = { participant: participant(false), source: Track.Source.Camera }
    const { unmount } = render(<VolumeTile />)
    expect(screen.getByText('AFK')).toBeInTheDocument()
    unmount()
    trackRef = { participant: participant(false), source: Track.Source.ScreenShare }
    render(<VolumeTile />)
    expect(screen.queryByText('AFK')).not.toBeInTheDocument()
  })

  it('sem AFK não há selo', () => {
    trackRef = { participant: participant(false), source: Track.Source.Camera }
    render(<VolumeTile />)
    expect(screen.queryByText('AFK')).not.toBeInTheDocument()
  })
})
