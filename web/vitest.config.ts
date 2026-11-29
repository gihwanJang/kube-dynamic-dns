import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

// Component tests (npm test). They run in jsdom instead of a browser; the fake server in test/unit/server.ts answers API calls.
export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    include: ['test/unit/**/*.test.{ts,tsx}'],
    setupFiles: ['test/unit/setup.ts'],
    restoreMocks: true,
    unstubGlobals: true,
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,tsx}'],
      reporter: ['text-summary', 'text', 'html'],
      reportsDirectory: 'coverage',
      thresholds: { 100: true },
    },
  },
})
