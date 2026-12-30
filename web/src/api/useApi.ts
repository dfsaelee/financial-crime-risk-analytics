import { useCallback, useEffect, useState } from 'react'

interface Result<T> {
  key: string
  version: number
  data?: T
  error?: Error
}

/**
 * Runs `fn` on mount, when `deps` change, and on `reload()`.
 *
 * New deps clear `data` at once. A reload keeps the current `data` while
 * `loading` is true, and also if the reload fails (`error` is then set too).
 */
export function useApi<T>(
  fn: () => Promise<T>,
  deps: readonly (string | number | null | undefined)[],
) {
  const key = JSON.stringify(deps)
  const [version, setVersion] = useState(0)
  const [result, setResult] = useState<Result<T>>()

  useEffect(() => {
    let ignore = false
    fn().then(
      (data) => {
        if (!ignore) setResult({ key, version, data })
      },
      (error: Error) => {
        if (ignore) return
        setResult((prev) => ({
          key,
          version,
          error,
          data: prev?.key === key ? prev.data : undefined,
        }))
      },
    )
    return () => {
      ignore = true
    }
    // `fn` is a new function on every render; `key` says when its inputs changed.
    // oxlint-disable-next-line react/exhaustive-deps
  }, [key, version])

  const reload = useCallback(() => setVersion((v) => v + 1), [])

  /** Edits the loaded data, for example with what a write returned. Follow with `reload()`. */
  const update = useCallback((change: (data: T) => T) => {
    setResult((prev) =>
      prev?.data === undefined ? prev : { ...prev, data: change(prev.data) },
    )
  }, [])

  // Comparing keys during render hides old data before the effect has even run.
  const current = result?.key === key ? result : undefined
  const loading = current?.version !== version
  return {
    data: current?.data,
    error: loading ? undefined : current?.error,
    loading,
    reload,
    update,
  }
}
