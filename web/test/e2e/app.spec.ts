import { expect, test, type Page } from '@playwright/test'

// 실제 서버 하나를 순서대로 쓰는 시나리오이다. 앞 테스트가 만든 사용자·레코드를 뒤 테스트가 쓴다.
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

test('잘못된 비밀번호로는 로그인할 수 없다', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('사용자 이름').fill('admin')
  await page.getByLabel('비밀번호').fill('wrong-password')
  await page.getByRole('button', { name: '로그인' }).click()
  await expect(page.getByRole('alert')).toContainText('invalid username or password')
})

test('admin이 editor와 viewer를 만든다', async ({ page }) => {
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
  await expect(page.getByRole('row')).toHaveCount(4) // 머리글 + admin, editor, viewer
})

test('editor가 레코드에 IP를 연결하고 헬스체크를 돌린다', async ({ page }) => {
  await login(page, 'editor', password.editor)
  await expect(page.getByRole('link', { name: '사용자' })).toHaveCount(0)

  await page.getByRole('button', { name: '새 레코드' }).click()
  await page.getByLabel('이름', { exact: true }).fill('app.e2e.example.com')
  await page.getByRole('button', { name: '만들기' }).click()
  await expect(page.getByRole('heading', { name: 'app.e2e.example.com' })).toBeVisible()

  // 서버 자신(127.0.0.1)을 타겟으로 추가해 헬스체크가 외부로 나가지 않게 한다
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

  // 이력에 작업자가 남는다
  await page.getByRole('link', { name: '이력' }).click()
  await page.getByLabel('작업자').fill('editor')
  await expect(page.getByRole('button', { name: 'record.created' }).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'target.health_check_changed' }).first()).toBeVisible()
})

test('viewer는 보기만 할 수 있다', async ({ page }) => {
  await login(page, 'viewer', password.viewer)
  await expect(page.getByRole('button', { name: '새 레코드' })).toHaveCount(0)
  await page.getByRole('link', { name: 'app.e2e.example.com' }).click()
  await expect(page.getByLabel('이름', { exact: true })).toBeDisabled()
  await expect(page.getByRole('button', { name: '삭제' })).toHaveCount(0)

  // 주소로 직접 들어가도 사용자 관리는 열리지 않는다
  await page.goto('/users')
  await expect(page.getByRole('heading', { name: '레코드' })).toBeVisible()

  // DNS 벤더를 설정하지 않은 서버이다
  await page.getByRole('link', { name: 'DNS 벤더' }).click()
  await expect(page.getByText(/DNS 벤더가 설정되지 않았습니다/)).toBeVisible()
})

test('발급한 API 토큰으로 API를 부르고, 폐기하면 막힌다', async ({ page, request }) => {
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
  // viewer 토큰으로는 바꿀 수 없다
  const create = await request.post('/api/v1/records', { headers: auth, data: { name: 'x.example.com', type: 'A', ttl: 60 } })
  expect(create.status()).toBe(403)

  page.once('dialog', (d) => d.accept())
  await page.getByRole('button', { name: '폐기' }).click()
  await expect(page.getByText('발급한 토큰이 없습니다.')).toBeVisible()
  expect((await request.get('/api/v1/records', { headers: auth })).status()).toBe(401)
})

test('CSRF 토큰 없이 쿠키만으로는 상태를 바꿀 수 없다', async ({ page }) => {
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

test('비밀번호를 바꾸면 새 비밀번호로 로그인한다', async ({ page }) => {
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

test('admin이 사용자를 비활성화하면 그 사용자의 세션이 끊긴다', async ({ browser }) => {
  const viewer = await (await browser.newContext()).newPage()
  await login(viewer, 'viewer', password.viewer)

  const admin = await (await browser.newContext()).newPage()
  await login(admin, 'admin', password.admin)
  await admin.getByRole('link', { name: '사용자' }).click()
  await admin.getByRole('row', { name: /^viewer/ }).getByRole('button', { name: '비활성화' }).click()
  await expect(admin.getByRole('row', { name: /^viewer/ })).toContainText('비활성')

  // 다음 API 호출에서 401을 받고 로그인 화면으로 돌아간다
  await viewer.getByRole('link', { name: '타겟' }).click()
  await expect(viewer.getByRole('button', { name: '로그인' })).toBeVisible()
})
