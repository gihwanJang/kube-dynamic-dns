import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, expect } from 'vitest'
import { current } from './server'

afterEach(() => {
  cleanup()
  // Fail the test when it calls an API the fake server does not handle (instead of only showing an error on screen)
  const server = current()
  if (server) expect(server.unhandled, 'unhandled API requests').toEqual([])
})
