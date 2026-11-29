import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Card, HealthBadge, LocaleSelect } from '../../src/components/ui'
import { formatTime } from '../../src/i18n'
import { now } from './fixtures'

describe('HealthBadge', () => {
  it('shows the status name and puts the message or check time in the tooltip', () => {
    render(
      <>
        <HealthBadge health={{ status: 'unhealthy', message: 'connection refused' }} />
        <HealthBadge health={{ status: 'healthy', checked_at: now }} />
        <HealthBadge health={{ status: 'unknown' }} />
      </>,
    )
    // Outside I18nProvider the UI is English.
    expect(screen.getByText('Unhealthy')).toHaveAttribute('title', 'connection refused')
    expect(screen.getByText('Healthy')).toHaveAttribute('title', formatTime(now, 'en'))
    expect(screen.getByText('Unknown')).toHaveAttribute('title', '—')
  })

  it('shows unknown statuses as they are', () => {
    // @ts-expect-error a status added by a newer server
    render(<HealthBadge health={{ status: 'degraded' }} />)
    expect(screen.getByText('degraded')).toHaveClass('badge-degraded')
  })
})

describe('Card', () => {
  it('omits the header without a title or actions', () => {
    const { container } = render(<Card>body</Card>)
    expect(container.querySelector('.card-header')).toBeNull()
    render(<Card actions={<button>action</button>}>x</Card>)
    expect(screen.getByRole('button', { name: 'action' })).toBeInTheDocument()
  })
})

describe('LocaleSelect', () => {
  it('cannot change the language outside I18nProvider', () => {
    render(<LocaleSelect />)
    const select = screen.getByRole('combobox', { name: 'Language' })
    fireEvent.change(select, { target: { value: 'ko' } })
    expect(select).toHaveValue('en')
  })
})
