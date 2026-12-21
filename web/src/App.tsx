import { useState } from 'react'
import AdminPage from './AdminPage'
import { fetchToken, type TokenResponse } from './api'
import JoinPage, { type JoinChoices } from './JoinPage'
import RoomPage from './RoomPage'

type Session = { auth: TokenResponse; choices: JoinChoices }

export default function App() {
  if (window.location.pathname.replace(/\/+$/, '') === '/admin') return <AdminPage />
  return <Room />
}

function Room() {
  const [session, setSession] = useState<Session | null>(null)

  async function join(choices: JoinChoices, password: string) {
    const auth = await fetchToken(choices.username, password)
    setSession({ auth, choices })
  }

  if (session) {
    return (
      <RoomPage
        token={session.auth.token}
        serverUrl={session.auth.url}
        choices={session.choices}
        onDisconnected={() => setSession(null)}
      />
    )
  }
  return <JoinPage onJoin={join} />
}
