import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

// 컴포넌트 테스트(npm test). 브라우저 대신 jsdom에서 돌고, API는 test/unit/server.ts의 가짜 서버가 응답한다.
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
