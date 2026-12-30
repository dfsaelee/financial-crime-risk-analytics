import type { AlertStatus, DecisionAction, Driver, EarlierSameDay } from './api/types'

const integerFormat = new Intl.NumberFormat('en-US')

/** Integer millionths to two decimals, rounding half up: 14790140000 -> "14,790.14". */
export function formatMillionths(n: number): string {
  const abs = Math.abs(n)
  const frac = abs % 1e6
  // Subtracting first keeps the division exact for large amounts.
  let units = (abs - frac) / 1e6
  let cents = Math.floor((frac + 5000) / 10000)
  if (cents === 100) {
    units += 1
    cents = 0
  }
  const approx = Number.isSafeInteger(n) ? '' : '≈'
  const sign = n < 0 && (units > 0 || cents > 0) ? '-' : ''
  return `${approx}${sign}${integerFormat.format(units)}.${String(cents).padStart(2, '0')}`
}

export function formatScore(score: number): string {
  return score.toFixed(4)
}

/** "1:8001B9F20" -> bank "Bank 1", account "8001B9F20". Without a colon there is no bank. */
export function splitAccount(value: string): { bank?: string; account: string } {
  const colon = value.indexOf(':')
  if (colon < 0) return { account: value }
  return { bank: `Bank ${value.slice(0, colon)}`, account: value.slice(colon + 1) }
}

const MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
]

/** "2022-09-10" -> "September 10". Read from the string, so no time zone can shift the day. */
export function formatDayName(day: string): string {
  return `${MONTHS[Number(day.slice(5, 7)) - 1]} ${Number(day.slice(8, 10))}`
}

/** Slices the RFC 3339 UTC string, so the time is never converted to local time. */
export function formatDecisionTime(timestamp: string): string {
  return `${timestamp.slice(0, 10)} ${timestamp.slice(11, 16)} UTC`
}

export const MAX_NOTE_LENGTH = 2000

/** Trims what Go's strings.TrimSpace trims; String.trim differs for U+0085 and U+FEFF. */
export function trimNote(note: string): string {
  return note.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '')
}

/** Counts code points after trimming, which matches the server's rune count. */
export function noteLength(note: string): number {
  return [...trimNote(note)].length
}

const STATUS_LABELS: Record<AlertStatus, string> = {
  open: 'Open',
  reviewed: 'Reviewed',
  dismissed: 'Dismissed',
  escalated: 'Escalated',
}

export const ALERT_STATUSES = Object.keys(STATUS_LABELS) as AlertStatus[]

export function isKnownStatus(status: string): status is AlertStatus {
  return Object.hasOwn(STATUS_LABELS, status)
}

/** Unknown statuses are shown as given. */
export function statusLabel(status: string): string {
  return isKnownStatus(status) ? STATUS_LABELS[status] : status
}

/** The status each action leads to; it also reads as the action in past tense. */
export const ACTION_STATUS: Record<DecisionAction, AlertStatus> = {
  review: 'reviewed',
  dismiss: 'dismissed',
  escalate: 'escalated',
}

export const ACTION_LABELS: Record<DecisionAction, string> = {
  review: 'Review',
  dismiss: 'Dismiss',
  escalate: 'Escalate',
}

/** Mirrors the server's rules. A status with no actions is final. */
export const ALLOWED_ACTIONS: Record<AlertStatus, readonly DecisionAction[]> = {
  open: ['review', 'dismiss', 'escalate'],
  reviewed: ['dismiss', 'escalate'],
  dismissed: [],
  escalated: [],
}

export const EARLIER_ACTIVITY_LABELS: readonly [keyof EarlierSameDay, string][] = [
  ['sender_sent', 'Payments the sender made earlier today'],
  ['sender_received', 'Payments the sender received earlier today'],
  ['sender_recipients', 'Different accounts the sender paid earlier today'],
  ['recipient_received', 'Payments the recipient received earlier today'],
  ['recipient_sent', 'Payments the recipient made earlier today'],
  ['recipient_senders', 'Different accounts that paid the recipient earlier today'],
  ['prior_pair_count', 'Earlier payments between this sender and recipient today'],
]

const twoDecimals = (value: number) => value.toFixed(2)
const integer = (value: number) => String(Math.round(value))
// The scorer uses 1440 when there was no earlier payment that day; real gaps stop at 1439.
const minutes = (value: number) => (value >= 1440 ? 'none earlier today' : integer(value))
const yesNo = (value: number) => (value ? 'Yes' : 'No')

const INDICATORS: Record<string, [label: string, format: (value: number) => string]> = {
  log_amount_vs_median: ['Amount compared with typical', twoDecimals],
  amount_percentile: ['Amount percentile', twoDecimals],
  minutes_since_outbound: ["Minutes since sender's last outgoing payment", minutes],
  minutes_since_inbound: ["Minutes since sender's last incoming payment", minutes],
  hour: ['Hour of day', integer],
  between_banks: ['Different banks', yesNo],
  currency_change: ['Currency changed', yesNo],
  self_transfer: ['Self-transfer', yesNo],
}

/** Readable name and value. Payment formats have no value because it is only 1 or 0. */
export function describeIndicator({ feature, value }: Driver): { label: string; value?: string } {
  if (feature.startsWith('format_')) {
    return { label: `Payment format: ${feature.slice('format_'.length)}` }
  }
  const known = INDICATORS[feature]
  if (known) return { label: known[0], value: known[1](value) }
  return {
    label: feature.replaceAll('_', ' '),
    value: Number.isInteger(value) ? String(value) : twoDecimals(value),
  }
}

export function sortIndicators(drivers: readonly Driver[]): Driver[] {
  return [...drivers].sort((a, b) => Math.abs(b.log_odds_effect) - Math.abs(a.log_odds_effect))
}

export function effectDirection(effect: number): { arrow: string; text: string } {
  if (effect > 0) return { arrow: '▲', text: 'raises priority' }
  if (effect < 0) return { arrow: '▼', text: 'lowers priority' }
  return { arrow: '–', text: 'does not change priority' }
}

export function formatEffect(effect: number): string {
  const size = twoDecimals(Math.abs(effect))
  if (size === '0.00') return size
  return (effect > 0 ? '+' : '-') + size
}
