import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { StrictMode } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { ReplayDay } from '../api/types'
import ReplayPage from './ReplayPage'

const fetchMock = vi.fn<typeof fetch>()

const day = (date: string, change: Partial<ReplayDay> = {}): ReplayDay => ({
  dataset: 'HI-Small',
  day: date,
  source_sha256: 'abc',
  rows: 208325,
  status: 'ready',
  alerts: 0,
  error: '',
  ...change,
})

const ninth = day('2022-09-09', { rows: 654467 })
const tenth = day('2022-09-10')
const scoringTenth = day('2022-09-10', { status: 'scoring' })
const doneTenth = day('2022-09-10', { status: 'completed', alerts: 100 })
const failedTenth = day('2022-09-10', { status: 'failed', error: 'Scoring failed. See the server log.' })

const SCORING = 'Scoring 208,325 payments. This can take a minute or two. You can leave this page.'
const UNREACHABLE = 'Cannot reach the review API. Is it running on port 8080 with DATABASE_URL set?'

beforeEach(() => {
  vi.useFakeTimers()
  fetchMock.mockReset()
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock)
})
afterEach(() => {
  vi.useRealTimers()
})

/** Advances the clock and lets pending responses reach the page. */
const tick = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms))

const list = (...days: ReplayDay[]) => fetchMock.mockImplementationOnce(async () => Response.json(days))
const always = (...days: ReplayDay[]) => fetchMock.mockImplementation(async () => Response.json(days))
const accept = (entry: ReplayDay) =>
  fetchMock.mockImplementationOnce(async () => Response.json(entry, { status: 202 }))
const refuse = (status: number, message: string) =>
  fetchMock.mockImplementationOnce(async () => new Response(`${message}\n`, { status }))
const unreachable = () => fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))

const posts = () => fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')
const gets = () => fetchMock.mock.calls.length - posts().length

async function open({ strict = false } = {}) {
  const page = (
    <MemoryRouter>
      <ReplayPage />
    </MemoryRouter>
  )
  const view = render(strict ? <StrictMode>{page}</StrictMode> : page)
  await tick()
  return view
}

const button = (name: string) => screen.getByRole('button', { name })
const click = async (name: string) => {
  fireEvent.click(button(name))
  await tick()
}
const status = () => screen.getByRole('status')

test('lists days newest first with their status and action', async () => {
  always(
    ninth,
    day('2022-09-10', { status: 'completed', alerts: 100 }),
    day('2022-09-11', { dataset: 'HI-Medium', source_sha256: 'def', status: 'failed', error: 'Replay failed.' }),
    day('2022-09-11', { rows: 1 }),
  )
  await open()

  expect(screen.getByRole('heading', { level: 1, name: 'Replay a day' })).toBeInTheDocument()
  expect(screen.getByText('Score one prepared day of payments. Its top 100 alerts are added to the queue.'))
    .toBeInTheDocument()
  const rows = within(screen.getByRole('table', { name: 'Days' })).getAllByRole('row').slice(1)
  expect(rows.map((row) => [...row.querySelectorAll('th,td')].map((cell) => cell.textContent))).toEqual([
    ['2022-09-11', 'HI-Medium', '208,325', 'FailedReplay failed.', 'Try again'],
    ['2022-09-11', 'HI-Small', '1', 'Ready', 'Replay'],
    ['2022-09-10', 'HI-Small', '208,325', 'Completed', 'View alerts'],
    ['2022-09-09', 'HI-Small', '654,467', 'Ready', 'Replay'],
  ])
  expect(button('Try again September 11, HI-Medium')).toBeEnabled()
  expect(button('Replay September 11, HI-Small')).toBeEnabled()
  expect(screen.getByRole('link', { name: 'View alerts for September 10, HI-Small' }))
    .toHaveAttribute('href', '/alerts?day=2022-09-10')
  // Days that were already finished are not announced, and nothing is polled.
  expect(status()).toBeEmptyDOMElement()
  await tick(10_000)
  expect(gets()).toBe(1)
})

test('shows scoring at once, polls every 2 seconds and announces the result', async () => {
  list(ninth, tenth)
  await open()
  const region = status()

  accept(scoringTenth)
  fetchMock.mockImplementationOnce(() => new Promise(() => {})) // The refetch hangs.
  await click('Replay September 10, HI-Small')

  const [[url, init]] = posts()
  expect(url).toBe('/api/days/replay')
  expect(init?.headers).toEqual({ 'Content-Type': 'application/json' })
  expect(init?.body).toBe('{"day":"2022-09-10","source_sha256":"abc"}')
  expect(screen.getByText('Scoring…')).toBeInTheDocument()
  expect(status()).toBe(region)
  expect(region).toHaveTextContent(SCORING)
  expect(button('Replay September 9, HI-Small')).toBeDisabled()
  expect(screen.getByRole('heading', { level: 1 })).toHaveFocus()

  // No second request while one is in flight.
  await tick(10_000)
  expect(gets()).toBe(2)
})

test('polls until the job ends', async () => {
  list(ninth, scoringTenth)
  await open()
  expect(status()).toHaveTextContent(SCORING) // Returning mid-job.

  list(ninth, scoringTenth)
  await tick(1999)
  expect(gets()).toBe(1)
  await tick(1)
  expect(gets()).toBe(2)

  always(ninth, doneTenth)
  await tick(2000)
  expect(status()).toHaveTextContent('September 10 is ready: 100 alerts. View alerts')
  expect(within(status()).getByRole('link', { name: 'View alerts' }))
    .toHaveAttribute('href', '/alerts?day=2022-09-10')
  expect(button('Replay September 9, HI-Small')).toBeEnabled()
  await tick(10_000)
  expect(gets()).toBe(3)
})

