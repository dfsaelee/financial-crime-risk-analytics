import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, expect, test, vi } from 'vitest'
import type { AlertDetail } from '../api/types'
import AlertPage from './AlertPage'

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock)
})

// Rank 1 of the September 11 replay.
const detail: AlertDetail = {
  id: 1,
  day: '2022-09-11',
  source_sha256: '3126afb8',
  row: 12277155,
  rank: 1,
  status: 'open',
  score: 0.9883483606751874,
  model_version: 'flow-v1',
  timestamp: '2022-09-11 08:54:00',
  amount_millionths: 14790140000,
  currency: 'US Dollar',
  format: 'ACH',
  sender: '1:8001B9F20',
  recipient: '11:8000764B0',
  received_millionths: 14790140000,
  receiving_currency: 'US Dollar',
  earlier_same_day: {
    sender_sent: 1,
    sender_received: 1,
    recipient_received: 2,
    recipient_sent: 8,
    sender_recipients: 1,
    recipient_senders: 2,
    prior_pair_count: 0,
  },
  sender_sent_last_hour: 0,
  sender_received_last_hour: 0,
  drivers: [
    { feature: 'log_amount_vs_median', value: 2.7075, log_odds_effect: 1.957 },
    { feature: 'format_ACH', value: 1, log_odds_effect: 8.6431 },
    { feature: 'minutes_since_outbound', value: 183, log_odds_effect: -1.0961 },
  ],
  history: [],
}

const respondWith = (body: object) =>
  fetchMock.mockImplementation(async () => Response.json(body))

function QueueStub() {
  const { search } = useLocation()
  return (
    <>
      <p>Queue {search}</p>
      <Link to="/alerts/1">Open</Link>
    </>
  )
}

function renderAt(url: string) {
  render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/alerts" element={<QueueStub />} />
        <Route path="/alerts/:id" element={<AlertPage />} />
      </Routes>
    </MemoryRouter>,
  )
  return userEvent.setup()
}

const findCard = async (name: string) =>
  within((await screen.findByRole('heading', { level: 2, name })).closest('section')!)

/** The value next to a name in a key-value list. */
const valueOf = (card: ReturnType<typeof within>, name: string) =>
  card.getByText(name).nextElementSibling?.textContent

test('shows the recorded details', async () => {
  respondWith(detail)
  renderAt('/alerts/1')
  expect(screen.getByRole('status')).toHaveTextContent('Loading alert…')

  const payment = await findCard('Payment')
  expect(fetchMock.mock.calls[0][0]).toBe('/api/alerts/1')
  expect(screen.getByRole('heading', { level: 1, name: 'Alert #1' })).toBeInTheDocument()
  expect(screen.getByText('Open')).toBeInTheDocument()
  expect(valueOf(payment, 'Time (as recorded)')).toBe('2022-09-11 08:54:00')
  expect(valueOf(payment, 'Sender')).toBe('Bank 1 · 8001B9F20')
  expect(valueOf(payment, 'Recipient')).toBe('Bank 11 · 8000764B0')
  expect(valueOf(payment, 'Paid')).toBe('14,790.14 US Dollar')
  expect(valueOf(payment, 'Received')).toBe('14,790.14 US Dollar')
  expect(valueOf(payment, 'Format')).toBe('ACH')
  expect(valueOf(payment, 'Source row')).toBe('12277155')

  const score = await findCard('Model score')
  expect(score.getByText('0.9883')).toBeInTheDocument()
  expect(score.getByText('flow-v1')).toBeInTheDocument()
  expect(
    score.getByText('A prioritization signal for review order. It is not a measure of wrongdoing.'),
  ).toBeInTheDocument()

  const context = await findCard('Earlier activity today')
  expect(valueOf(context, 'Payments the recipient made earlier today')).toBe('8')
  expect(valueOf(context, 'Sender in the 60 minutes before')).toBe('0 sent, 0 received')

  expect((await findCard('History')).getByText('No decisions yet.')).toBeInTheDocument()
})

