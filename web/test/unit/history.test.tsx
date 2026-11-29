import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { event } from './fixtures'
import { renderApp } from './render'
import { fail } from './server'

describe('history', () => {
  it('reloads with the new query when filters change', async () => {
    const { user, server } = renderApp('/history', 'viewer', {
      'GET /history': {
        items: [
          event({ actor: 'alice', message: 'created' }),
          event({ id: 'e2', kind: 'dns.deleted', subject: '', subject_id: 'cf-1', error: 'rate limited' }),
        ],
      },
    })
    expect(await screen.findByText('created')).toBeInTheDocument()
    expect(screen.getByText('시스템')).toBeInTheDocument()
    expect(screen.getByText('rate limited')).toBeInTheDocument()
    const last = () => server.requests('GET /history').at(-1)!.query.toString()
    expect(last()).toBe('limit=100')

    await user.click(screen.getByRole('button', { name: 'alice' }))
    await vi.waitFor(() => expect(last()).toBe('actor=alice&limit=100'))
    await user.click(screen.getByRole('button', { name: 'dns.deleted' }))
    await vi.waitFor(() => expect(last()).toBe('kind=dns.deleted&actor=alice&limit=100'))
    // Without a subject name, the ID is shown
    await user.click(screen.getByRole('button', { name: 'cf-1' }))
    await vi.waitFor(() => expect(last()).toBe('kind=dns.deleted&actor=alice&subject_id=cf-1&limit=100'))

    await user.selectOptions(screen.getByLabelText('종류'), '')
    await user.clear(screen.getByLabelText('작업자'))
    await user.type(screen.getByLabelText('작업자'), ' bob ')
    await user.clear(screen.getByLabelText('대상 ID'))
    await user.selectOptions(screen.getByLabelText('개수'), '500')
    await vi.waitFor(() => expect(last()).toBe('actor=bob&limit=500'))

    const before = server.requests('GET /history').length
    await user.click(screen.getByRole('button', { name: '새로고침' }))
    await vi.waitFor(() => expect(server.requests('GET /history')).toHaveLength(before + 1))
  })

  it('reports an empty list or a load failure', async () => {
    const { unmount } = renderApp('/history', 'viewer', { 'GET /history': { items: [] } })
    expect(await screen.findByText('이력이 없습니다.')).toBeInTheDocument()
    unmount()
    renderApp('/history', 'viewer', { 'GET /history': fail(400, 'invalid kind') })
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid kind')
  })
})
