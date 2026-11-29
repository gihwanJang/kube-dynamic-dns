import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useAction, useResource } from '../../src/hooks'
import { deferred } from './server'

describe('useResource', () => {
  it('keeps the loaded value and reloads on reload or deps change', async () => {
    let n = 0
    const load = vi.fn(async () => ++n)
    const { result, rerender } = renderHook(({ dep }) => useResource(load, [dep]), { initialProps: { dep: 'a' } })
    expect(result.current.loading).toBe(true)
    await waitFor(() => expect(result.current.data).toBe(1))
    expect(result.current.loading).toBe(false)

    act(() => result.current.reload())
    await waitFor(() => expect(result.current.data).toBe(2))
    rerender({ dep: 'b' })
    await waitFor(() => expect(result.current.data).toBe(3))
  })

  it('keeps the error message on failure and clears it on success', async () => {
    const load = vi.fn().mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce('ok')
    const { result } = renderHook(() => useResource(load, []))
    await waitFor(() => expect(result.current.error).toBe('boom'))
    act(() => result.current.reload())
    await waitFor(() => expect(result.current.data).toBe('ok'))
    expect(result.current.error).toBe('')
  })

  it('ignores requests that finish after unmount', async () => {
    const ok = deferred<string>()
    const bad = deferred<string>()
    const a = renderHook(() => useResource(() => ok.promise, []))
    const b = renderHook(() => useResource(() => bad.promise, []))
    a.unmount()
    b.unmount()
    await act(async () => {
      ok.resolve('late')
      bad.reject(new Error('late'))
      await Promise.allSettled([ok.promise, bad.promise])
    })
    expect(a.result.current.data).toBeUndefined()
    expect(b.result.current.error).toBe('')
    expect(a.result.current.loading).toBe(true)
  })
})

describe('useAction', () => {
  it('reports the busy state and the result', async () => {
    const { result } = renderHook(() => useAction())
    const d = deferred()
    let done!: Promise<boolean>
    act(() => {
      done = result.current.run(() => d.promise)
    })
    expect(result.current.busy).toBe(true)
    await act(async () => d.resolve(undefined))
    await expect(done).resolves.toBe(true)
    expect(result.current.busy).toBe(false)
  })

  it('returns false and keeps the error on failure; setError overrides it', async () => {
    const { result } = renderHook(() => useAction())
    let ok!: boolean
    await act(async () => {
      ok = await result.current.run(() => Promise.reject(new Error('nope')))
    })
    expect(ok).toBe(false)
    expect(result.current.error).toBe('nope')
    act(() => result.current.setError('custom'))
    expect(result.current.error).toBe('custom')
  })
})
