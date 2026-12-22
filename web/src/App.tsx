import { useEffect, useState } from 'react'
import AdminPage from './AdminPage'
import { ApiError, fetchRoomInfo, fetchToken, type RoomInfo, type TokenResponse } from './api'
import JoinPage, { type JoinChoices } from './JoinPage'
import RoomPage from './RoomPage'

type Session = { auth: TokenResponse; choices: JoinChoices }

/** O código da sala em /r/<código>, ou null se o endereço não é de uma sala. */
function roomSlug(pathname: string): string | null {
  const m = /^\/r\/([^/]+)\/?$/.exec(pathname)
  return m ? decodeURIComponent(m[1]) : null
}

export default function App() {
  const path = window.location.pathname
  if (path.replace(/\/+$/, '') === '/admin') return <AdminPage />
  const slug = roomSlug(path)
  if (slug) return <Room slug={slug} />
  return (
    <main className="join">
      <h1>Videochamada</h1>
      <p>Para entrar, use o link da sala que você recebeu.</p>
    </main>
  )
}

function Room({ slug }: { slug: string }) {
  const [info, setInfo] = useState<RoomInfo | null>(null)
  const [loadError, setLoadError] = useState('')
  const [session, setSession] = useState<Session | null>(null)

  useEffect(() => {
    let cancelled = false
    fetchRoomInfo(slug)
      .then((i) => !cancelled && setInfo(i))
      .catch((e) => !cancelled && setLoadError(e instanceof ApiError ? e.message : 'Erro inesperado.'))
    return () => {
      cancelled = true
    }
  }, [slug])

  async function join(choices: JoinChoices, password: string) {
    const auth = await fetchToken(slug, choices.username, password)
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
  if (loadError) {
    return (
      <main className="join">
        <h1>Sala indisponível</h1>
        <p role="alert">{loadError}</p>
      </main>
    )
  }
  if (!info) {
    return (
      <main className="join">
        <p>Carregando…</p>
      </main>
    )
  }
  return <JoinPage roomName={info.name} closed={!info.open} onJoin={join} />
}
