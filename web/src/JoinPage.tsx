import { PreJoin, type LocalUserChoices } from '@livekit/components-react'
import { useState } from 'react'

export type JoinChoices = LocalUserChoices

type Props = {
  onJoin: (choices: JoinChoices, password: string) => Promise<void>
}

export default function JoinPage({ onJoin }: Props) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')

  async function submit(choices: JoinChoices) {
    if (!password.trim()) {
      setError('Digite a senha da sala.')
      return
    }
    setError('')
    try {
      await onJoin(choices, password)
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Erro inesperado.')
    }
  }

  return (
    <main className="join" data-lk-theme="default">
      <h1>Sala dos amigos</h1>
      <div className="join__password">
        <label htmlFor="senha">Senha da sala</label>
        <input
          id="senha"
          type="password"
          value={password}
          autoComplete="off"
          onChange={(e) => setPassword(e.target.value)}
        />
        {error && (
          <p className="join__error" role="alert">
            {error}
          </p>
        )}
      </div>
      <PreJoin
        defaults={{ videoEnabled: false, audioEnabled: true }}
        joinLabel="Entrar na sala"
        micLabel="Microfone"
        camLabel="Câmera"
        userLabel="Seu nome"
        persistUserChoices
        onSubmit={(c) => void submit(c)}
        onError={(e) => console.error('PreJoin:', e)}
      />
    </main>
  )
}
