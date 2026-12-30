import raw from './results.json'

export type QueueId = 'flow' | 'alternating' | 'reference' | 'rules'

export interface Counts {
  transactions: number
  positives: number
  /** Payments the queue could choose from. */
  eligible: number
  reviewed: number
  found: number
  /** All positives not found, including ones the queue could never have chosen. */
  missed: number
}

export interface QueueResult {
  id: QueueId
  all: Counts
  ach: Counts
  nonAch: Counts
  /** Oldest first, all payment formats. */
  days: (Counts & { day: string })[]
}

export interface PeriodCounts {
  transactions: number
  positives: number
  reviewed: number
  found: number
}

export interface EvaluationResults {
  /** File paths are relative to docs/. */
  sources: { file: string; sha256: string }[]
  dataset: 'HI-Medium'
  firstDay: '2022-09-07'
  lastDay: '2022-09-16'
  reviewsPerDay: 100
  queues: QueueResult[]
  /** HI-Small, Original model: Sept 9–18, split into Sept 9–10 and Sept 11–18. */
  quietDays: { all: PeriodCounts; busy: PeriodCounts; quiet: PeriodCounts }
}

const QUEUE_IDS: readonly QueueId[] = ['flow', 'alternating', 'reference', 'rules']

/** tsc checks the JSON's structure but widens its literals, so those are checked here. */
function checkResults(data: typeof raw): EvaluationResults {
  const { dataset, firstDay, lastDay, reviewsPerDay } = data
  if (
    dataset !== 'HI-Medium' ||
    firstDay !== '2022-09-07' ||
    lastDay !== '2022-09-16' ||
    reviewsPerDay !== 100 ||
    data.queues.map((queue) => queue.id).join() !== QUEUE_IDS.join()
  ) {
    throw new Error('results.json does not match the expected evaluation')
  }
  const queues = data.queues.map((queue, i) => ({ ...queue, id: QUEUE_IDS[i] }))
  return { ...data, dataset, firstDay, lastDay, reviewsPerDay, queues }
}

export const results = checkResults(raw)

export const QUEUE_NAMES: Record<QueueId, string> = {
  flow: 'flow-v1 (selected)',
  alternating: 'Alternating models',
  reference: 'Original model',
  rules: 'Shared rules, first in first out',
}

/** Undefined when nothing was reviewed. */
export function precision({ found, reviewed }: PeriodCounts): number | undefined {
  return reviewed === 0 ? undefined : found / reviewed
}

export function recall({ found, positives }: PeriodCounts): number {
  return found / positives
}

/** Tiny nonzero rates keep two significant digits, so they don't round to zero. */
function formatRate(rate: number, decimals: number): string {
  const percent = rate * 100
  const tiny = percent > 0 && percent < 0.01
  return `${tiny ? percent.toPrecision(2) : percent.toFixed(decimals)}%`
}

/** A dash means no reviews; show it with that text for screen readers. */
export function formatPrecision(rate: number | undefined): string {
  return rate === undefined ? '–' : formatRate(rate, 1)
}

export function formatRecall(rate: number): string {
  return formatRate(rate, 2)
}

const countFormat = new Intl.NumberFormat('en-US')

export function formatCount(count: number): string {
  return countFormat.format(count)
}
