import type { AdminEvent } from './api'

/** "45 s", "12 min", "2 h 05 min". */
export function formatDuration(ms: number): string {
  const totalSeconds = Math.max(0, Math.floor(ms / 1000))
  if (totalSeconds < 60) return `${totalSeconds} s`
  const totalMinutes = Math.floor(totalSeconds / 60)
  if (totalMinutes < 60) return `${totalMinutes} min`
  const h = Math.floor(totalMinutes / 60)
  const m = totalMinutes % 60
  return `${h} h ${String(m).padStart(2, '0')} min`
}

const quality: Record<string, string> = {
  excellent: 'ótima',
  good: 'boa',
  poor: 'ruim',
  lost: 'perdida',
  unknown: 'desconhecida',
}
const deviceKind: Record<string, string> = {
  audioinput: 'microfone',
  videoinput: 'câmera',
  audiooutput: 'saída de áudio',
}
const failure: Record<string, string> = {
  PermissionDenied: 'permissão negada',
  NotFound: 'dispositivo não encontrado',
  DeviceInUse: 'dispositivo em uso',
}

/** Frase em português para uma linha da linha do tempo. */
export function describeEvent(e: AdminEvent): string {
  const d = e.detail
  switch (e.type) {
    case 'reconnecting':
      return 'Conexão caiu, tentando reconectar'
    case 'reconnected':
      return 'Conexão voltou'
    case 'connection_quality':
      return `Qualidade da conexão: ${quality[d.quality] ?? d.quality ?? 'desconhecida'}`
    case 'media_error':
      return `Erro de ${deviceKind[d.kind] ?? 'dispositivo'}: ${failure[d.reason] ?? 'erro desconhecido'}`
    case 'device_changed':
      return `Trocou de ${deviceKind[d.kind] ?? 'dispositivo'}`
    default:
      return e.type
  }
}