test('lists indicators by size of effect, with bars relative to the largest', async () => {
  respondWith(detail)
  renderAt('/alerts/1')

  const card = await findCard('Model indicators')
  const rows = card.getAllByRole('listitem')
  expect(rows.map((row) => row.textContent)).toEqual([
    '▲Payment format: ACH raises priority+8.64',
    '▲Amount compared with typical2.71 raises priority+1.96',
    "▼Minutes since sender's last outgoing payment183 lowers priority-1.10",
  ])
  const widths = rows.map((row) => row.querySelector<HTMLElement>('.bar span')!.style.width)
  expect(widths[0]).toBe('100%')
  expect(parseFloat(widths[2])).toBeCloseTo(12.68, 1)
  expect(
    card.getByText(
      'Effects show how each input moved this score in the model. They are not proven causes.',
    ),
  ).toBeInTheDocument()
})

test('an all-zero effect draws an empty bar', async () => {
  respondWith({ ...detail, drivers: [{ feature: 'hour', value: 8, log_odds_effect: 0 }] })
  renderAt('/alerts/1')

  const row = (await findCard('Model indicators')).getByRole('listitem')
  expect(row.querySelector<HTMLElement>('.bar span')!.style.width).toBe('0%')
})

test('says so when context and indicators were not recorded', async () => {
  respondWith({ ...detail, earlier_same_day: null, drivers: null })
  renderAt('/alerts/1')

  expect(
    await screen.findByText('Earlier activity was not recorded for this alert.'),
  ).toBeInTheDocument()
  expect(screen.getByText('No model indicators were recorded.')).toBeInTheDocument()
})

test('shows history in server order', async () => {
  const decision = { actor: 'analyst-7', timestamp: '2026-12-28T23:04:11.123Z' }
  respondWith({
    ...detail,
    status: 'escalated',
    history: [
      { ...decision, action: 'review', note: 'First.\nSecond line.' },
      { ...decision, action: 'escalate', note: 'Passed on.' },
    ],
  })
  renderAt('/alerts/1')

  const [first, second] = (await findCard('History')).getAllByRole('listitem')
  expect(first).toHaveTextContent('2026-12-28 23:04 UTC · analyst-7 · Reviewed')
  expect(first.querySelector('.note')?.textContent).toBe('First.\nSecond line.')
  expect(second).toHaveTextContent('Escalated')
  expect(second).toHaveTextContent('Passed on.')
})

test('never shows labels, even if a response contains one', async () => {
  respondWith({ ...detail, is_laundering: 1 })
  renderAt('/alerts/1')

  await findCard('Payment')
  expect(document.body.textContent).not.toMatch(/laundering|label/i)
})

test('never shows evaluation results', async () => {
  respondWith(detail)
  renderAt('/alerts/1')

  await findCard('Payment')
  expect(document.body.textContent).not.toMatch(/synthetic positive|precision|recall/i)
})

test.each(['abc', '0', '-1', '1.5', '01', '99999999999999999999'])(
  'ID %s is not found without calling the API',
  (id) => {
    renderAt(`/alerts/${id}`)
    expect(screen.getByRole('heading', { name: 'Alert not found' })).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  },
)

test('a 404 shows not found with a link back', async () => {
  fetchMock.mockResolvedValue(new Response('alert not found', { status: 404 }))
  renderAt('/alerts/999999')

  expect(await screen.findByRole('heading', { name: 'Alert not found' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /Back to queue/ })).toHaveAttribute('href', '/alerts')
})

test('an error can be retried', async () => {
  fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))
  const user = renderAt('/alerts/1')
  expect(await screen.findByRole('alert')).toHaveTextContent('Cannot reach the review API')

  respondWith(detail)
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  await findCard('Payment')
})

test('Back to queue restores the queue it came from', async () => {
  respondWith(detail)
  const user = renderAt('/alerts?status=open&page=2')
  await user.click(screen.getByRole('link', { name: 'Open' }))
  await user.click(screen.getByRole('link', { name: /Back to queue/ }))
  expect(screen.getByText('Queue ?status=open&page=2')).toBeInTheDocument()
})

test('Back to queue opens the plain queue when the alert was opened directly', async () => {
  respondWith(detail)
  const user = renderAt('/alerts/1')
  await user.click(screen.getByRole('link', { name: /Back to queue/ }))
  expect(screen.getByText('Queue')).toBeInTheDocument()
})

/** The API answers in this order: first load, then usually POST and refetch. */
const respondInOrder = (...responses: (Response | Error)[]) => {
  for (const response of responses) {
    if (response instanceof Error) fetchMock.mockRejectedValueOnce(response)
    else fetchMock.mockResolvedValueOnce(response)
  }
}
const alertResponse = (changes: Partial<AlertDetail> = {}) =>
  Response.json({ ...detail, ...changes })
