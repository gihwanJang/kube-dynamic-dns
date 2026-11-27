import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Card, HealthBadge, formatTime } from '../../src/components/ui'
import { now } from './fixtures'

describe('formatTime', () => {
  it('값이 없으면 —', () => {
    expect(formatTime(undefined)).toBe('—')
    expect(formatTime(now)).toBe(new Date(now).toLocaleString())
  })
})

describe('HealthBadge', () => {
  it('상태 이름을 한글로 보여 주고, 툴팁에 메시지나 검사 시각을 넣는다', () => {
    render(
      <>
        <HealthBadge health={{ status: 'unhealthy', message: 'connection refused' }} />
        <HealthBadge health={{ status: 'healthy', checked_at: now }} />
        <HealthBadge health={{ status: 'unknown' }} />
      </>,
    )
    expect(screen.getByText('비정상')).toHaveAttribute('title', 'connection refused')
    expect(screen.getByText('정상')).toHaveAttribute('title', formatTime(now))
    expect(screen.getByText('미확인')).toHaveAttribute('title', '—')
  })

  it('모르는 상태는 그대로 보여 준다', () => {
    // @ts-expect-error 서버가 새 상태를 추가한 경우
    render(<HealthBadge health={{ status: 'degraded' }} />)
    expect(screen.getByText('degraded')).toHaveClass('badge-degraded')
  })
})

describe('Card', () => {
  it('제목이나 동작이 없으면 머리글을 그리지 않는다', () => {
    const { container } = render(<Card>본문</Card>)
    expect(container.querySelector('.card-header')).toBeNull()
    render(<Card actions={<button>동작</button>}>x</Card>)
    expect(screen.getByRole('button', { name: '동작' })).toBeInTheDocument()
  })
})
