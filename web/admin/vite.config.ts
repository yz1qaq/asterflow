import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath, URL } from 'node:url'

const backend = process.env.ASTERFLOW_DEV_API || 'http://127.0.0.1:18765'
export default defineConfig({
  base: '/',
  plugins: [react()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: backend, changeOrigin: true },
      '/stream': { target: backend, changeOrigin: true },
      '/learn': { target: backend, changeOrigin: true },
    },
  },
  // Keep React and its CommonJS initialization dependencies in their natural chunks.
  build: { outDir: 'dist', sourcemap: false },
})
