import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { listDays, replayDay } from '../api/client'
import type { DayStatus, ReplayDay } from '../api/types'
import { useApi } from '../api/useApi'
import { Empty, ErrorView, Loading } from '../components/StateViews'
import { formatCount } from '../evaluation/metrics'
import { formatDayName } from '../format'

const POLL_MS = 2000

const STATUS_TEXT: Record<DayStatus, string> = {
  ready: 'Ready',
  scoring: 'Scoring…',
  completed: 'Completed',
  failed: 'Failed',
}

const keyOf = (day: ReplayDay) => `${day.source_sha256} ${day.day}`
const nameOf = (day: ReplayDay) => `${formatDayName(day.day)}, ${day.dataset}`
const alertsUrl = (day: ReplayDay) => `/alerts?day=${day.day}`

const newestFirst = (a: ReplayDay, b: ReplayDay) =>
  b.day.localeCompare(a.day) || a.dataset.localeCompare(b.dataset)

export default function ReplayPage() {
  const { data, error, loading, reload, update } = useApi(listDays, [])
  const scoring = data?.find((day) => day.status === 'scoring')

  // One timer per response, so requests never overlap. A failed poll keeps the
  // old data, which still says scoring, so polling carries on.
  const isScoring = scoring !== undefined
  useEffect(() => {
    if (loading || !isScoring) return
    const timer = setTimeout(reload, POLL_MS)
    return () => clearTimeout(timer)
  }, [loading, isScoring, reload])

  // useApi hides the error while it retries; keep it so the message stays put.
  const [lastError, setLastError] = useState<Error>()
  if (!loading && error !== lastError) setLastError(error)

  // The job seen scoring on this visit. Only its outcome is announced.
  const [watched, setWatched] = useState<string>()
  if (scoring && watched !== keyOf(scoring)) setWatched(keyOf(scoring))
  const finished = scoring ? undefined : data?.find((day) => keyOf(day) === watched)

  const [pending, setPending] = useState(false)
  const [startError, setStartError] = useState<string>()
  // State updates too late to stop the second click of a double click.
  const starting = useRef(false)
  const heading = useRef<HTMLHeadingElement>(null)

  async function start(day: ReplayDay) {
    if (starting.current) return
    starting.current = true
    // The clicked button is about to be disabled, which would drop focus to <body>.
    heading.current?.focus()
    setPending(true)
    setStartError(undefined)
    setWatched(undefined)
    try {
      const accepted = await replayDay(day)
      update((days) => days.map((d) => (keyOf(d) === keyOf(accepted) ? accepted : d)))
    } catch (failure) {
      setStartError((failure as Error).message)
    }
    starting.current = false
    setPending(false)
    // Also discards any request sent before the POST, whose answer would be stale.
    reload()
  }

  function renderDays() {
    if (!data) {
      if (!error) return <Loading>Loading days…</Loading>
      return (
        <div className="table-wrap">
          <ErrorView title="Could not load the days" message={error.message} onRetry={reload} />
        </div>
      )
    }
    if (data.length === 0) {
      return (
        <div className="table-wrap">
          <Empty title="No days are prepared.">See the README to prepare them.</Empty>
        </div>
      )
    }
    return (
      <DayTable days={[...data].sort(newestFirst)} busy={pending || isScoring} onReplay={start} />
    )
  }

  return (
    <>
      <div className="page-head">
        <h1 ref={heading} tabIndex={-1}>
          Replay a day
        </h1>
        <p className="lead">
          Score one prepared day of payments. Its top 100 alerts are added to the queue.
        </p>
      </div>
      {/* Always rendered: screen readers only announce changes to an existing region. */}
      <div role="status">
        {scoring && (
          <p className="msg msg-ok">
            Scoring {formatCount(scoring.rows)} payments. This can take a minute or two. You can
            leave this page.
          </p>
        )}
        {finished?.status === 'completed' && (
          <p className="msg msg-ok">
            {formatDayName(finished.day)} is ready: {finished.alerts}{' '}
            {finished.alerts === 1 ? 'alert' : 'alerts'}.{' '}
            <Link to={alertsUrl(finished)}>View alerts</Link>
          </p>
        )}
        {finished?.status === 'failed' && (
          <p className="msg msg-err">
            {formatDayName(finished.day)} failed. {finished.error}
          </p>
        )}
        {/* Jobs live in the API's memory, so a restart returns the day to ready. */}
        {finished?.status === 'ready' && (
          <p className="msg msg-warn">
            {formatDayName(finished.day)} did not finish because the API restarted. You can replay
            it again.
          </p>
        )}
        {startError && !finished && <p className="msg msg-err">{startError}</p>}
        {data && lastError && lastError.message !== startError && (
          <p className="msg msg-warn">
            {lastError.message}
            {isScoring && ' Trying again.'}
          </p>
        )}
      </div>
      {renderDays()}
    </>
  )
}

interface DayTableProps {
  days: ReplayDay[]
  busy: boolean
  onReplay: (day: ReplayDay) => void
}

function DayTable({ days, busy, onReplay }: DayTableProps) {
  return (
    // Focusable so the keyboard can scroll it sideways on a narrow screen.
    <div className="table-wrap" role="region" aria-label="Days table" tabIndex={0}>
      <table className="data-table" aria-label="Days">
        <thead>
          <tr>
            <th scope="col">Day</th>
            <th scope="col">Dataset</th>
            <th scope="col" className="num">
              Payments
            </th>
            <th scope="col">Status</th>
            <th scope="col">Action</th>
          </tr>
        </thead>
        <tbody>
          {days.map((day) => (
            <tr key={keyOf(day)}>
              <th scope="row" className="tabular">
                {day.day}
              </th>
              <td>{day.dataset}</td>
              <td className="num">{formatCount(day.rows)}</td>
              <td className={day.status === 'failed' ? 'wrap' : undefined}>
                <span className="badge status-unknown">
                  <span className="badge-dot" aria-hidden="true" />
                  {STATUS_TEXT[day.status]}
                </span>
                {day.status === 'failed' && <p className="row-error">{day.error}</p>}
              </td>
              <td className="action">
                <DayAction day={day} busy={busy} onReplay={onReplay} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function DayAction({ day, busy, onReplay }: Omit<DayTableProps, 'days'> & { day: ReplayDay }) {
  if (day.status === 'completed') {
    return (
      <Link to={alertsUrl(day)} aria-label={`View alerts for ${nameOf(day)}`}>
        View alerts
      </Link>
    )
  }
  if (day.status === 'scoring') return null
  const text = day.status === 'failed' ? 'Try again' : 'Replay'
  return (
    <button
      type="button"
      className="btn"
      disabled={busy}
      aria-label={`${text} ${nameOf(day)}`}
      onClick={() => onReplay(day)}
    >
      {text}
    </button>
  )
}
