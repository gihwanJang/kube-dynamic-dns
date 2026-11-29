import { expect, test, type Page } from '@playwright/test'

// Scenarios run in order against a single real server. Later tests use users and records created by earlier ones.
// The browser runs with locale ko-KR, so UI text assertions are in Korean on purpose.
test.describe.configure({ mode: 'serial' })

const port = Number(process.env.E2E_PORT ?? 58090)
const password = { admin: 'e2e-admin-password', editor: 'editor-password', viewer: 'viewer-password' }

async function login(page: Page, username: string, pw: string) {
  await page.goto('/')
  await page.getByLabel('사용자 이름').fill(username)
  await page.getByLabel('비밀번호').fill(pw)
  await page.getByRole('button', { name: '로그인' }).click()
  await expect(page.getByRole('heading', { name: '레코드' })).toBeVisible()
}

test('cannot log in with a wrong password', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('사용자 이름').fill('admin')
  await page.getByLabel('비밀번호').fill('wrong-password')
  await page.getByRole('button', { name: '로그인' }).click()
  await expect(page.getByRole('alert')).toContainText('invalid username or password')
})

test('admin creates editor and viewer', async ({ page }) => {
  await login(page, 'admin', password.admin)
  await page.getByRole('link', { name: '사용자' }).click()
  for (const role of ['editor', 'viewer'] as const) {
    await page.getByRole('button', { name: '새 사용자' }).click()
    await page.getByLabel(/^사용자 이름/).fill(role)
    await page.getByLabel(/^비밀번호/).fill(password[role])
    await page.getByLabel(/^역할/).selectOption(role)
    await page.getByRole('button', { name: '만들기' }).click()
    await expect(page.getByRole('row', { name: new RegExp(`^${role}`) })).toBeVisible()
  }
  await expect(page.getByRole('row')).toHaveCount(4) // header + admin, editor, viewer
})

test('editor attaches an IP to a record and runs a health check', async ({ page }) => {
  await login(page, 'editor', password.editor)
  await expect(page.getByRole('link', { name: '사용자' })).toHaveCount(0)

  await page.getByRole('button', { name: '새 레코드' }).click()
  await page.getByLabel('이름', { exact: true }).fill('app.e2e.example.com')
  await page.getByRole('button', { name: '만들기' }).click()
  await expect(page.getByRole('heading', { name: 'app.e2e.example.com' })).toBeVisible()

  // Target the server itself (127.0.0.1) so the health check never leaves the machine
  await page.getByPlaceholder(/새 IPv4/).fill('127.0.0.1')
  await page.getByRole('button', { name: 'IP 추가' }).click()
  await expect(page.getByText('타겟 (1)')).toBeVisible()

  await page.getByRole('link', { name: '127.0.0.1' }).click()
  await expect(page.getByRole('heading', { name: '127.0.0.1' })).toBeVisible()
  await page.getByLabel('포트').fill(String(port))
  await page.getByRole('button', { name: '저장' }).click()
  await page.getByRole('button', { name: '지금 검사' }).click()
  await expect(page.getByText(/검사 결과/)).toContainText('정상')
  await expect(page.getByRole('link', { name: 'app.e2e.example.com' })).toBeVisible()

  // History records the actor
  await page.getByRole('link', { name: '이력' }).click()
  await page.getByLabel('작업자').fill('editor')
  await expect(page.getByRole('button', { name: 'record.created' }).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'target.health_check_changed' }).first()).toBeVisible()
})

test('viewer has read-only access', async ({ page }) => {
  await login(page, 'viewer', password.viewer)
  await expect(page.getByRole('button', { name: '새 레코드' })).toHaveCount(0)
  await page.getByRole('link', { name: 'app.e2e.example.com' }).click()
  await expect(page.getByLabel('이름', { exact: true })).toBeDisabled()
  await expect(page.getByRole('button', { name: '삭제' })).toHaveCount(0)

  // User management stays closed even when navigated to directly
  await page.goto('/users')
  await expect(page.getByRole('heading', { name: '레코드' })).toBeVisible()

  // The server has no DNS vendor configured
  await page.getByRole('link', { name: 'DNS 벤더' }).click()
  await expect(page.getByText(/DNS 벤더가 설정되지 않았습니다/)).toBeVisible()
})

test('an issued API token calls the API and is rejected after revocation', async ({ page, request }) => {
  await login(page, 'viewer', password.viewer)
  await page.getByRole('link', { name: /viewer/ }).click()
  await page.getByPlaceholder(/토큰 이름/).fill('e2e')
  await page.getByRole('button', { name: '발급' }).click()
  const secret = (await page.locator('.secret code').textContent())!
  expect(secret).toMatch(/^kdd_/)

  const auth = { Authorization: `Bearer ${secret}` }
  const list = await request.get('/api/v1/records', { headers: auth })
  expect(list.status()).toBe(200)
  expect((await list.json()).items.map((r: { name: string }) => r.name)).toContain('app.e2e.example.com')
  // A viewer token cannot make changes
  const create = await request.post('/api/v1/records', { headers: auth, data: { name: 'x.example.com', type: 'A', ttl: 60 } })
  expect(create.status()).toBe(403)

  page.once('dialog', (d) => d.accept())
  await page.getByRole('button', { name: '폐기' }).click()
  await expect(page.getByText('발급한 토큰이 없습니다.')).toBeVisible()
  expect((await request.get('/api/v1/records', { headers: auth })).status()).toBe(401)
})

test('a cookie alone without a CSRF token cannot change state', async ({ page }) => {
  await login(page, 'editor', password.editor)
  const status = await page.evaluate(async () => {
    const res = await fetch('/api/v1/records', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: 'csrf.example.com', type: 'A', ttl: 60 }),
    })
    return res.status
  })
  expect(status).toBe(403)
})

test('after changing the password, log in with the new one', async ({ page }) => {
  await login(page, 'editor', password.editor)
  await page.getByRole('link', { name: /editor/ }).click()
  await page.getByLabel('현재 비밀번호').fill(password.editor)
  await page.getByLabel(/^새 비밀번호8자/).fill('editor-password-2')
  await page.getByLabel('새 비밀번호 확인').fill('editor-password-2')
  await page.getByRole('button', { name: '변경' }).click()
  await expect(page.getByText(/비밀번호를 바꿨습니다/)).toBeVisible()

  await page.getByRole('button', { name: '로그아웃' }).click()
  await expect(page.getByRole('button', { name: '로그인' })).toBeVisible()
  await login(page, 'editor', 'editor-password-2')
})

test('disabling a user ends that user\'s session', async ({ browser }) => {
  const viewer = await (await browser.newContext()).newPage()
  await login(viewer, 'viewer', password.viewer)

  const admin = await (await browser.newContext()).newPage()
  await login(admin, 'admin', password.admin)
  await admin.getByRole('link', { name: '사용자' }).click()
  await admin.getByRole('row', { name: /^viewer/ }).getByRole('button', { name: '비활성화' }).click()
  await expect(admin.getByRole('row', { name: /^viewer/ })).toContainText('비활성')

  // The next API call gets 401 and returns to the login screen
  await viewer.getByRole('link', { name: '타겟' }).click()
  await expect(viewer.getByRole('button', { name: '로그인' })).toBeVisible()
})
