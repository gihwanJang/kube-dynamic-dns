// Server for the Playwright E2E suite. Builds the web UI and the Go binary, then starts the real server in an empty temp directory.
// - Runs from web/.e2e/, so the repository root's .env file is not read. The directory is wiped on every start, so each run begins with an empty DB.
//   (It is wiped on start rather than on exit because Playwright kills the whole process group and exit handlers may not run.)
// - No DNS vendor is configured, so no requests leave the machine.
// - E2E_SKIP_BUILD=1 skips the build (uses the existing dist and binary).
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
    // Disable periodic health checks and sync so only results triggered by the tests show up
    HEALTH_CHECK_INTERVAL: '0s',
  },
})

const stop = () => child.kill('SIGTERM')
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
child.on('exit', (code) => process.exit(code ?? 0))
