export type VolumeSource = 'mic' | 'screen'
export type VolumeState = { level: number; muted: boolean }

const KEY = 'vc.volumes.v1'
const DEFAULT: VolumeState = { level: 1, muted: false }

function readAll(): Record<string, VolumeState> {
  try {
    const raw = localStorage.getItem(KEY)
    const parsed = raw ? JSON.parse(raw) : {}
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

const clamp = (n: number) => Math.min(1, Math.max(0, n))

export function getVolume(name: string, source: VolumeSource): VolumeState {
  const v = readAll()[`${name}|${source}`]
  if (!v || typeof v.level !== 'number') return { ...DEFAULT }
  return { level: clamp(v.level), muted: Boolean(v.muted) }
}

export function setVolume(name: string, source: VolumeSource, state: VolumeState): void {
  const all = readAll()
  all[`${name}|${source}`] = { level: clamp(state.level), muted: state.muted }
  try {
    localStorage.setItem(KEY, JSON.stringify(all))
  } catch {
    // armazenamento indisponível: o volume vale só nesta sessão
  }
}

export function effectiveVolume(state: VolumeState): number {
  return state.muted ? 0 : state.level
}
