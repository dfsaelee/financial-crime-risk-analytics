import { isKnownStatus, statusLabel } from '../format'

export default function StatusBadge({ status }: { status: string }) {
  return (
    <span className={`badge status-${isKnownStatus(status) ? status : 'unknown'}`}>
      <span className="badge-dot" aria-hidden="true" />
      {statusLabel(status)}
    </span>
  )
}
