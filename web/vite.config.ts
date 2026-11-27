import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// 개발 서버(npm run dev)는 API 요청을 Go 서버(.env.dev의 PORT=58080)로 넘긴다.
const backend = process.env.KDD_BACKEND ?? 'http://localhost:58080'

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': backend,
      '/healthz': backend,
      '/openapi.yaml': backend,
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
