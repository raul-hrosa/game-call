import { useEffect, useState, type FormEvent } from 'react'
import {
  createAdminRoom,
  deleteAdminRoom,
  endAdminRoom,
  fetchAdminRooms,
  updateAdminRoom,
  type AdminRoom,
  type RoomChanges,
} from './api'

/** O link que o administrador manda aos amigos: abre direto a sala. */
export const roomLink = (slug: string) => `${window.location.origin}/r/${encodeURIComponent(slug)}`

type Props = {
  token: string
  rooms: AdminRoom[]
  onRooms: (rooms: AdminRoom[]) => void
  onError: (err: unknown) => void
}

/** Cria e gerencia as salas: link, senha, limite, abrir/fechar, encerrar e apagar. */
export default function AdminRooms({ token, rooms, onRooms, onError }: Props) {
  const [loading, setLoading] = useState(true)
  const [reloads, setReloads] = useState(0)
  const [editing, setEditing] = useState<string | null>(null)
  const [message, setMessage] = useState('')
  const [copied, setCopied] = useState('')

  useEffect(() => {
    let cancelled = false
    fetchAdminRooms(token)
      .then((list) => !cancelled && onRooms(list))
      .catch((err) => !cancelled && onError(err))
      .finally(() => !cancelled && setLoading(false))
    return () => {
      cancelled = true
    }
    // onRooms e onError mudam a cada render; o que importa é o token e o pedido de atualizar
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, reloads])

  const replace = (room: AdminRoom) => onRooms(rooms.map((r) => (r.slug === room.slug ? room : r)))

  async function run(action: () => Promise<void>) {
    setMessage('')
    try {
      await action()
    } catch (err) {
      onError(err)
    }
  }

  const toggleOpen = (r: AdminRoom) =>
    run(async () => replace(await updateAdminRoom(token, r.slug, { open: !r.open })))

  const end = (r: AdminRoom) =>
    run(async () => {
      if (!window.confirm(`Encerrar "${r.name}"? Todos serão desconectados e a sala ficará fechada.`)) return
      replace(await endAdminRoom(token, r.slug))
      setMessage(`"${r.name}" foi encerrada e está fechada para novas entradas.`)
    })

  const remove = (r: AdminRoom) =>
    run(async () => {
      if (!window.confirm(`Apagar "${r.name}"? O link deixa de funcionar e todos serão desconectados.`)) return
      await deleteAdminRoom(token, r.slug)
      onRooms(rooms.filter((x) => x.slug !== r.slug))
      setMessage(`"${r.name}" foi apagada.`)
    })

  async function copy(slug: string) {
    try {
      await navigator.clipboard.writeText(roomLink(slug))
      setCopied(slug)
    } catch {
      setCopied('') // sem permissão para a área de transferência: o link continua visível para copiar à mão
    }
  }

  return (
    <section className="admin__rooms" aria-labelledby="rooms-title">
      <header className="admin__section-head">
        <h2 id="rooms-title">Salas</h2>
        <button
          className="btn-ghost"
          onClick={() => {
            setLoading(true)
            setReloads((n) => n + 1)
          }}
          disabled={loading}
        >
          Atualizar salas
        </button>
      </header>
      <NewRoomForm
        token={token}
        onCreated={(room) => {
          onRooms([room, ...rooms])
          setMessage(`Sala "${room.name}" criada. Copie o link abaixo e mande aos seus amigos.`)
        }}
        onError={onError}
      />
      {message && (
        <p role="status" className="admin__notice">
          {message}
        </p>
      )}
      <div className="room-grid">
        {rooms.map((r) => (
          <RoomCard
            key={r.slug}
            room={r}
            editing={editing === r.slug}
            copied={copied === r.slug}
            onCopy={() => void copy(r.slug)}
            onToggle={() => void toggleOpen(r)}
            onEnd={() => void end(r)}
            onDelete={() => void remove(r)}
            onEdit={() => setEditing(editing === r.slug ? null : r.slug)}
            onSave={(changes) =>
              run(async () => {
                replace(await updateAdminRoom(token, r.slug, changes))
                setEditing(null)
                setMessage(`Sala "${changes.name ?? r.name}" atualizada.`)
              })
            }
          />
        ))}
      </div>
      {!loading && rooms.length === 0 && <p className="admin__empty">Nenhuma sala criada ainda. Crie a primeira acima.</p>}
    </section>
  )
}

