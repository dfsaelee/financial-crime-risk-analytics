import { act, renderHook } from '@testing-library/react'
import { expect, test } from 'vitest'
import { useApi } from './useApi'

/** Renders the hook with requests that the test settles by hand, in any order. */
function setup() {
  const calls: { id: number; resolve: (data: string) => void; reject: (error: Error) => void }[] =
    []
  const hook = renderHook(
    ({ id }) =>
      useApi(
        () => new Promise<string>((resolve, reject) => calls.push({ id, resolve, reject })),
        [id],
      ),
    { initialProps: { id: 1 } },
  )
  return { calls, ...hook }
}

test('new deps hide the old data, and a late stale response is ignored', async () => {
  const { calls, result, rerender } = setup()
  await act(async () => calls[0].resolve('one'))
  expect(result.current).toMatchObject({ data: 'one', loading: false })

  rerender({ id: 2 })
  expect(result.current).toMatchObject({ data: undefined, loading: true })

  rerender({ id: 3 })
  expect(calls.map((c) => c.id)).toEqual([1, 2, 3])
  await act(async () => calls[2].resolve('three'))
  await act(async () => calls[1].resolve('two, late'))
  expect(result.current).toMatchObject({ data: 'three', loading: false })
})

test('reload refetches and keeps the current data meanwhile', async () => {
  const { calls, result } = setup()
  await act(async () => calls[0].resolve('before'))

  act(() => result.current.reload())
  expect(calls).toHaveLength(2)
  expect(result.current).toMatchObject({ data: 'before', loading: true })

  await act(async () => calls[1].resolve('after'))
  expect(result.current).toMatchObject({ data: 'after', loading: false })
})

test('a failed reload reports the error and keeps the data', async () => {
  const { calls, result } = setup()
  await act(async () => calls[0].resolve('before'))

  act(() => result.current.reload())
  const error = new Error('down')
  await act(async () => calls[1].reject(error))
  expect(result.current).toMatchObject({ data: 'before', error, loading: false })
})

test('reload clears a first-load error and can recover', async () => {
  const { calls, result } = setup()
  const error = new Error('down')
  await act(async () => calls[0].reject(error))
  expect(result.current).toMatchObject({ data: undefined, error, loading: false })

  act(() => result.current.reload())
  expect(result.current).toMatchObject({ error: undefined, loading: true })
  await act(async () => calls[1].resolve('up'))
  expect(result.current).toMatchObject({ data: 'up', error: undefined, loading: false })
})
