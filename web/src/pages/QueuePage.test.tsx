import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect } from 'react'
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { beforeEach, expect, test, vi } from 'vitest'
import type { AlertSummary } from '../api/types'
import QueuePage from './QueuePage'

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock)
})

const alert = (rank: number): AlertSummary => ({
  id: rank + 100,
  day: '2022-09-11',
  source_sha256: 'abc',
  row: rank,
  rank,
  status: rank === 1 ? 'open' : 'escalated',
  score: 0.98834,
  model_version: 'flow-v1',
  timestamp: '2022-09-11 08:54:00',
  amount_millionths: 14790140000,
  currency: 'US Dollar',
  format: 'ACH',
})

function respondWith(count: number, total: number) {
  const items = Array.from({ length: count }, (_, i) => alert(i + 1))
  fetchMock.mockImplementation(async () => Response.json({ items, total }))
}

/** Renders the queue and records every URL visited. */
function renderQueue(url = '/alerts') {
  const visited: string[] = []
  function Recorder() {
    const location = useLocation()
    const navigate = useNavigate()
    useEffect(() => {
      visited.push(location.pathname + location.search)
    }, [location])
    return <button onClick={() => navigate(-1)}>Browser back</button>
  }
  render(
    <MemoryRouter initialEntries={[url]}>
      <Recorder />
      <Routes>
        <Route path="/alerts" element={<QueuePage />} />
        <Route path="/alerts/:id" element={<p>Alert page</p>} />
      </Routes>
    </MemoryRouter>,
  )
  return { visited, user: userEvent.setup() }
}

const lastRequest = () => fetchMock.mock.lastCall?.[0]
const setBadInput = (input: HTMLElement, badInput: boolean) =>
  Object.defineProperty(input, 'validity', { value: { badInput }, configurable: true })

test('renders a loading row, then the alerts', async () => {
  respondWith(2, 2)
  renderQueue()

  expect(screen.getByText('Loading alerts…')).toBeInTheDocument()
  expect(screen.getByLabelText('Status')).toBeEnabled()

  const link = await screen.findByRole('link', { name: 'Rank 1 on 2022-09-11' })
  expect(link).toHaveAttribute('href', '/alerts/101')
  const row = within(link.closest('tr')!)
  for (const text of ['2022-09-11 08:54:00', '14,790.14', 'US Dollar', 'ACH', '0.9883', 'Open']) {
    expect(row.getByText(text)).toBeInTheDocument()
  }
  expect(screen.getByRole('table', { name: 'Alerts' })).toBeInTheDocument()
  expect(screen.getByText('Showing 1–2 of 2')).toBeInTheDocument()
  expect(lastRequest()).toBe('/api/alerts?limit=50&offset=0')
})

test('says what the queue holds and that the data is synthetic', async () => {
  respondWith(1, 1)
  renderQueue()

  expect(screen.getByText(/^This queue shows the 100 payments a day/)).toHaveTextContent(
    'All data is synthetic, from the IBM AML dataset.',
  )
  await screen.findByText('Showing 1–1 of 1')
})

test('never shows labels or evaluation results', async () => {
  fetchMock.mockImplementation(async () =>
    Response.json({ items: [{ ...alert(1), is_laundering: 1 }], total: 1 }),
  )
  renderQueue()

  await screen.findByText('Showing 1–1 of 1')
  expect(document.body.textContent).not.toMatch(/laundering|label/i)
  expect(document.body.textContent).not.toMatch(/synthetic positive|precision|recall/i)
})

test('changing status updates the URL, resets the page and refetches; Back undoes it', async () => {
  respondWith(50, 100)
  const { visited, user } = renderQueue('/alerts?day=2022-09-11&page=2')
  await screen.findByText('Showing 51–100 of 100')

  await user.selectOptions(screen.getByLabelText('Status'), 'open')
  await screen.findByText('Showing 1–50 of 100')
  expect(visited.at(-1)).toBe('/alerts?day=2022-09-11&status=open')
  expect(lastRequest()).toBe('/api/alerts?day=2022-09-11&status=open&limit=50&offset=0')

  await user.click(screen.getByText('Browser back'))
  await screen.findByText('Showing 51–100 of 100')
  expect(screen.getByLabelText('Status')).toHaveValue('')
})

test('typing a date commits only finished dates, as one history entry', async () => {
  respondWith(1, 1)
  const { visited, user } = renderQueue()
  await screen.findByText('Showing 1–1 of 1')
  const input = screen.getByLabelText('Day')

  fireEvent.focus(input)
  for (const partial of ['0002-09-01', '0020-09-01', '0202-09-01']) {
    fireEvent.change(input, { target: { value: partial } })
    expect(input).toHaveValue(partial)
  }
  expect(visited).toEqual(['/alerts'])

  fireEvent.change(input, { target: { value: '2022-09-01' } })
  fireEvent.change(input, { target: { value: '2022-09-11' } })
  fireEvent.blur(input)
  await waitFor(() => expect(lastRequest()).toContain('day=2022-09-11'))
  expect(input).toHaveValue('2022-09-11')

  await user.click(screen.getByText('Browser back'))
  expect(visited.at(-1)).toBe('/alerts')
  expect(input).toHaveValue('')
})

