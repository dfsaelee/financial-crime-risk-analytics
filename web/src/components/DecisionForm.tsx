import { type Ref, type SubmitEvent, useEffect, useId, useRef, useState } from 'react'
import { ApiError, postDecision } from '../api/client'
import type { AlertStatus, DecisionAction } from '../api/types'
import {
  ACTION_LABELS,
  ALLOWED_ACTIONS,
  isKnownStatus,
  MAX_NOTE_LENGTH,
  noteLength,
  statusLabel,
  trimNote,
} from '../format'
import Card from './Card'
import StatusBadge from './StatusBadge'

type Outcome = { kind: 'recorded' } | { kind: 'conflict' } | { kind: 'failed'; message: string }

interface Props {
  alertId: number
  status: AlertStatus
  /** The alert is being refetched, so `status` may be out of date. */
  refreshing: boolean
  /** Why the last refetch failed. `status` stays out of date until one succeeds. */
  refreshError?: string
  onRefresh: () => void
}

export default function DecisionForm(props: Props) {
  const { alertId, status, refreshing, refreshError, onRefresh } = props
  const [action, setAction] = useState<DecisionAction>()
  const [note, setNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [outcome, setOutcome] = useState<Outcome>()
  const inFlight = useRef(false)
  const outcomeRef = useRef<HTMLDivElement>(null)

  // The button that had focus is disabled or gone by now, so take focus to the result.
  useEffect(() => {
    if (outcome) outcomeRef.current?.focus()
  }, [outcome])

  const allowed = ALLOWED_ACTIONS[status] ?? []
  // A refetch can remove the chosen action from the list.
  const chosen = action && allowed.includes(action) ? action : undefined
  const length = noteLength(note)
  const locked = saving || refreshing || refreshError !== undefined
  const canSubmit = !locked && chosen !== undefined && length >= 1 && length <= MAX_NOTE_LENGTH

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault()
    // The ref also stops a second submit that arrives before React re-renders.
    if (!canSubmit || inFlight.current) return
    inFlight.current = true
    setSaving(true)
    setOutcome(undefined)
    try {
      await postDecision(alertId, chosen, trimNote(note))
      setAction(undefined)
      setNote('')
      setOutcome({ kind: 'recorded' })
      onRefresh()
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setOutcome({ kind: 'conflict' })
        onRefresh()
      } else {
        setOutcome({ kind: 'failed', message: (error as Error).message })
      }
    } finally {
      inFlight.current = false
      setSaving(false)
    }
  }

  function retryRefresh() {
    onRefresh()
    outcomeRef.current?.focus()
  }

  return (
    <Card title="Decision">
      {outcome && (
        <OutcomeMessage
          ref={outcomeRef}
          outcome={outcome}
          isLatest={!refreshing && refreshError === undefined}
        />
      )}
      {refreshError !== undefined && (
        <div className="msg msg-err" role="alert">
          The latest version of this alert could not be loaded. {refreshError}
          <button type="button" className="btn" onClick={retryRefresh}>
            Retry
          </button>
        </div>
      )}
      {allowed.length === 0 ? (
        <>
          <div className="final">
            <StatusBadge status={status} />
            {isKnownStatus(status)
              ? 'Final decision recorded. No further actions.'
              : 'No actions are available for this status.'}
          </div>
          {length > 0 && <UnsavedNote note={note} />}
        </>
      ) : (
        <form onSubmit={handleSubmit} aria-busy={saving}>
          <fieldset className="choices" disabled={locked}>
            <legend>Action (current status: {statusLabel(status)})</legend>
            {allowed.map((option) => (
              <label key={option} className="choice">
                <input
                  type="radio"
                  name="action"
                  value={option}
                  checked={chosen === option}
                  onChange={() => setAction(option)}
                />
                {ACTION_LABELS[option]}
              </label>
            ))}
          </fieldset>
          <NoteField note={note} length={length} disabled={locked} onNote={setNote} />
          <div className="decision-foot">
            <button type="submit" className="btn btn-primary" disabled={!canSubmit}>
              {saving ? 'Saving…' : 'Record decision'}
            </button>
          </div>
        </form>
      )}
    </Card>
  )
}

interface OutcomeMessageProps {
  ref: Ref<HTMLDivElement>
  outcome: Outcome
  isLatest: boolean
}

function OutcomeMessage({ ref, outcome, isLatest }: OutcomeMessageProps) {
  switch (outcome.kind) {
    case 'recorded':
      return (
        <div ref={ref} tabIndex={-1} className="msg msg-ok" role="status">
          Decision recorded.
        </div>
      )
    case 'conflict':
      return (
        <div ref={ref} tabIndex={-1} className="msg msg-warn" role="alert">
          This alert's status changed before your decision was saved.
          {isLatest && ' The latest version is shown below.'}
        </div>
      )
    case 'failed':
      return (
        <div ref={ref} tabIndex={-1} className="msg msg-err" role="alert">
          {outcome.message}
        </div>
      )
  }
}

interface NoteFieldProps {
  note: string
  length: number
  disabled: boolean
  onNote: (note: string) => void
}

function NoteField({ note, length, disabled, onNote }: NoteFieldProps) {
  const id = useId()
  const isOver = length > MAX_NOTE_LENGTH
  return (
    <>
      <div className="note-head">
        <label htmlFor={id}>Note</label>
        <span id={`${id}-count`} className={isOver ? 'tabular is-over' : 'tabular'}>
          {isOver && 'Too long: '}
          {length} / {MAX_NOTE_LENGTH}
        </span>
      </div>
      <textarea
        id={id}
        className="note-input"
        value={note}
        disabled={disabled}
        aria-invalid={isOver}
        aria-describedby={`${id}-count`}
        onChange={(event) => onNote(event.target.value)}
      />
    </>
  )
}

/** After a conflict the alert can be final. The note stays here so it can be copied. */
function UnsavedNote({ note }: { note: string }) {
  const id = useId()
  return (
    <div className="unsaved-note">
      <div className="note-head">
        <label htmlFor={id}>Your unsaved note</label>
      </div>
      <textarea id={id} className="note-input" value={note} readOnly />
    </div>
  )
}
