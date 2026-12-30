// @vitest-environment node
import { beforeEach, expect, test, vi } from 'vitest'
import { ApiError, getAlert, listAlerts, postDecision } from './client'

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock)
})

test('listAlerts leaves out empty filters', async () => {
  const page = { items: [], total: 0 }
  fetchMock.mockResolvedValue(Response.json(page))

  await expect(listAlerts({ day: '', status: '', limit: 50, offset: 0 })).resolves.toEqual(page)

  expect(fetchMock.mock.calls[0][0]).toBe('/api/alerts?limit=50&offset=0')
})

test('listAlerts sends the filters that are set', async () => {
  fetchMock.mockResolvedValue(Response.json({ items: [], total: 0 }))

  await listAlerts({ day: '2022-09-11', status: 'open', limit: 50, offset: 50 })

  expect(fetchMock.mock.calls[0][0]).toBe(
    '/api/alerts?day=2022-09-11&status=open&limit=50&offset=50',
  )
})

test.each([400, 404, 409])('a %i response throws ApiError with the text body', async (status) => {
  fetchMock.mockResolvedValue(new Response('reason from server\n', { status }))

  const error = await getAlert(7).catch((e: unknown) => e)

  expect(fetchMock.mock.calls[0][0]).toBe('/api/alerts/7')
  expect(error).toBeInstanceOf(ApiError)
  expect(error).toMatchObject({ status, message: 'reason from server' })
})

test('an empty error body falls back to the status text', async () => {
  fetchMock.mockResolvedValue(new Response('', { status: 500, statusText: 'Internal Server Error' }))

  await expect(getAlert(7)).rejects.toMatchObject({
    status: 500,
    message: 'Internal Server Error',
  })
})

test('a network failure gives status 0', async () => {
  fetchMock.mockRejectedValue(new TypeError('Failed to fetch'))

  const error = await getAlert(7).catch((e: unknown) => e)

  expect(error).toBeInstanceOf(ApiError)
  expect(error).toMatchObject({
    status: 0,
    message: expect.stringContaining('Cannot reach the review API'),
  })
})

test('postDecision sends exactly the action and note as JSON', async () => {
  fetchMock.mockResolvedValue(Response.json({ status: 'reviewed', decision: {} }))

  await postDecision(7, 'review', 'Checked.')

  const [url, init] = fetchMock.mock.calls[0]
  expect(url).toBe('/api/alerts/7/decisions')
  expect(init?.method).toBe('POST')
  expect(new Headers(init?.headers).get('Content-Type')).toBe('application/json')
  expect(JSON.parse(init?.body as string)).toEqual({ action: 'review', note: 'Checked.' })
})