test('a half-typed date keeps the filter; a cleared date removes it', async () => {
  respondWith(1, 1)
  const { visited } = renderQueue('/alerts?day=2022-09-11')
  await screen.findByText('Showing 1–1 of 1')
  const input = screen.getByLabelText('Day')

  setBadInput(input, true)
  fireEvent.change(input, { target: { value: '' } })
  expect(input).toHaveValue('')
  expect(visited).toEqual(['/alerts?day=2022-09-11'])
  fireEvent.blur(input)
  expect(input).toHaveValue('2022-09-11')

  // Clearing the last part fires no change event, only blur.
  fireEvent.change(input, { target: { value: '' } })
  setBadInput(input, false)
  fireEvent.blur(input)
  await waitFor(() => expect(visited.at(-1)).toBe('/alerts'))
})

test('empty with filters offers to clear them', async () => {
  respondWith(0, 0)
  const { visited, user } = renderQueue('/alerts?status=escalated')
  await screen.findByText('No alerts match these filters.')
  expect(screen.getByText('No results')).toBeInTheDocument()

  await user.click(screen.getAllByRole('button', { name: 'Clear filters' })[1])
  expect(visited.at(-1)).toBe('/alerts')
  expect(await screen.findByText('No alerts yet.')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Clear filters' })).toBeDisabled()
})

test('an error shows the message, keeps the filters and can be retried', async () => {
  fetchMock.mockResolvedValueOnce(new Response('invalid status', { status: 400 }))
  const { user } = renderQueue('/alerts?status=bogus')
  expect(await screen.findByRole('alert')).toHaveTextContent('invalid status')
  expect(screen.getByLabelText('Status')).toBeEnabled()

  respondWith(1, 1)
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('Showing 1–1 of 1')).toBeInTheDocument()
  expect(fetchMock).toHaveBeenCalledTimes(2)
})

test('pagination moves between pages and stops at the ends', async () => {
  respondWith(50, 100)
  const { visited, user } = renderQueue('/alerts?status=open')
  await screen.findByText('Page 1 of 2')
  expect(screen.getByRole('button', { name: /Previous/ })).toBeDisabled()

  await user.click(screen.getByRole('button', { name: /Next/ }))
  await screen.findByText('Page 2 of 2')
  expect(visited.at(-1)).toBe('/alerts?status=open&page=2')
  expect(lastRequest()).toContain('offset=50')
  expect(screen.getByRole('heading', { name: 'Alert queue' })).toHaveFocus()
  expect(screen.getByRole('button', { name: /Next/ })).toBeDisabled()

  await user.click(screen.getByRole('button', { name: /Previous/ }))
  await screen.findByText('Page 1 of 2')
  expect(visited.at(-1)).toBe('/alerts?status=open')
})

test('a page past the end offers page 1', async () => {
  respondWith(0, 100)
  const { visited, user } = renderQueue('/alerts?page=9')
  await screen.findByText('This page is empty.')
  expect(screen.queryByText(/Showing/)).not.toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Go to page 1' }))
  expect(screen.getByRole('heading', { name: 'Alert queue' })).toHaveFocus()
  expect(visited.at(-1)).toBe('/alerts')
})

test.each(['0', '-1', 'abc', '1.5', '', '99999999999999999999'])(
  'page=%s falls back to page 1',
  async (page) => {
    respondWith(1, 1)
    renderQueue(`/alerts?page=${page}`)
    await screen.findByText('Page 1 of 1')
    expect(lastRequest()).toContain('offset=0')
  },
)

test.each([
  ['the row', () => screen.getByText('14,790.14')],
  ['the rank link', () => screen.getByRole('link')],
])('clicking %s opens the alert once', async (_name, target) => {
  respondWith(1, 1)
  const { visited, user } = renderQueue()
  await screen.findByRole('link')

  await user.click(target())

  expect(screen.getByText('Alert page')).toBeInTheDocument()
  expect(visited).toEqual(['/alerts', '/alerts/101'])
})

test('ctrl-click on the link is left to the browser, and selecting text does not open', async () => {
  respondWith(1, 1)
  const { visited, user } = renderQueue()
  const link = await screen.findByRole('link')

  let leftToBrowser = false
  const onClick = (event: Event) => {
    leftToBrowser = !event.defaultPrevented
    event.preventDefault() // jsdom cannot open a tab
  }
  window.addEventListener('click', onClick, { once: true })
  await user.keyboard('{Control>}')
  await user.click(link)
  await user.keyboard('{/Control}')
  expect(leftToBrowser).toBe(true)

  const amount = screen.getByText('14,790.14')
  window.getSelection()?.selectAllChildren(amount)
  fireEvent.click(amount)
  expect(visited).toEqual(['/alerts'])
})

test('an empty queue links to the replay page', async () => {
  respondWith(0, 0)
  renderQueue()
  expect(await screen.findByRole('link', { name: 'Replay a day' })).toHaveAttribute('href', '/replay')
})
