import { useCallback, useEffect, useState } from 'react'
import { useI18n } from './i18n'

export interface Resource<T> {
  data: T | undefined
  error: string
  loading: boolean
  reload: () => void
}

/** useResource runs load and keeps its result in state. It loads again when deps change or reload is called. */
export function useResource<T>(load: () => Promise<T>, deps: unknown[]): Resource<T> {
  const { formatError } = useI18n()
  const [data, setData] = useState<T>()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [tick, setTick] = useState(0)

  useEffect(() => {
    let alive = true
    setLoading(true)
    load()
      .then((d) => {
        if (!alive) return
        setData(d)
        setError('')
      })
      .catch((err) => alive && setError(formatError(err)))
      .finally(() => alive && setLoading(false))
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick])

  const reload = useCallback(() => setTick((t) => t + 1), [])
  return { data, error, loading, reload }
}

/** useAction runs async actions and tracks the busy state and error. run returns true on success. */
export function useAction() {
  const { formatError } = useI18n()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const run = useCallback(async (fn: () => Promise<unknown>): Promise<boolean> => {
    setBusy(true)
    setError('')
    try {
      await fn()
      return true
    } catch (err) {
      setError(formatError(err))
      return false
    } finally {
      setBusy(false)
    }
  }, [formatError])

  return { busy, error, setError, run }
}
