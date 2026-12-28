import { useIsMuted, useIsSpeaking, useParticipantAttributes, useParticipants, useTracks } from '@livekit/components-react'
import { Track, type Participant, type RemoteParticipant } from 'livekit-client'
import { useEffect, useState } from 'react'
import { avatarColor, initials } from './avatar'
import { isAfk } from './members'
import { effectiveVolume, getVolume, setVolume, type VolumeState } from './volume'

const COLLAPSED_KEY = 'vc.sidebar.collapsed'

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

function SpeakerIcon({ muted }: { muted: boolean }) {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M11 5L6 9H3v6h3l5 4V5z" />
      {muted ? <path d="M16 9l5 6M21 9l-5 6" /> : <path d="M15.5 8.5a5 5 0 0 1 0 7" />}
    </svg>
  )
}

function Badge({ kind }: { kind: 'afk' | 'mic' | 'live' }) {
  const common = { width: 10, height: 10, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 2.4, strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true } as const
  return (
    <span className={`member__badge member__badge--${kind}`} aria-hidden="true">
      <svg {...common}>
        {kind === 'afk' && <path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z" />}
        {kind === 'mic' && (
          <>
            <rect x="9" y="3" width="6" height="12" rx="3" />
            <path d="M5 11a7 7 0 0 0 14 0M12 18v3M4 4l16 16" />
          </>
        )}
        {kind === 'live' && (
          <>
            <rect x="3" y="4" width="18" height="12" rx="2" />
            <path d="M8 20h8M12 16v4" />
          </>
        )}
      </svg>
    </span>
  )
}

/** Volume de quem fala: vale sempre, com o menu aberto ou recolhido. */
function useMemberVolume(participant: Participant, name: string) {
  const [state, setState] = useState<VolumeState>(() => getVolume(name, 'mic'))
  useEffect(() => {
    if (participant.isLocal) return
    ;(participant as RemoteParticipant).setVolume(effectiveVolume(state), Track.Source.Microphone)
  }, [participant, state])
  function update(next: VolumeState) {
    setState(next)
    setVolume(name, 'mic', next)
  }
  return [state, update] as const
}

function Member({ participant, sharing, collapsed }: { participant: Participant; sharing: boolean; collapsed: boolean }) {
  const name = participant.name || participant.identity
  const remote = !participant.isLocal
  const speaking = useIsSpeaking(participant)
  const micMuted = useIsMuted({ participant, source: Track.Source.Microphone })
  const { attributes } = useParticipantAttributes({ participant })
  const afk = isAfk(attributes)
  const [vol, updateVol] = useMemberVolume(participant, name)
  const [open, setOpen] = useState(false)

  const silenced = vol.muted || vol.level === 0
  const level = Math.round(vol.level * 100)
  const volLabel = `Volume de ${name}`
  const color = avatarColor(participant.identity)
  // um selo só, por prioridade: AFK, microfone desligado, transmitindo a tela
  const badge = afk ? 'afk' : micMuted ? 'mic' : sharing ? 'live' : null
  const status = afk ? 'AFK' : micMuted ? 'microfone desligado' : sharing ? 'transmitindo a tela' : ''
  const mod = `${speaking && !afk ? ' member--speaking' : ''}${afk ? ' member--afk' : ''}`

  return (
    <li
      className={`member${mod}`}
      title={afk ? `${name} (AFK)` : name}
      style={{ '--avatar-color': color, '--vo': open || vol.muted || level !== 100 ? 1 : 0 } as React.CSSProperties}
    >
      <div className="member__line">
        <span className="member__av">
          <span className="member__avatar" style={{ background: color }} aria-hidden="true">
            {initials(name)}
          </span>
          {badge && <Badge kind={badge} />}
        </span>
        {!collapsed && (
          <>
            <span className="member__name">
              {name}
              {!remote && <span className="member__you"> (você)</span>}
            </span>
            {remote && (vol.muted || level !== 100) && <span className="member__tag">{vol.muted ? 'silenciado' : `${level}%`}</span>}
            {remote && (
              <button
                type="button"
                className={`member__vol${open ? ' member__vol--open' : ''}`}
                aria-label={`Ajustar volume de ${name}`}
                aria-expanded={open}
                onClick={() => setOpen((o) => !o)}
              >
                <SpeakerIcon muted={silenced} />
              </button>
            )}
          </>
        )}
        {status && <span className="sr-only">{status}</span>}
      </div>
      {!collapsed && remote && open && (
        <div className="member__slider">
          <input
            type="range"
            min={0}
            max={100}
            step={1}
            aria-label={volLabel}
            value={level}
            style={{ background: `linear-gradient(90deg, #4ade80 ${vol.muted ? 0 : level}%, #2a2a30 ${vol.muted ? 0 : level}%)` }}
            onChange={(e) => updateVol({ level: Number(e.target.value) / 100, muted: false })}
          />
          <button type="button" onClick={() => updateVol({ ...vol, muted: !vol.muted })}>
            {vol.muted ? 'Reativar' : 'Silenciar'}
          </button>
        </div>
      )}
    </li>
  )
}

export default function RoomSidebar() {
  const [collapsed, setCollapsed] = useState(readCollapsed)
  const participants = useParticipants()
  const screens = useTracks([Track.Source.ScreenShare])
  const sharing = new Set(screens.map((t) => t.participant.identity))
  const ordered = [...participants].sort((a, b) => Number(b.isLocal) - Number(a.isLocal))

  function toggle() {
    const next = !collapsed
    setCollapsed(next)
    try {
      localStorage.setItem(COLLAPSED_KEY, next ? '1' : '0')
    } catch {
      // sem armazenamento: vale só nesta sessão
    }
  }

  return (
    <aside className={`sidebar${collapsed ? ' sidebar--collapsed' : ''}`} aria-label="Participantes">
      <div className="sidebar__head">
        {!collapsed && <h1>sala</h1>}
        <button type="button" className="sidebar__toggle" aria-label={collapsed ? 'Expandir menu' : 'Recolher menu'} aria-expanded={!collapsed} onClick={toggle}>
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M15 6l-6 6 6 6" />
          </svg>
        </button>
      </div>
      {!collapsed && <p className="sidebar__label">NA SALA</p>}
      <ul className="sidebar__list">
        {ordered.map((p) => (
          <Member key={p.identity} participant={p} sharing={sharing.has(p.identity)} collapsed={collapsed} />
        ))}
      </ul>
      <p className="sidebar__foot">{collapsed ? ordered.length : `${ordered.length} na sala`}</p>
    </aside>
  )
}
