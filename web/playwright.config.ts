import { defineConfig } from '@playwright/test'

// E2E tests (npm run test:e2e). A browser connects to the real Go server (test/e2e/server.mjs).
// Uses the installed Google Chrome by default. In CI, run `npx playwright install chromium` and set E2E_CHANNEL=chromium.
const port = Number(process.env.E2E_PORT ?? 58090)

export default defineConfig({
  testDir: 'test/e2e',
  // All tests share one server (one DB), so they run serially
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  outputDir: 'test-results',
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    channel: process.env.E2E_CHANNEL ?? 'chrome',
    // The E2E suite exercises the Korean UI.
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
