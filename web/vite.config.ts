import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The dev server (npm run dev) proxies API requests to the Go server (PORT=58080 from .env.dev).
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
