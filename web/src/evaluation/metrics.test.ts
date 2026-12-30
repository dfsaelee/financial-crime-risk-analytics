// @vitest-environment node
import { describe, expect, test } from 'vitest'
import {
  formatCount,
  formatPrecision,
  formatRecall,
  precision,
  recall,
  results,
  type Counts,
  type PeriodCounts,
  type QueueId,
} from './metrics'

const queue = (id: QueueId) => results.queues.find((q) => q.id === id)!

const rates = (counts: PeriodCounts) => [
  formatPrecision(precision(counts)),
  formatRecall(recall(counts)),
]

const COUNT_NAMES = ['transactions', 'positives', 'eligible', 'reviewed', 'found', 'missed'] as const

const add = (parts: Counts[]) =>
  Object.fromEntries(COUNT_NAMES.map((name) => [name, parts.reduce((n, p) => n + p[name], 0)]))

// The expected values are typed from the Phase 4 specification, not read from the JSON.
describe('published results', () => {
  test('describes the evaluation and its sources', () => {
    expect(results).toMatchObject({
      dataset: 'HI-Medium',
      firstDay: '2022-09-07',
      lastDay: '2022-09-16',
      reviewsPerDay: 100,
    })
    expect(results.queues.map((q) => q.id)).toEqual(['flow', 'alternating', 'reference', 'rules'])
    expect(results.sources).toEqual([
      {
        file: 'final-comparison/metrics.csv',
        sha256: '73d5b8e58d9cf73e32548a031be0b60503968a3d9d35db51367d34dd80ed7001',
      },
      {
        file: 'ml-experiment/test.json',
        sha256: 'c9a2063c995fbd3e335446569344e1838aa4b76c096061602b412785410cad7d',
      },
    ])
  })

  test.each([
    ['flow', 18_886_754, 740, 21_193, '74.0%', '3.37%'],
    ['alternating', 18_886_754, 438, 21_495, '43.8%', '2.00%'],
    ['reference', 18_886_754, 219, 21_714, '21.9%', '1.00%'],
    ['rules', 1_838_611, 1, 21_932, '0.1%', '0.0046%'],
  ] as const)('%s, all payments', (id, eligible, found, missed, ...expectedRates) => {
    const { all } = queue(id)
    expect(all).toEqual({
      transactions: 18_886_754,
      positives: 21_933,
      eligible,
      reviewed: 1_000,
      found,
      missed,
    })
    expect(rates(all)).toEqual(expectedRates)
  })

  test.each([
    ['ach', 'flow', 2_408_236, 19_071, 1_000, 740, 18_331, '74.0%', '3.88%'],
    ['ach', 'alternating', 2_408_236, 19_071, 1_000, 438, 18_633, '43.8%', '2.30%'],
    ['ach', 'reference', 2_408_236, 19_071, 1_000, 219, 18_852, '21.9%', '1.15%'],
    ['ach', 'rules', 2_408_236, 19_071, 679, 1, 19_070, '0.1%', '0.0052%'],
    ['nonAch', 'flow', 16_478_518, 2_862, 0, 0, 2_862, '–', '0.00%'],
    ['nonAch', 'alternating', 16_478_518, 2_862, 0, 0, 2_862, '–', '0.00%'],
    ['nonAch', 'reference', 16_478_518, 2_862, 0, 0, 2_862, '–', '0.00%'],
    ['nonAch', 'rules', 16_478_518, 2_862, 321, 0, 2_862, '0.0%', '0.00%'],
  ] as const)(
    '%s, %s',
    (group, id, transactions, positives, reviewed, found, missed, ...expectedRates) => {
      const counts = queue(id)[group]
      expect(counts).toMatchObject({ transactions, positives, reviewed, found, missed })
      expect(rates(counts)).toEqual(expectedRates)
    },
  )

  test('by day', () => {
    const rows = queue('flow').days.map(({ day, transactions, positives }, i) => [
      day,
      transactions,
      positives,
      ...results.queues.map((q) => q.days[i].found),
    ])
    expect(rows).toEqual([
      ['2022-09-07', 1_931_015, 2_147, 71, 43, 30, 0],
      ['2022-09-08', 1_930_610, 2_154, 71, 37, 19, 0],
      ['2022-09-09', 2_621_004, 2_199, 69, 43, 19, 0],
      ['2022-09-10', 831_874, 2_081, 91, 51, 26, 0],
      ['2022-09-11', 830_143, 1_966, 87, 51, 21, 0],
      ['2022-09-12', 1_930_240, 2_179, 78, 45, 29, 0],
      ['2022-09-13', 1_928_626, 2_275, 74, 47, 28, 1],
      ['2022-09-14', 1_930_957, 2_263, 77, 42, 17, 0],
      ['2022-09-15', 1_930_419, 2_253, 72, 43, 18, 0],
      ['2022-09-16', 3_021_866, 2_416, 50, 36, 12, 0],
    ])
  })

  test.each([
    ['busy', 862_792, 956, 200, 54, '27.0%', '5.65%'],
    ['quiet', 1_108, 655, 526, 442, '84.0%', '67.48%'],
    ['all', 863_900, 1_611, 726, 496, '68.3%', '30.79%'],
  ] as const)(
    'quiet days: %s',
    (period, transactions, positives, reviewed, found, ...expectedRates) => {
      const counts = results.quietDays[period]
      expect(counts).toEqual({ transactions, positives, reviewed, found })
      expect(rates(counts)).toEqual(expectedRates)
    },
  )

  test.each(results.queues)('$id: days and groups add up to the total', (q) => {
    expect(add(q.days)).toEqual(q.all)
    expect(add([q.ach, q.nonAch])).toEqual(q.all)
    expect(q.days.map((d) => d.day)).toEqual(queue('flow').days.map((d) => d.day))
    expect(q.days.every((d) => d.reviewed === 100)).toBe(true)
    for (const counts of [q.all, q.ach, q.nonAch, ...q.days]) {
      expect(counts.found + counts.missed).toBe(counts.positives)
    }
  })
})

describe('formatting', () => {
  test.each([
    [0.74, '74.0%'],
    [0, '0.0%'],
    [undefined, '–'],
  ])('formatPrecision(%s) is %s', (rate, expected) => {
    expect(formatPrecision(rate)).toBe(expected)
  })

  test.each([
    [740 / 21_933, '3.37%'],
    [1 / 21_933, '0.0046%'],
    [1 / 19_071, '0.0052%'],
    [0.0001, '0.01%'],
    [0, '0.00%'],
    [1, '100.00%'],
  ])('formatRecall(%d) is %s', (rate, expected) => {
    expect(formatRecall(rate)).toBe(expected)
  })

  test('precision is undefined without reviews, and zero when nothing was found', () => {
    const counts = { transactions: 10, positives: 2, reviewed: 0, found: 0 }
    expect(precision(counts)).toBeUndefined()
    expect(precision({ ...counts, reviewed: 5 })).toBe(0)
  })

  test('counts have thousands separators', () => {
    expect(formatCount(18_886_754)).toBe('18,886,754')
  })
})
