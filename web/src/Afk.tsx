import { useRoomContext } from '@livekit/components-react'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { AfkContext, useAfk } from './afkContext'
import { reportError } from './errorReporting'
import { AFK_ATTR } from './members'
import { setSoundsSilenced } from './sounds'

function MoonIcon({ size = 18 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z" />
    </svg>
  )
}

/**
 * AFK: desliga o próprio microfone, a câmera e a tela, para de ouvir a sala
 * (o RoomAudioRenderer fica mudo) e avisa os outros pelo atributo `afk` do participante.
 * Ao voltar, o microfone e a câmera retornam ao que estavam antes.
 */
export function AfkProvider({ children }: { children: ReactNode }) {
  const room = useRoomContext()
  const [afk, setAfk] = useState(false)
  const before = useRef({ mic: false, cam: false })
  const busy = useRef(false)

  useEffect(() => {
    setSoundsSilenced(afk)
    return () => setSoundsSilenced(false)
  }, [afk])

  const toggle = useCallback(async () => {
    if (busy.current) return
    busy.current = true
    const me = room.localParticipant
    const run = async (p: Promise<unknown>) => {
      try {
        await p
      } catch (e) {
        reportError(e)
      }
    }
    try {
      if (!afk) {
        before.current = { mic: me.isMicrophoneEnabled, cam: me.isCameraEnabled }
        setAfk(true)
        await run(me.setAttributes({ [AFK_ATTR]: '1' }))
        await Promise.all([
          run(me.setMicrophoneEnabled(false)),
          run(me.setCameraEnabled(false)),
          run(me.setScreenShareEnabled(false)),
        ])
      } else {
        setAfk(false)
        await run(me.setAttributes({ [AFK_ATTR]: '' }))
        await Promise.all([
          before.current.mic ? run(me.setMicrophoneEnabled(true)) : undefined,
          before.current.cam ? run(me.setCameraEnabled(true)) : undefined,
        ])
      }
    } finally {
      busy.current = false
    }
  }, [room, afk])

  const value = useMemo(() => ({ afk, toggle: () => void toggle() }), [afk, toggle])
  return <AfkContext.Provider value={value}>{children}</AfkContext.Provider>
}

export function AfkButton() {
  const { afk, toggle } = useAfk()
  return (
    <button type="button" className={`afk-btn${afk ? ' afk-btn--on' : ''}`} aria-pressed={afk} onClick={toggle}>
      <MoonIcon />
      AFK
    </button>
  )
}

/** Cobre o palco enquanto o próprio usuário está AFK. */
export function AfkOverlay() {
  const { afk, toggle } = useAfk()
  if (!afk) return null
  return (
    <div className="afk-overlay" role="status">
      <span className="afk-overlay__icon">
        <MoonIcon size={26} />
      </span>
      <h2>Você está AFK</h2>
      <p>Seu microfone e sua câmera estão desligados e você não ouve a sala. Os outros veem que você está ausente.</p>
      <button type="button" onClick={toggle}>
        Voltar para a sala
      </button>
    </div>
  )
}
