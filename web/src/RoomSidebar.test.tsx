import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Track } from 'livekit-client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import RoomSidebar from './RoomSidebar'

const raul = { identity: 'Raul-1', name: 'Raul', isLocal: true, setVolume: vi.fn() }
const ana = { identity: 'Ana-1', name: 'Ana', isLocal: false, setVolume: vi.fn() }
let attrs: Record<string, Record<string, string>> = {}
let sharing: string[] = []

vi.mock('@livekit/components-react', () => ({
  useParticipants: () => [ana, raul],
  useTracks: () => sharing.map((id) => ({ participant: { identity: id } })),
  useIsSpeaking: () => false,
  useIsMuted: () => false,
  useParticipantAttributes: ({ participant }: { participant: { identity: string } }) => ({
    attributes: attrs[participant.identity] ?? {},
  }),
}))

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
  attrs = {}
  sharing = []
})

describe('RoomSidebar', () => {
  it('lista você primeiro e só os outros têm volume', () => {
    render(<RoomSidebar />)
    const items = screen.getAllByRole('listitem')
    expect(items[0]).toHaveTextContent('Raul (você)')
    expect(items[1]).toHaveTextContent('Ana')
    expect(screen.getByRole('button', { name: 'Ajustar volume de Ana' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Ajustar volume de Raul' })).not.toBeInTheDocument()
  })

  it('mostra AFK no nome de quem está ausente e ao vivo em quem transmite', () => {
    attrs = { 'Ana-1': { afk: '1' } }
    sharing = ['Raul-1']
    render(<RoomSidebar />)
    expect(screen.getByText('AFK')).toBeInTheDocument()
    expect(screen.getByText('ao vivo')).toBeInTheDocument()
  })

  it('o volume do microfone vale desde o início e muda pelo controle', async () => {
    render(<RoomSidebar />)
    expect(ana.setVolume).toHaveBeenCalledWith(1, Track.Source.Microphone)
    await userEvent.click(screen.getByRole('button', { name: 'Ajustar volume de Ana' }))
    fireEvent.change(screen.getByRole('slider', { name: 'Volume de Ana' }), { target: { value: '50' } })
    expect(ana.setVolume).toHaveBeenLastCalledWith(0.5, Track.Source.Microphone)
    expect(screen.getByText('50%')).toBeInTheDocument()
  })

  it('silenciar para mim zera o volume e reativar devolve', async () => {
    render(<RoomSidebar />)
    await userEvent.click(screen.getByRole('button', { name: 'Ajustar volume de Ana' }))
    await userEvent.click(screen.getByRole('button', { name: 'Silenciar' }))
    expect(ana.setVolume).toHaveBeenLastCalledWith(0, Track.Source.Microphone)
    await userEvent.click(screen.getByRole('button', { name: 'Reativar' }))
    expect(ana.setVolume).toHaveBeenLastCalledWith(1, Track.Source.Microphone)
  })

  it('recolhido: some o nome, o volume continua valendo e a escolha é lembrada', async () => {
    const { unmount } = render(<RoomSidebar />)
    await userEvent.click(screen.getByRole('button', { name: 'Recolher menu' }))
    expect(screen.queryByText('Ana')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Expandir menu' })).toHaveAttribute('aria-expanded', 'false')
    expect(localStorage.getItem('vc.sidebar.collapsed')).toBe('1')
    unmount()
    render(<RoomSidebar />)
    expect(screen.getByRole('button', { name: 'Expandir menu' })).toBeInTheDocument()
  })
})
