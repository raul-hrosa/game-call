import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AfkButton, AfkOverlay, AfkProvider } from './Afk'

const me = {
  isMicrophoneEnabled: true,
  isCameraEnabled: true,
  setAttributes: vi.fn(async () => {}),
  setMicrophoneEnabled: vi.fn(async () => undefined),
  setCameraEnabled: vi.fn(async () => undefined),
  setScreenShareEnabled: vi.fn(async () => undefined),
}

vi.mock('@livekit/components-react', () => ({
  useRoomContext: () => ({ localParticipant: me }),
}))
vi.mock('./errorReporting', () => ({ reportError: vi.fn() }))

function setup() {
  render(
    <AfkProvider>
      <AfkButton />
      <AfkOverlay />
    </AfkProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  me.isMicrophoneEnabled = true
  me.isCameraEnabled = true
})

describe('AFK', () => {
  it('ao entrar: desliga microfone, câmera e tela, avisa a sala e mostra o aviso', async () => {
    setup()
    await userEvent.click(screen.getByRole('button', { name: 'AFK' }))
    await waitFor(() => expect(me.setScreenShareEnabled).toHaveBeenCalledWith(false))
    expect(me.setAttributes).toHaveBeenCalledWith({ afk: '1' })
    expect(me.setMicrophoneEnabled).toHaveBeenCalledWith(false)
    expect(me.setCameraEnabled).toHaveBeenCalledWith(false)
    expect(screen.getByText('Você está AFK')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'AFK' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('ao voltar: limpa o aviso e religa só o que estava ligado', async () => {
    me.isCameraEnabled = false
    setup()
    await userEvent.click(screen.getByRole('button', { name: 'AFK' }))
    await waitFor(() => expect(me.setMicrophoneEnabled).toHaveBeenCalledWith(false))
    me.isMicrophoneEnabled = false
    await userEvent.click(screen.getByRole('button', { name: 'Voltar para a sala' }))
    await waitFor(() => expect(me.setAttributes).toHaveBeenLastCalledWith({ afk: '' }))
    await waitFor(() => expect(me.setMicrophoneEnabled).toHaveBeenLastCalledWith(true))
    expect(me.setCameraEnabled).not.toHaveBeenCalledWith(true)
    expect(screen.queryByText('Você está AFK')).not.toBeInTheDocument()
  })

  it('se avisar a sala falhar, ainda assim desliga a mídia', async () => {
    me.setAttributes.mockRejectedValueOnce(new Error('sem permissão'))
    setup()
    await userEvent.click(screen.getByRole('button', { name: 'AFK' }))
    await waitFor(() => expect(me.setMicrophoneEnabled).toHaveBeenCalledWith(false))
    expect(me.setCameraEnabled).toHaveBeenCalledWith(false)
  })
})
