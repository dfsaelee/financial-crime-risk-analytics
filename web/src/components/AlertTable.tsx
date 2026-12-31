import type { MouseEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import type { AlertSummary } from '../api/types'
import { formatMillionths, formatScore } from '../format'
import StatusBadge from './StatusBadge'

const SKELETON_ROWS = 4
const SKELETON_WIDTHS = [18, 70, 130, 110, 34, 50, 62]

/** Shows loading rows while `alerts` is undefined. */
export default function AlertTable({ alerts }: { alerts?: AlertSummary[] }) {
  return (
    <div className="table-wrap">
      <table className="data-table" aria-label="Alerts" aria-busy={!alerts}>
        <thead>
          <tr>
            <th scope="col" className="num">
              Rank
            </th>
            <th scope="col">Day</th>
            <th scope="col">Time (as recorded)</th>
            <th scope="col" className="num">
              Amount
            </th>
            <th scope="col">Format</th>
            <th scope="col" className="num">
              Model score
            </th>
            <th scope="col">Status</th>
          </tr>
        </thead>
        <tbody>
          {alerts ? alerts.map((a) => <AlertRow key={a.id} alert={a} />) : <LoadingRows />}
        </tbody>
      </table>
    </div>
  )
}

function AlertRow({ alert }: { alert: AlertSummary }) {
  const navigate = useNavigate()
  const url = `/alerts/${alert.id}`

  function openAlert(event: MouseEvent<HTMLTableRowElement>) {
    // The link handles its own clicks, including ctrl-click for a new tab.
    if ((event.target as Element).closest('a')) return
    if (event.ctrlKey || event.metaKey || event.shiftKey) return
    // Dragging to select text also ends in a click.
    if (window.getSelection()?.isCollapsed === false) return
    navigate(url)
  }

  return (
    <tr className="alert-row" onClick={openAlert}>
      <td className="num rank">
        <Link to={url} aria-label={`Rank ${alert.rank} on ${alert.day}`}>
          {alert.rank}
        </Link>
      </td>
      <td className="tabular soft">{alert.day}</td>
      <td className="tabular">{alert.timestamp}</td>
      <td className="num">
        {formatMillionths(alert.amount_millionths)}
        <span className="currency">{alert.currency}</span>
      </td>
      <td>{alert.format}</td>
      <td className="num">{formatScore(alert.score)}</td>
      <td>
        <StatusBadge status={alert.status} />
      </td>
    </tr>
  )
}

function LoadingRows() {
  return (
    <>
      <tr>
        <td colSpan={SKELETON_WIDTHS.length} className="soft">
          <span role="status">Loading alerts…</span>
        </td>
      </tr>
      {Array.from({ length: SKELETON_ROWS }, (_, row) => (
        <tr key={row} className="skeleton" aria-hidden="true">
          {SKELETON_WIDTHS.map((width, column) => (
            <td key={column}>
              <span style={{ width }} />
            </td>
          ))}
        </tr>
      ))}
    </>
  )
}
