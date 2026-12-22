import { Fragment, useEffect, useState, type FormEvent } from 'react'
import {
  adminLogin,
  ApiError,
  fetchAdminSessionEvents,
  fetchAdminSessions,
  type AdminEvent,
  type AdminRoom,
  type AdminSession,
} from './api'
import AdminRooms from './AdminRooms'
import { describeEvent, formatDuration } from './adminFormat'

const endLabels: Record<string, string> = {
  left: 'Saiu',
  aborted: 'Conexão caiu',
  timeout: 'Sem aviso de saída',
  reconciled: 'Saiu (estimado)',
}

const fmtDate = (d: Date) => d.toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'medium' })
const fmtTime = (d: Date) => d.toLocaleTimeString('pt-BR')

/** Área do administrador. O token fica só na memória: recarregar a página pede a senha de novo. */
export default function AdminPage() {
  const [token, setToken] = useState<string | null>(null)
  const [notice, setNotice] = useState('')

  if (!token) {
    return (
      <AdminLogin
        notice={notice}
        onLogin={(t) => {
          setNotice('')
          setToken(t)
        }}
      />
    )
  }
  return (
    <Dashboard
      token={token}
      onExit={(message) => {
        setNotice(message)
        setToken(null)
      }}
    />
  )
}

function Dashboard({ token, onExit }: { token: string; onExit: (message: string) => void }) {
  const [rooms, setRooms] = useState<AdminRoom[]>([])
  const [error, setError] = useState('')

  function handleError(err: unknown) {
    if (err instanceof ApiError && err.status === 401) onExit(err.message)
    else setError(err instanceof Error ? err.message : 'Erro inesperado.')
  }

  return (
    <main className="admin">
      <header className="admin__header">
        <h1>Administrador</h1>
        <div className="admin__actions">
          <button className="btn-ghost" onClick={() => onExit('')}>
            Sair
          </button>
        </div>
      </header>
      {error && (
        <p role="alert" className="admin__error">
          {error}
        </p>
      )}
      <AdminRooms
        token={token}
        rooms={rooms}
        onRooms={(list) => {
          setError('')
          setRooms(list)
        }}
        onError={handleError}
      />
      <SessionList token={token} onExit={onExit} rooms={rooms} />
    </main>
  )
}

function AdminLogin({ notice, onLogin }: { notice: string; onLogin: (token: string) => void }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      onLogin(await adminLogin(password))
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Erro inesperado.')
      setBusy(false)
    }
  }

  return (
    <main className="admin admin--login">
      <h1>Administrador</h1>
      <form onSubmit={submit} className="admin__form">
        <label htmlFor="admin-password">Senha de administrador</label>
        <input
          id="admin-password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
        />
        <button type="submit" disabled={busy || !password}>
          Entrar
        </button>
        {(error || notice) && <p role="alert">{error || notice}</p>}
      </form>
    </main>
  )
}

function SessionList({ token, onExit, rooms }: { token: string; onExit: (message: string) => void; rooms: AdminRoom[] }) {
  const [sessions, setSessions] = useState<AdminSession[]>([])
  const [nextBefore, setNextBefore] = useState<number | null>(null)
  const [openId, setOpenId] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [reloads, setReloads] = useState(0)

  function handleError(err: unknown) {
    if (err instanceof ApiError && err.status === 401) onExit(err.message)
    else setError(err instanceof Error ? err.message : 'Erro inesperado.')
  }

  function refresh() {
    setLoading(true)
    setError('')
    setReloads((n) => n + 1)
  }

  function loadMore(before: number) {
    setLoading(true)
    setError('')
    fetchAdminSessions(token, before)
      .then((page) => {
        setSessions((prev) => [...prev, ...page.sessions])
        setNextBefore(page.nextBefore)
      })
      .catch(handleError)
      .finally(() => setLoading(false))
  }

  // primeira página: ao entrar e a cada "Atualizar"
  useEffect(() => {
    let cancelled = false
    fetchAdminSessions(token)
      .then((page) => {
        if (cancelled) return
        setSessions(page.sessions)
        setNextBefore(page.nextBefore)
      })
      .catch((err) => !cancelled && handleError(err))
      .finally(() => !cancelled && setLoading(false))
    return () => {
      cancelled = true
    }
    // handleError muda a cada render; o que importa é o token e o pedido de atualizar
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, reloads])

  const roomNames = new Map(rooms.map((r) => [r.slug, r.name]))

  return (
    <section className="admin__history" aria-labelledby="history-title">
      <header className="admin__section-head">
        <h2 id="history-title">Histórico das sessões</h2>
        <div className="admin__actions">
          <button className="btn-ghost" onClick={refresh} disabled={loading}>
            Atualizar
          </button>
        </div>
      </header>
      {error && (
        <p role="alert" className="admin__error">
          {error}
        </p>
      )}
      <div className="admin__scroll">
      <table className="admin__table">
        <thead>
          <tr>
            <th>Nome</th>
            <th>Sala</th>
            <th>Entrada</th>
            <th>Saída</th>
            <th>Duração</th>
            <th>Fim</th>
            <th>Reconexões</th>
            <th>Erros</th>
          </tr>
        </thead>
        <tbody>
          {sessions.map((s) => (
            <Fragment key={s.id}>
              <tr>
                <td>
                  <button
                    className="admin__name"
                    aria-expanded={openId === s.id}
                    onClick={() => setOpenId(openId === s.id ? null : s.id)}
                  >
                    {s.name}
                  </button>
                </td>
                <td>{s.room ? (roomNames.get(s.room) ?? s.room) : '—'}</td>
                <td>{fmtDate(s.joinedAt)}</td>
                <td>{s.leftAt ? fmtDate(s.leftAt) : '—'}</td>
                <td>{s.leftAt ? formatDuration(s.leftAt.getTime() - s.joinedAt.getTime()) : <span className="badge badge--live">em andamento</span>}</td>
                <td>{endLabels[s.endReason] ?? ''}</td>
                <td>{s.reconnects}</td>
                <td>{s.mediaErrors}</td>
              </tr>
              {openId === s.id && (
                <tr>
                  <td colSpan={8}>
                    <Timeline token={token} sessionId={s.id} onError={handleError} />
                  </td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
      </div>
      {!loading && sessions.length === 0 && !error && <p className="admin__empty">Nenhuma sessão registrada ainda.</p>}
      {nextBefore !== null && (
        <button onClick={() => loadMore(nextBefore)} disabled={loading}>
          Carregar mais
        </button>
      )}
    </section>
  )
}

function Timeline({
  token,
  sessionId,
  onError,
}: {
  token: string
  sessionId: number
  onError: (err: unknown) => void
}) {
  const [events, setEvents] = useState<AdminEvent[] | null>(null)

  useEffect(() => {
    let cancelled = false
    fetchAdminSessionEvents(token, sessionId)
      .then((evs) => !cancelled && setEvents(evs))
      .catch((err) => !cancelled && onError(err))
    return () => {
      cancelled = true
    }
    // onError muda a cada render; o que importa é a sessão aberta
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, sessionId])

  if (events === null) return <p>Carregando…</p>
  if (events.length === 0) return <p>Nenhum evento registrado.</p>
  return (
    <ul className="admin__timeline">
      {events.map((e, i) => (
        <li key={i}>
          <time>{fmtTime(e.at)}</time> {describeEvent(e)}
        </li>
      ))}
    </ul>
  )
}
