import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Track } from 'livekit-client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import RoomSidebar from './RoomSidebar'

const raul = { identity: 'Raul-1', name: 'Raul', isLocal: true, setVolume: vi.fn() }
const ana = { identity: 'Ana-1', name: 'Ana', isLocal: false, setVolume: vi.fn() }
let attrs: Record<string, Record<string, string>> = {}
let sharing: string[] = []
let isMuted = false

vi.mock('@livekit/components-react', () => ({
  useParticipants: () => [ana, raul],
  useTracks: () => sharing.map((id) => ({ participant: { identity: id } })),
  useIsSpeaking: () => false,
  useIsMuted: () => isMuted,
  useParticipantAttributes: ({ participant }: { participant: { identity: string } }) => ({
    attributes: attrs[participant.identity] ?? {},
  }),
}))

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
  attrs = {}
  sharing = []
  isMuted = false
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

  it('o estado vai no selo do avatar (e em texto só para leitor de tela)', () => {
    attrs = { 'Ana-1': { afk: '1' } }
    sharing = ['Raul-1']
    const { container } = render(<RoomSidebar />)
    expect(screen.getByText('AFK')).toHaveClass('sr-only')
    expect(screen.getByText('transmitindo a tela')).toHaveClass('sr-only')
    expect(container.querySelector('.member__badge--afk')).toBeInTheDocument()
    expect(container.querySelector('.member__badge--live')).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')[1]).toHaveClass('member--afk')
  })

  it('AFK tem prioridade sobre microfone desligado no selo', () => {
    attrs = { 'Ana-1': { afk: '1' } }
    isMuted = true
    const { container } = render(<RoomSidebar />)
    expect(container.querySelectorAll('.member__badge--afk')).toHaveLength(1)
    expect(container.querySelectorAll('.member__badge--mic')).toHaveLength(1) // só o Raul, que não está AFK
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
