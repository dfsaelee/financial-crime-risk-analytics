import type { MouseEvent } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'

/** Goes back in history when possible, because that restores the queue's filters and page. */
export default function BackLink() {
  const navigate = useNavigate()
  // 'default' means this alert was opened directly, so there is no queue to go back to.
  // The browser keeps the key in history.state, so a refresh does not reset it.
  const cameFromApp = useLocation().key !== 'default'

  function handleClick(event: MouseEvent) {
    const isPlainClick = !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey
    if (cameFromApp && isPlainClick) {
      event.preventDefault()
      navigate(-1)
    }
  }

  return (
    <Link className="back" to="/alerts" onClick={handleClick}>
      ‹ Back to queue
    </Link>
  )
}