const recorded = () => Response.json({ status: 'reviewed', decision: {} })
const conflict = () => new Response('decision not allowed', { status: 409 })
const decision = (action: 'review' | 'dismiss' | 'escalate', note: string) => ({
  action,
  note,
  actor: 'local-demo',
  timestamp: '2026-12-28T23:04:11Z',
})
const posts = () => fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')
const noteBox = () => screen.getByRole('textbox', { name: 'Note' })
const submitButton = () => screen.getByRole('button', { name: 'Record decision' })

async function submitDecision(action: string, note: string) {
  const user = renderAt('/alerts/1')
  await user.click(await screen.findByRole('radio', { name: action }))
  await user.type(noteBox(), note)
  await user.click(submitButton())
  return user
}

test('submit needs an action and a note of 1 to 2,000 characters', async () => {
  respondWith(detail)
  const user = renderAt('/alerts/1')
  await findCard('Decision')
  expect(screen.getAllByRole('radio')).toHaveLength(3)

  await user.type(noteBox(), '   ')
  await user.click(screen.getByRole('radio', { name: 'Review' }))
  expect(submitButton()).toBeDisabled()
  expect(screen.getByText('0 / 2000')).toBeInTheDocument()

  // Each emoji is two UTF-16 units but one character.
  fireEvent.change(noteBox(), { target: { value: ` ${'😀'.repeat(2000)} ` } })
  expect(submitButton()).toBeEnabled()
  fireEvent.change(noteBox(), { target: { value: 'x'.repeat(2001) } })
  expect(submitButton()).toBeDisabled()
  expect(noteBox()).toBeInvalid()
  expect(noteBox()).toHaveAccessibleDescription('Too long: 2001 / 2000')
})

test('a recorded decision is confirmed and the alert is refetched', async () => {
  respondInOrder(
    alertResponse(),
    recorded(),
    alertResponse({ status: 'reviewed', history: [decision('review', 'Checked.')] }),
  )
  await submitDecision('Review', '  Checked. ')

  expect(await screen.findByText('Checked.')).toBeInTheDocument()
  expect(posts()).toHaveLength(1)
  expect(posts()[0][0]).toBe('/api/alerts/1/decisions')
  expect(JSON.parse(posts()[0][1]?.body as string)).toEqual({ action: 'review', note: 'Checked.' })

  expect(screen.getByRole('status')).toHaveTextContent('Decision recorded.')
  expect(screen.getByRole('status')).toHaveFocus()
  expect(noteBox()).toHaveValue('')
  expect(screen.getAllByRole('radio').map((r) => (r as HTMLInputElement).value)).toEqual([
    'dismiss',
    'escalate',
  ])
  for (const radio of screen.getAllByRole('radio')) expect(radio).not.toBeChecked()
})

test('the confirmation stays when a final status replaces the form', async () => {
  respondInOrder(alertResponse(), recorded(), alertResponse({ status: 'escalated' }))
  await submitDecision('Escalate', 'Passed on.')

  await screen.findByText('Final decision recorded. No further actions.')
  expect(screen.getByRole('status')).toHaveTextContent('Decision recorded.')
  expect(screen.getByRole('status')).toHaveFocus()
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
})

test.each(['dismissed', 'escalated'] as const)('a %s alert has no form', async (status) => {
  respondWith({ ...detail, status })
  renderAt('/alerts/1')
  const card = await findCard('Decision')
  expect(card.getByText('Final decision recorded. No further actions.')).toBeInTheDocument()
  expect(card.queryByRole('radio')).not.toBeInTheDocument()
})

test('the form is locked while saving, and a second submit is ignored', async () => {
  let finishPost: (response: Response) => void = () => {}
  respondInOrder(alertResponse())
  const user = renderAt('/alerts/1')
  await user.click(await screen.findByRole('radio', { name: 'Review' }))
  await user.type(noteBox(), 'Checked.')
  fetchMock.mockReturnValueOnce(new Promise((resolve) => (finishPost = resolve)))

  const form = noteBox().closest('form')!
  // One act, so both events arrive before React re-renders.
  act(() => {
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
  })
  expect(await screen.findByRole('button', { name: 'Saving…' })).toBeDisabled()
  expect(noteBox()).toBeDisabled()
  expect(posts()).toHaveLength(1)

  respondInOrder(alertResponse({ status: 'reviewed' }))
  finishPost(recorded())
  await screen.findByText('Decision recorded.')
  expect(posts()).toHaveLength(1)
})

