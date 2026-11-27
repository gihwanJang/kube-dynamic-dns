// Playwright E2E용 서버. 웹 UI와 Go 바이너리를 빌드한 뒤, 빈 임시 디렉터리에서 실제 서버를 띄운다.
// - web/.e2e/에서 실행하므로 저장소 루트의 .env 파일을 읽지 않는다. 시작할 때마다 지우므로 매번 빈 DB로 시작한다.
//   (Playwright가 프로세스 그룹을 한꺼번에 끝내 종료 처리기가 돌지 않을 수 있어, 끝날 때가 아니라 시작할 때 지운다.)
// - Cloudflare를 설정하지 않으므로 외부로 나가는 요청이 없다.
// - E2E_SKIP_BUILD=1이면 빌드를 건너뛴다 (이미 빌드한 dist와 바이너리를 쓴다).
import { execFileSync, spawn } from 'node:child_process'
import { mkdirSync, rmSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const web = resolve(dirname(fileURLToPath(import.meta.url)), '../..')
const repo = resolve(web, '..')
const bin = join(repo, 'bin', 'kube-dynamic-dns-e2e')

if (!process.env.E2E_SKIP_BUILD) {
  execFileSync('npm', ['run', 'build'], { cwd: web, stdio: 'inherit' })
  execFileSync('go', ['build', '-o', bin, './cmd/server'], { cwd: repo, stdio: 'inherit' })
}

const dir = join(web, '.e2e')
rmSync(dir, { recursive: true, force: true })
mkdirSync(dir)
const child = spawn(bin, [], {
  cwd: dir,
  stdio: 'inherit',
  env: {
    PATH: process.env.PATH,
    HOME: process.env.HOME,
    APP_ENV: 'test',
    GIN_MODE: 'release',
    PORT: process.env.E2E_PORT ?? '58090',
    DATA_DIR: dir,
    ADMIN_USERNAME: 'admin',
    ADMIN_PASSWORD: 'e2e-admin-password',
    // 주기 헬스체크·동기화를 멈춰 테스트가 직접 실행한 결과만 보이게 한다
    HEALTH_CHECK_INTERVAL: '0s',
  },
})

const stop = () => child.kill('SIGTERM')
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
child.on('exit', (code) => process.exit(code ?? 0))
