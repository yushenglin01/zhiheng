import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'
export default defineConfig({
  plugins: [vue()],
  server: {
    host: '127.0.0.1',
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8714',
        changeOrigin: true,
        headers: { Origin: 'http://127.0.0.1:8714' },
      },
    },
  },
  build: {
    license: { fileName: '.vite/license.json' },
    outDir: '../internal/ui/assets',
    emptyOutDir: true,
    sourcemap: false,
    target: 'es2022',
  },
  test: { environment: 'jsdom', include: ['tests/unit/**/*.test.ts'] },
})