test('announces a job that fails, and Try again replaces the message', async () => {
  list(scoringTenth)
  await open()
  always(failedTenth)
  await tick(2000)
  expect(status()).toHaveTextContent('September 10 failed. Scoring failed. See the server log.')
  expect(within(screen.getByRole('table')).getByText('Scoring failed. See the server log.'))
    .toBeInTheDocument()

  accept(scoringTenth)
  always(scoringTenth)
  await click('Try again September 10, HI-Small')
  expect(status()).toHaveTextContent(SCORING)
  expect(status()).not.toHaveTextContent('failed')
})

test('polls once per interval in strict mode', async () => {
  always(scoringTenth)
  await open({ strict: true })
  const before = gets()
  for (let poll = 1; poll <= 3; poll++) {
    await tick(2000)
    expect(gets()).toBe(before + poll)
  }
})

test('stops polling when the page is left', async () => {
  always(scoringTenth)
  const { unmount } = await open()
  unmount()
  await tick(10_000)
  expect(gets()).toBe(1)
})

test('a double click starts one replay', async () => {
  always(ninth, tenth)
  await open()
  fetchMock.mockImplementationOnce(() => new Promise(() => {}))
  act(() => {
    button('Replay September 10, HI-Small').click()
    button('Replay September 10, HI-Small').click()
  })
  expect(posts()).toHaveLength(1)
  expect(button('Replay September 9, HI-Small')).toBeDisabled()
})

test.each([
  [409, 'another day is scoring'],
  [500, 'database operation failed'],
])('a %i answer shows the message and refetches the list', async (code, message) => {
  list(ninth, tenth)
  await open()
  refuse(code, message)
  list(day('2022-09-09', { status: 'completed', alerts: 1 }), tenth)
  await click('Replay September 10, HI-Small')

  expect(status()).toHaveTextContent(message)
  expect(gets()).toBe(2)
  expect(screen.getByRole('link', { name: 'View alerts for September 9, HI-Small' })).toBeInTheDocument()
  expect(screen.getByRole('heading', { level: 1 })).toHaveFocus()
})

test('a refused start shows the other job and follows it', async () => {
  list(ninth, tenth)
  await open()
  refuse(409, 'another day is scoring')
  list(day('2022-09-09', { rows: 654467, status: 'scoring' }), tenth)
  await click('Replay September 10, HI-Small')
  expect(status()).toHaveTextContent('another day is scoring')
  expect(status()).toHaveTextContent('Scoring 654,467 payments.')

  always(day('2022-09-09', { status: 'completed', alerts: 100 }), tenth)
  await tick(2000)
  expect(status()).toHaveTextContent('September 9 is ready: 100 alerts.')
  expect(status()).not.toHaveTextContent('another day is scoring')
})

test('a start that cannot reach the API says so once', async () => {
  list(tenth)
  await open()
  unreachable()
  unreachable()
  await click('Replay September 10, HI-Small')
  expect(within(status()).getAllByText(UNREACHABLE)).toHaveLength(1)
  expect(button('Replay September 10, HI-Small')).toBeEnabled()
})

test('keeps the table and keeps trying while the API is unreachable', async () => {
  list(scoringTenth)
  await open()

  unreachable()
  await tick(2000)
  expect(status()).toHaveTextContent(`${UNREACHABLE} Trying again.`)
  expect(screen.getByRole('table', { name: 'Days' })).toBeInTheDocument()

  // The message stays while the next attempt is in flight.
  let answer!: (response: Response) => void
  fetchMock.mockImplementationOnce(() => new Promise((resolve) => (answer = resolve)))
  await tick(2000)
  expect(status()).toHaveTextContent(UNREACHABLE)

  await act(async () => answer(new Response('database operation failed', { status: 500 })))
  await tick()
  expect(status()).toHaveTextContent('database operation failed Trying again.')

  always(doneTenth)
  await tick(2000)
  expect(status()).not.toHaveTextContent('Trying again')
  expect(status()).toHaveTextContent('September 10 is ready: 100 alerts.')
})

test('an empty catalog explains itself', async () => {
  always()
  await open()
  expect(screen.getByText('No days are prepared.')).toBeInTheDocument()
  expect(screen.getByText('See the README to prepare them.')).toBeInTheDocument()
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
})

test('a failed first load can be retried', async () => {
  unreachable()
  await open()
  expect(screen.getByRole('alert')).toHaveTextContent(UNREACHABLE)
  await tick(10_000)
  expect(gets()).toBe(1)

  always(tenth)
  await click('Retry')
  expect(screen.getByRole('table', { name: 'Days' })).toBeInTheDocument()
  expect(status()).toBeEmptyDOMElement()
})

test('avoids misleading words in every state', async () => {
  const banned = /fraud|laundering|label|probability|accuracy|suspicious|risk of|(true|false)[ -]positive/i
  list(ninth, scoringTenth, day('2022-09-11', { status: 'failed', error: 'Replay failed.' }))
  await open()
  expect(document.body.textContent).not.toMatch(banned)
  always(ninth, doneTenth)
  await tick(2000)
  expect(document.body.textContent).not.toMatch(banned)
})

test('says so when an API restart lost the job', async () => {
  list(scoringTenth)
  await open()
  always(tenth)
  await tick(2000)
  expect(status()).toHaveTextContent('September 10 did not finish because the API restarted.')
  expect(button('Replay September 10, HI-Small')).toBeEnabled()
})
