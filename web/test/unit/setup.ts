import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, expect } from 'vitest'
import { current } from './server'

afterEach(() => {
  cleanup()
  // 가짜 서버에 없는 API를 부르면 테스트를 실패시킨다 (화면에 오류만 뜨고 지나가지 않도록)
  const server = current()
  if (server) expect(server.unhandled, '처리되지 않은 API 요청').toEqual([])
})
