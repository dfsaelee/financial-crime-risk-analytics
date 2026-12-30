import { type ChangeEvent, type FocusEvent, useEffect, useRef } from 'react'
import { ALERT_STATUSES, statusLabel } from '../format'

interface FilterValues {
  day: string
  status: string
}

interface Props extends FilterValues {
  onChange: (next: FilterValues, options?: { replace: boolean }) => void
}

export default function Filters({ day, status, onChange }: Props) {
  return (
    <div className="toolbar" role="search" aria-label="Filter alerts">
      <label className="field">
        Day
        <DayInput day={day} onDay={(next, options) => onChange({ day: next, status }, options)} />
      </label>
      <label className="field">
        Status
        <select value={status} onChange={(e) => onChange({ day, status: e.target.value })}>
          <option value="">All</option>
          {ALERT_STATUSES.map((s) => (
            <option key={s} value={s}>
              {statusLabel(s)}
            </option>
          ))}
        </select>
      </label>
      <button
        type="button"
        className="btn btn-ghost"
        disabled={!day && !status}
        onClick={() => onChange({ day: '', status: '' })}
      >
        Clear filters
      </button>
    </div>
  )
}

interface DayInputProps {
  day: string
  onDay: (day: string, options: { replace: boolean }) => void
}

/**
 * Uncontrolled on purpose. While a date is being typed the browser reports ''
 * or years like 0002, and a controlled input would write the old value back
 * over the typing. Only finished dates are passed on.
 */
function DayInput({ day, onDay }: DayInputProps) {
  const input = useRef<HTMLInputElement>(null)
  // Typing "12" passes through day 1. One visit to the field is one history entry.
  const hasPushed = useRef(false)

  useEffect(() => {
    if (input.current && input.current.value !== day) input.current.value = day
  }, [day])

  function commit(next: string) {
    if (next === day) return
    onDay(next, { replace: hasPushed.current })
    hasPushed.current = true
  }

  function handleChange({ target }: ChangeEvent<HTMLInputElement>) {
    // badInput separates a half-typed date from a cleared field; both have value ''.
    const isCleared = target.value === '' && !target.validity.badInput
    if (isCleared || /^[1-9]\d{3}-/.test(target.value)) commit(target.value)
  }

  function handleBlur({ target }: FocusEvent<HTMLInputElement>) {
    // Clearing the date part by part fires no final change event, so check here.
    if (target.value === '' && !target.validity.badInput) commit('')
    // Drop an unfinished date so the field always shows the active filter.
    else target.value = day
    hasPushed.current = false
  }

  return (
    <input
      ref={input}
      type="date"
      max="9999-12-31"
      defaultValue={day}
      onChange={handleChange}
      onBlur={handleBlur}
    />
  )
}
