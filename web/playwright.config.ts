import { defineConfig } from '@playwright/test'

// E2E 테스트(npm run test:e2e). 실제 Go 서버(test/e2e/server.mjs)에 브라우저로 접속한다.
// 기본은 설치된 Google Chrome을 쓴다. CI에서는 `npx playwright install chromium` 후 E2E_CHANNEL=chromium.
const port = Number(process.env.E2E_PORT ?? 58090)

export default defineConfig({
  testDir: 'test/e2e',
  // 모든 테스트가 서버 하나(DB 하나)를 함께 쓰므로 순서대로 돈다
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  outputDir: 'test-results',
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    channel: process.env.E2E_CHANNEL ?? 'chrome',
    locale: 'ko-KR',
    trace: 'retain-on-failure',
  },
  webServer: {
    command: 'node test/e2e/server.mjs',
    url: `http://127.0.0.1:${port}/healthz`,
    timeout: 180_000,
    reuseExistingServer: false,
    stdout: 'ignore',
    stderr: 'pipe',
  },
})
