import { defineConfig } from 'vite'

export default defineConfig({
  base: '/panel/',
  build: {
    outDir: '../backend/web/dist',
    emptyOutDir: true,
  },
  server: {
    host: true,
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:61337',
      '/sub': 'http://127.0.0.1:61337',
    },
  },
})
