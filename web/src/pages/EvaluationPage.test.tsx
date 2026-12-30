import { render, screen, within } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import EvaluationPage from './EvaluationPage'

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock)
  render(<EvaluationPage />)
})

/** The text of every body row, including its header cell. */
function tableRows(name: string) {
  const table = screen.getByRole<HTMLTableElement>('table', { name })
  return [...table.tBodies].flatMap((body) =>
    [...body.rows].map((row) => [...row.cells].map((cell) => cell.textContent)),
  )
}

const card = (title: string) =>
  screen.getByRole('heading', { level: 2, name: title }).closest('section')!

test('says that the results are offline and which queue the figures belong to', () => {
  expect(screen.getByText(/^Offline results on synthetic data\./)).toHaveTextContent(
    'They do not change with the alert queue.',
  )
  expect(screen.getByText('HI-Medium · Sept 7–16, 2022 · 100 reviews/day')).toBeInTheDocument()

  const selected = within(card('Selected queue: flow-v1'))
  expect(selected.getAllByRole('term').map((term) => term.textContent)).toEqual([
    'Reviews',
    'Synthetic positives found',
    'Precision',
    'Recall',
  ])
  for (const figure of ['1,000', '740', '74.0%', '3.37%']) {
    expect(selected.getByText(figure)).toBeInTheDocument()
  }
})

test('compares the four queues', () => {
  expect(tableRows('Queue comparison')).toEqual([
    ['flow-v1 (selected)', '1,000', '740', '21,193', '74.0%', '3.37%'],
    ['Alternating models', '1,000', '438', '21,495', '43.8%', '2.00%'],
    ['Original model', '1,000', '219', '21,714', '21.9%', '1.00%'],
    ['Shared rules, first in first out', '1,000', '1', '21,932', '0.1%', '0.0046%'],
  ])
})

test('shows ten days', () => {
  const rows = tableRows('Day by day')
  expect(rows).toHaveLength(10)
  expect(rows[0]).toEqual(['2022-09-07', '1,931,015', '2,147', '71', '43', '30', '0'])
  expect(rows[9]).toEqual(['2022-09-16', '3,021,866', '2,416', '50', '36', '12', '0'])
})

test('splits ACH from other payments and says when there were no reviews', () => {
  const noReviews = '–no reviews' // The dash is hidden from screen readers.
  expect(tableRows('ACH and other payments')).toEqual([
    ['ACH 2,408,236 payments · 19,071 synthetic positives'],
    ['flow-v1 (selected)', '1,000', '740', '18,331', '74.0%', '3.88%'],
    ['Alternating models', '1,000', '438', '18,633', '43.8%', '2.30%'],
    ['Original model', '1,000', '219', '18,852', '21.9%', '1.15%'],
    ['Shared rules, first in first out', '679', '1', '19,070', '0.1%', '0.0052%'],
    ['Non-ACH 16,478,518 payments · 2,862 synthetic positives'],
    ['flow-v1 (selected)', '0', '0', '2,862', noReviews, '0.00%'],
    ['Alternating models', '0', '0', '2,862', noReviews, '0.00%'],
    ['Original model', '0', '0', '2,862', noReviews, '0.00%'],
    ['Shared rules, first in first out', '321', '0', '2,862', '0.0%', '0.00%'],
  ])
  const table = within(screen.getByRole('table', { name: 'ACH and other payments' }))
  expect(table.getAllByRole('cell', { name: 'no reviews' })).toHaveLength(3)
})

test.each([
  'A synthetic positive is a payment the data simulator marked as a target case. It is not an investigator’s finding.',
  'come from the same simulator, so results on real bank payments are unknown.',
  'All 1,000 flow-v1 reviews were ACH payments. All 2,862 non-ACH synthetic positives went unreviewed. The same is true of the Alternating models and Original model queues.',
  '1,000 reviews could find at most 1,000 of 21,933 synthetic positives (4.56%).',
  'These offline results are separate from the open alerts in the queue.',
])('states the limitation: %s', (text) => {
  expect(card('What these results do not show')).toHaveTextContent(text)
})

test('explains quiet days, naming the dataset and the model', () => {
  const quietDays = card('Quiet days')
  for (const text of [
    'HI-Small · Original model',
    'found 496 synthetic positives in 726 reviews (68.3%)',
    'On the two busy days it found only 54 in 200 (27.0%).',
    'The other eight days had 1,108 payments, 655 of them synthetic positives.',
    'The smallest HI-Medium day has 830,143 payments.',
  ]) {
    expect(quietDays).toHaveTextContent(text)
  }
  expect(tableRows('Quiet days')).toEqual([
    ['Sept 9–10 (busy)', '200', '54', '27.0%'],
    ['Sept 11–18 (quiet)', '526', '442', '84.0%'],
    ['All ten days', '726', '496', '68.3%'],
  ])
})

test('every table can be scrolled by keyboard', () => {
  const tables = screen.getAllByRole('table')
  expect(tables).toHaveLength(4)
  for (const table of tables) {
    const region = table.closest('[role="region"]')
    expect(region).toHaveAttribute('tabindex', '0')
    expect(region).toHaveAccessibleName()
  }
})

test('calls no API, links to no alert and avoids misleading words', () => {
  expect(fetchMock).not.toHaveBeenCalled()
  expect(screen.queryByRole('link')).not.toBeInTheDocument()
  expect(document.body.textContent).not.toMatch(
    /fraud|laundering|label|probability|accuracy|(true|false)[ -]positive/i,
  )
})
