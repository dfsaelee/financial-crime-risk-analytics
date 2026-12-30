import type { ReactNode } from 'react'

export function Loading({ children }: { children: ReactNode }) {
  return (
    <p className="state" role="status">
      {children}
    </p>
  )
}

interface EmptyProps {
  title: string
  children?: ReactNode
  action?: ReactNode
}

export function Empty({ title, children, action }: EmptyProps) {
  return (
    <div className="state">
      <p className="state-title">{title}</p>
      {children}
      {action && <div className="actions">{action}</div>}
    </div>
  )
}

interface ErrorViewProps {
  title: string
  message: string
  onRetry: () => void
}

export function ErrorView({ title, message, onRetry }: ErrorViewProps) {
  return (
    <div className="state" role="alert">
      <p className="state-title">{title}</p>
      {message}
      <div className="actions">
        <button type="button" className="btn btn-primary" onClick={onRetry}>
          Retry
        </button>
      </div>
    </div>
  )
}
