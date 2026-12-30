// @vitest-environment node
import { describe, expect, test } from 'vitest'
import {
  describeIndicator,
  effectDirection,
  formatDayName,
  formatDecisionTime,
  formatEffect,
  formatMillionths,
  formatScore,
  noteLength,
  sortIndicators,
  splitAccount,
  statusLabel,
} from './format'

const driver = (feature: string, value = 1, log_odds_effect = 1) => ({
  feature,
  value,
  log_odds_effect,
})

test.each([
  [0, '0.00'],
  [1, '0.00'],
  [4999, '0.00'],
  [5000, '0.01'],
  [999999, '1.00'],
  [1000000, '1.00'],
  [1005000, '1.01'],
  [14790140000, '14,790.14'],
  [1999995000, '2,000.00'],
  // Dividing this by 1e6 directly would round up to the next whole unit.
  [9007199253990000, '9,007,199,253.99'],
  [9007199253994999, '9,007,199,253.99'],
  [-1500000, '-1.50'],
  [-1, '0.00'],
])('formatMillionths(%i) is %s', (n, expected) => {
  expect(formatMillionths(n)).toBe(expected)
})

test('marks amounts too large to be exact', () => {
  expect(formatMillionths(Number.MAX_SAFE_INTEGER)).not.toContain('≈')
  expect(formatMillionths(Number.MAX_SAFE_INTEGER + 1)).toMatch(/^≈9,007,199,254\.74$/)
})

test('score has four decimals', () => {
  expect(formatScore(0.9883483606751874)).toBe('0.9883')
})

test('splits an account on the first colon only', () => {
  expect(splitAccount('1:8001B9F20')).toEqual({ bank: 'Bank 1', account: '8001B9F20' })
  expect(splitAccount('1:80:01')).toEqual({ bank: 'Bank 1', account: '80:01' })
  expect(splitAccount('8001B9F20')).toEqual({ account: '8001B9F20' })
})

test.each([
  '2026-12-28T23:04:11Z',
  '2026-12-28T23:04:11.123Z',
  '2026-12-28T23:04:11.123456789Z',
])('decision time %s stays in UTC', (timestamp) => {
  expect(formatDecisionTime(timestamp)).toBe('2026-12-28 23:04 UTC')
})

test('note length trims and counts code points', () => {
  expect(noteLength('  ok \n')).toBe(2)
  expect(noteLength('😀')).toBe(1)
  expect(noteLength('   ')).toBe(0)
  // Go trims U+0085 but not U+FEFF.
  expect(noteLength('\u0085')).toBe(0)
  expect(noteLength('\uFEFF')).toBe(1)
})

test('status label falls back to the raw status', () => {
  expect(statusLabel('escalated')).toBe('Escalated')
  expect(statusLabel('provisional')).toBe('provisional')
})

describe('indicators', () => {
  test.each([
    [driver('format_ACH'), { label: 'Payment format: ACH' }],
    [driver('format_Credit Card', 0), { label: 'Payment format: Credit Card' }],
    [
      driver('log_amount_vs_median', 2.7075),
      { label: 'Amount compared with typical', value: '2.71' },
    ],
    [driver('amount_percentile', 0.5), { label: 'Amount percentile', value: '0.50' }],
    [
      driver('minutes_since_outbound', 183),
      { label: "Minutes since sender's last outgoing payment", value: '183' },
    ],
    [
      driver('minutes_since_inbound', 7),
      { label: "Minutes since sender's last incoming payment", value: '7' },
    ],
    [
      driver('minutes_since_outbound', 1440),
      { label: "Minutes since sender's last outgoing payment", value: 'none earlier today' },
    ],
    [
      driver('minutes_since_inbound', 1439),
      { label: "Minutes since sender's last incoming payment", value: '1439' },
    ],
    [driver('hour', 8), { label: 'Hour of day', value: '8' }],
    [driver('between_banks', 1), { label: 'Different banks', value: 'Yes' }],
    [driver('currency_change', 0), { label: 'Currency changed', value: 'No' }],
    [driver('self_transfer', 0), { label: 'Self-transfer', value: 'No' }],
    [driver('some_new_input', 3), { label: 'some new input', value: '3' }],
    [driver('some_new_input', 3.14159), { label: 'some new input', value: '3.14' }],
  ])('describes $feature', (input, expected) => {
    expect(describeIndicator(input)).toEqual(expected)
  })

  test('sorts by absolute effect without changing the input', () => {
    const input = [driver('a', 1, 0.5), driver('b', 1, -3), driver('c', 1, 2)]
    expect(sortIndicators(input).map((d) => d.feature)).toEqual(['b', 'c', 'a'])
    expect(input.map((d) => d.feature)).toEqual(['a', 'b', 'c'])
  })

  test.each([
    [8.643, '+8.64'],
    [-1.5, '-1.50'],
    [0, '0.00'],
    [0.001, '0.00'],
    [-0.001, '0.00'],
  ])('formatEffect(%d) is %s', (effect, expected) => {
    expect(formatEffect(effect)).toBe(expected)
  })

  test('effect direction', () => {
    expect(effectDirection(1)).toEqual({ arrow: '▲', text: 'raises priority' })
    expect(effectDirection(-1)).toEqual({ arrow: '▼', text: 'lowers priority' })
    expect(effectDirection(0).text).toBe('does not change priority')
  })
})

test.each([
  ['2022-09-10', 'September 10'],
  ['2022-09-01', 'September 1'],
  ['2022-12-31', 'December 31'],
])('formatDayName(%s) is %s', (day, expected) => {
  expect(formatDayName(day)).toBe(expected)
})
