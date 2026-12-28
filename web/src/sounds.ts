// Sons da sala, sintetizados com a Web Audio API (sem arquivos de áudio).

type Note = { freq: number; at: number; dur: number; gain?: number }

let ctx: AudioContext | null = null
let silenced = false

/** Enquanto está AFK a pessoa não ouve nada, nem os avisos da sala. */
export function setSoundsSilenced(value: boolean) {
  silenced = value
}

function audioContext(): AudioContext | null {
  if (ctx) return ctx
  const Ctor = window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
  if (!Ctor) return null
  ctx = new Ctor()
  return ctx
}

/** Toca uma sequência de notas senoidais com ataque e queda suaves (sem estalos). */
function play(notes: Note[]) {
  if (silenced) return
  try {
    const ac = audioContext()
    if (!ac) return
    if (ac.state === 'suspended') void ac.resume()
    const start = ac.currentTime + 0.01
    for (const n of notes) {
      const osc = ac.createOscillator()
      const gain = ac.createGain()
      const t0 = start + n.at
      const peak = n.gain ?? 0.15
      osc.type = 'sine'
      osc.frequency.setValueAtTime(n.freq, t0)
      gain.gain.setValueAtTime(0.0001, t0)
      gain.gain.exponentialRampToValueAtTime(peak, t0 + 0.015)
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + n.dur)
      osc.connect(gain).connect(ac.destination)
      osc.start(t0)
      osc.stop(t0 + n.dur + 0.02)
    }
  } catch {
    // sem áudio disponível: o som é só um complemento
  }
}

/** Alguém entrou na sala: dois tons subindo. */
export const playJoin = () =>
  play([
    { freq: 659.25, at: 0, dur: 0.18 },
    { freq: 880, at: 0.12, dur: 0.28 },
  ])

/** Microfone ligado: um "blip" agudo. */
export const playMicOn = () => play([{ freq: 880, at: 0, dur: 0.12, gain: 0.12 }])

/** Microfone desligado: um "blip" mais grave. */
export const playMicOff = () => play([{ freq: 440, at: 0, dur: 0.14, gain: 0.12 }])

/** Mensagem nova no chat: um toque único, curto e baixo (bem mais discreto que o de entrada). */
export const playChat = () => play([{ freq: 698.46, at: 0, dur: 0.09, gain: 0.05 }])
