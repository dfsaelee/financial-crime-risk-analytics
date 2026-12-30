import { Link } from 'react-router-dom'

export default function NotFoundPage() {
  return (
    <div className="state">
      <h1 className="state-title">Page not found</h1>
      <div className="actions">
        <Link className="btn" to="/alerts">
          Go to alert queue
        </Link>
      </div>
    </div>
  )
}
