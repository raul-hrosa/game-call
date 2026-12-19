import type { RemoteParticipant } from 'livekit-client'
import { Track } from 'livekit-client'
import { useEffect, useRef, useState } from 'react'
import { effectiveVolume, getVolume, setVolume, type VolumeState } from './volume'

type Props = {
  participant: RemoteParticipant
  source: Track.Source.Microphone | Track.Source.ScreenShareAudio
}

function SpeakerIcon({ muted }: { muted: boolean }) {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5" />
      {muted ? (
        <>
          <line x1="23" y1="9" x2="17" y2="15" />
          <line x1="17" y1="9" x2="23" y2="15" />
        </>
      ) : (
        <path d="M15.5 8.5a5 5 0 0 1 0 7M19 5a10 10 0 0 1 0 14" />
      )}
    </svg>
  )
}

export default function VolumeControl({ participant, source }: Props) {
  const key = source === Track.Source.ScreenShareAudio ? 'screen' : 'mic'
  const name = participant.name || participant.identity
  const [state, setState] = useState<VolumeState>(() => getVolume(name, key))
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)

  useEffect(() => {
    participant.setVolume(effectiveVolume(state), source)
  }, [participant, source, state])

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (root.current && !root.current.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  function update(next: VolumeState) {
    setState(next)
    setVolume(name, key, next)
  }

  const label = source === Track.Source.ScreenShareAudio ? `Volume da tela de ${name}` : `Volume de ${name}`
  const active = state.muted || state.level < 1

  return (
    <div ref={root} className={`vol${active ? ' vol--active' : ''}${open ? ' vol--open' : ''}`}>
      <button type="button" className="vol__btn" aria-label={label} aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <SpeakerIcon muted={state.muted || state.level === 0} />
      </button>
      {open && (
        <div className="vol__pop" role="group" aria-label={label}>
          <input
            type="range"
            min={0}
            max={100}
            step={1}
            aria-label={label}
            value={Math.round(state.level * 100)}
            onChange={(e) => update({ level: Number(e.target.value) / 100, muted: false })}
          />
          <span className="vol__pct">{state.muted ? 'Mudo' : `${Math.round(state.level * 100)}%`}</span>
          <button type="button" className="vol__mute" onClick={() => update({ ...state, muted: !state.muted })}>
            {state.muted ? 'Reativar o som' : 'Silenciar para mim'}
          </button>
        </div>
      )}
    </div>
  )
}
