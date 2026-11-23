import { defineConfig } from 'vite'

export default defineConfig({
  build: {
    outDir: '../backend/web/dist',
    emptyOutDir: true,
  },
  server: {
    host: true,
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/sub': 'http://127.0.0.1:8080',
    },
  },
})
