import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useAction, useResource } from '../../src/hooks'
import { deferred } from './server'

describe('useResource', () => {
  it('불러온 값을 들고 있고 reload나 deps 변경 때 다시 불러온다', async () => {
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

  it('실패하면 오류 메시지를 들고, 다시 성공하면 지운다', async () => {
    const load = vi.fn().mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce('ok')
    const { result } = renderHook(() => useResource(load, []))
    await waitFor(() => expect(result.current.error).toBe('boom'))
    act(() => result.current.reload())
    await waitFor(() => expect(result.current.data).toBe('ok'))
    expect(result.current.error).toBe('')
  })

  it('언마운트된 뒤에 끝난 요청은 무시한다', async () => {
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
  it('진행 중 상태와 결과를 알려 준다', async () => {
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

  it('실패하면 false와 오류 메시지를 남기고, setError로 직접 바꿀 수 있다', async () => {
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