test('a 409 refetches, keeps the note and drops an action that is no longer allowed', async () => {
  respondInOrder(alertResponse(), conflict(), alertResponse({ status: 'reviewed' }))
  await submitDecision('Review', 'My note')

  await waitFor(() =>
    expect(screen.getByRole('alert')).toHaveTextContent(
      "This alert's status changed before your decision was saved. The latest version is shown below.",
    ),
  )
  expect(noteBox()).toHaveValue('My note')
  expect(screen.queryByRole('radio', { name: 'Review' })).not.toBeInTheDocument()
  for (const radio of screen.getAllByRole('radio')) expect(radio).not.toBeChecked()
  expect(submitButton()).toBeDisabled()
})

test('a 409 on an alert that is now final keeps the note readable', async () => {
  respondInOrder(alertResponse(), conflict(), alertResponse({ status: 'dismissed' }))
  await submitDecision('Review', 'My note')

  const unsaved = await screen.findByRole('textbox', { name: 'Your unsaved note' })
  expect(unsaved).toHaveValue('My note')
  expect(unsaved).toHaveAttribute('readonly')
  expect(screen.getByRole('alert')).toHaveTextContent('The latest version is shown below.')
})

test.each([
  ['a 400', new Response('note must be 1-2000 characters', { status: 400 }), 'note must be 1-2000'],
  ['a 500', new Response('internal error', { status: 500 }), 'internal error'],
  ['a network failure', new TypeError('Failed to fetch'), 'Cannot reach the review API'],
])('%s shows the message and keeps the input', async (_name, response, message) => {
  respondInOrder(alertResponse(), response)
  await submitDecision('Dismiss', 'My note')

  expect(await screen.findByRole('alert')).toHaveTextContent(message)
  expect(screen.getByRole('alert')).toHaveFocus()
  expect(noteBox()).toHaveValue('My note')
  expect(screen.getByRole('radio', { name: 'Dismiss' })).toBeChecked()
  expect(submitButton()).toBeEnabled()
  expect(fetchMock).toHaveBeenCalledTimes(2)
})

test('recorded, but the refetch fails: says both and locks the form until Retry works', async () => {
  respondInOrder(alertResponse(), recorded(), new TypeError('Failed to fetch'))
  const user = await submitDecision('Review', 'Checked.')

  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The latest version of this alert could not be loaded.',
  )
  expect(screen.getByRole('status')).toHaveTextContent('Decision recorded.')
  expect(noteBox()).toBeDisabled()
  for (const radio of screen.getAllByRole('radio')) expect(radio).toBeDisabled()

  respondInOrder(alertResponse({ status: 'reviewed' }))
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  await waitFor(() => expect(noteBox()).toBeEnabled())
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(screen.getByRole('status')).toHaveFocus()
  expect(screen.getAllByRole('radio')).toHaveLength(2)
  expect(posts()).toHaveLength(1)
})

test('a 409 whose refetch fails does not claim to show the latest version', async () => {
  respondInOrder(alertResponse(), conflict(), new Response('database down', { status: 500 }))
  await submitDecision('Review', 'My note')

  expect(await screen.findByText(/could not be loaded\. database down/)).toBeInTheDocument()
  expect(screen.getByText(/status changed before/)).toBeInTheDocument()
  expect(screen.queryByText(/is shown below/)).not.toBeInTheDocument()
  expect(noteBox()).toHaveValue('My note')
  expect(submitButton()).toBeDisabled()
})

test('messages and input do not carry over to another alert', async () => {
  respondInOrder(alertResponse(), new Response('internal error', { status: 500 }))
  render(
    <MemoryRouter initialEntries={['/alerts/1']}>
      <Link to="/alerts/2">Next alert</Link>
      <Routes>
        <Route path="/alerts/:id" element={<AlertPage />} />
      </Routes>
    </MemoryRouter>,
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('radio', { name: 'Review' }))
  await user.type(noteBox(), 'My note')
  await user.click(submitButton())
  await screen.findByRole('alert')

  respondInOrder(alertResponse({ id: 2 }))
  await user.click(screen.getByRole('link', { name: 'Next alert' }))
  await findCard('Decision')
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(noteBox()).toHaveValue('')
  expect(screen.getByRole('radio', { name: 'Review' })).not.toBeChecked()
})
