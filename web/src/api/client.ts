import type { AlertDetail, AlertPage, DecisionAction, DecisionResult, ReplayDay } from './types'

const API_BASE = import.meta.env.VITE_API_BASE ?? '/api'

/** Status 0 means the API could not be reached at all. */
export class ApiError extends Error {
  status: number

  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(API_BASE + path, init)
  } catch {
    throw new ApiError(
      0,
      'Cannot reach the review API. Is it running on port 8080 with DATABASE_URL set?',
    )
  }
  // The API sends errors as plain text, not JSON.
  if (!res.ok) throw new ApiError(res.status, (await res.text()).trim() || res.statusText)
  return res.json() as Promise<T>
}

interface AlertQuery {
  day?: string
  status?: string
  limit: number
  offset: number
}

export function listAlerts({ day, status, limit, offset }: AlertQuery): Promise<AlertPage> {
  const params = new URLSearchParams()
  // The API rejects empty day and status values, so leave them out.
  if (day) params.set('day', day)
  if (status) params.set('status', status)
  params.set('limit', String(limit))
  params.set('offset', String(offset))
  return request(`/alerts?${params}`)
}

export function getAlert(id: number): Promise<AlertDetail> {
  return request(`/alerts/${id}`)
}

export function postDecision(
  id: number,
  action: DecisionAction,
  note: string,
): Promise<DecisionResult> {
  return request(`/alerts/${id}/decisions`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action, note }),
  })
}

export function listDays(): Promise<ReplayDay[]> {
  return request('/days')
}

/** Starts scoring in the background and resolves with the day's new entry. */
export function replayDay({ day, source_sha256 }: ReplayDay): Promise<ReplayDay> {
  return request('/days/replay', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ day, source_sha256 }),
  })
}
