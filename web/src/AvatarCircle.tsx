import { avatarColor, initials } from './avatar'

/** Círculo colorido com as iniciais da pessoa. */
export default function Avatar({ name, colorKey }: { name: string; colorKey: string }) {
  return (
    <div className="avatar" style={{ backgroundColor: avatarColor(colorKey) }} role="img" aria-label={`Avatar de ${name}`}>
      <span aria-hidden="true">{initials(name)}</span>
    </div>
  )
}
