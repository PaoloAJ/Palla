/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

const api = 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: { '^/(\\?.*)?$': api, '/api': api, '/auth': api, '/img': api, '/dl': api, '/g/': api, '/privacy': api },
  },
  build: {
    manifest: true,
    rolldownOptions: {
      input: { app: 'index.html', gallery: 'src/client/main.ts', landing: 'src/landing/main.ts' },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test-setup.ts'],
  },
})
