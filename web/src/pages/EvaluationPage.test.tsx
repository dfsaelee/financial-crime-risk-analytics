import { render, screen } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import { results } from '../evaluation/metrics'
import EvaluationPage from './EvaluationPage'

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock)
  render(<EvaluationPage />)
})

test('compares the four queues', () => {
  const table = screen.getByRole<HTMLTableElement>('table', { name: 'Results' })
  const rows = [...table.tBodies[0].rows].map((row) =>
    [...row.cells].map((cell) => cell.textContent),
  )
  expect(rows).toEqual([
    ['flow-v1 (selected)', '740', '74.0%', '3.37%'],
    ['Alternating models', '438', '43.8%', '2.00%'],
    ['Original model', '219', '21.9%', '1.00%'],
    ['Shared rules, first in first out', '1', '0.1%', '0.0046%'],
  ])
})

test.each([
  'ten days of synthetic data (HI-Medium, 18,886,754 payments)',
  'the simulator’s 21,933 target payments turned up in 1,000 reviews',
  'first scored 68.3% precision on a smaller file, HI-Small',
  'On the two busy days it managed 27.0%.',
  'even the smallest day has 830,143 payments',
  'Every payment it picked was ACH, so it missed all 2,862 targets in other formats.',
])('says: %s', (text) => {
  expect(screen.getByRole('article')).toHaveTextContent(text)
})

test('flow-v1 did find the most on all ten days, as the page says', () => {
  const [flow, ...others] = results.queues
  expect(flow.days).toHaveLength(10)
  flow.days.forEach(({ found }, i) => {
    expect(found).toBeGreaterThan(Math.max(...others.map(({ days }) => days[i].found)))
  })
})

test('the table can be scrolled by keyboard', () => {
  expect(screen.getByRole('region', { name: 'Results table' })).toHaveAttribute('tabindex', '0')
})

test('calls no API, links to no alert and avoids misleading words', () => {
  expect(fetchMock).not.toHaveBeenCalled()
  expect(screen.queryByRole('link')).not.toBeInTheDocument()
  expect(document.body.textContent).not.toMatch(
    /fraud|laundering|label|probability|accuracy|(true|false)[ -]positive/i,
  )
})