function RoomCard(props: {
  room: AdminRoom
  editing: boolean
  copied: boolean
  onCopy: () => void
  onToggle: () => void
  onEnd: () => void
  onDelete: () => void
  onEdit: () => void
  onSave: (changes: RoomChanges) => Promise<void>
}) {
  const { room: r } = props
  return (
    <article className="room-card">
      <header className="room-card__head">
        <h3>{r.name}</h3>
        <span className={r.open ? 'badge badge--ok' : 'badge badge--off'}>{r.open ? 'Aberta' : 'Fechada'}</span>
      </header>
      <div className="room-card__link">
        <input readOnly aria-label={`Link de ${r.name}`} value={roomLink(r.slug)} onFocus={(e) => e.target.select()} />
        <button onClick={props.onCopy} aria-label={`Copiar link de ${r.name}`}>
          {props.copied ? 'Copiado!' : 'Copiar'}
        </button>
      </div>
      <dl className="room-card__stats">
        <div>
          <dt>Na chamada</dt>
          <dd>{r.active}</dd>
        </div>
        <div>
          <dt>Limite</dt>
          <dd>{r.maxParticipants > 0 ? r.maxParticipants : 'sem limite'}</dd>
        </div>
      </dl>
      <div className="room-card__actions">
        <button className="btn-ghost" onClick={props.onToggle} aria-label={`${r.open ? 'Fechar' : 'Abrir'} ${r.name}`}>
          {r.open ? 'Fechar' : 'Abrir'}
        </button>
        <button className="btn-ghost" onClick={props.onEdit} aria-expanded={props.editing} aria-label={`Editar ${r.name}`}>
          Editar
        </button>
        <button className="btn-danger" onClick={props.onEnd} aria-label={`Encerrar ${r.name}`}>
          Encerrar
        </button>
        <button className="btn-danger" onClick={props.onDelete} aria-label={`Apagar ${r.name}`}>
          Apagar
        </button>
      </div>
      {props.editing && <EditRoomForm room={r} onSave={props.onSave} />}
    </article>
  )
}

function EditRoomForm({ room, onSave }: { room: AdminRoom; onSave: (changes: RoomChanges) => Promise<void> }) {
  const [name, setName] = useState(room.name)
  const [password, setPassword] = useState('')
  const [max, setMax] = useState(String(room.maxParticipants))
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    const changes: RoomChanges = { name: name.trim(), maxParticipants: Number(max) || 0 }
    if (password) changes.password = password
    await onSave(changes)
    setBusy(false)
  }

  return (
    <form onSubmit={submit} className="admin__inline-form admin__inline-form--edit" aria-label={`Editar ${room.name}`}>
      <label>
        Nome
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={40} />
      </label>
      <label>
        Nova senha (deixe vazio para manter)
        <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
      </label>
      <label>
        Limite de pessoas (0 = sem limite)
        <input type="number" min={0} max={1000} value={max} onChange={(e) => setMax(e.target.value)} />
      </label>
      <button type="submit" disabled={busy || !name.trim()}>
        Salvar
      </button>
    </form>
  )
}

function NewRoomForm({
  token,
  onCreated,
  onError,
}: {
  token: string
  onCreated: (room: AdminRoom) => void
  onError: (err: unknown) => void
}) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [max, setMax] = useState('0')
  const [slug, setSlug] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    try {
      const room = await createAdminRoom(token, {
        name: name.trim(),
        password,
        slug: slug.trim(),
        maxParticipants: Number(max) || 0,
      })
      setName('')
      setPassword('')
      setSlug('')
      setMax('0')
      onCreated(room)
    } catch (err) {
      onError(err)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} className="admin__inline-form admin__new" aria-label="Nova sala">
      <label>
        Nome da sala
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={40} />
      </label>
      <label>
        Senha da sala
        <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
      </label>
      <label>
        Limite de pessoas (0 = sem limite)
        <input type="number" min={0} max={1000} value={max} onChange={(e) => setMax(e.target.value)} />
      </label>
      <label>
        Endereço do link (opcional)
        <input value={slug} onChange={(e) => setSlug(e.target.value)} placeholder="gerado automaticamente" />
      </label>
      <button type="submit" disabled={busy || !name.trim() || password.length < 4}>
        Criar sala
      </button>
    </form>
  )
}
