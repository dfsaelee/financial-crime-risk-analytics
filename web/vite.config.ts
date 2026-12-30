import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  server: {
    // The Go API sends no CORS headers, so the browser must see one origin.
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
        rewrite: (path) => path.replace(/^\/api/, ''),
        // Vite answers an empty 502 when the API is down. Dropping the connection
        // instead makes fetch fail, so the UI shows its "cannot reach" message.
        configure: (proxy) => proxy.on('error', (_err, _req, res) => res.destroy()),
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: './vitest.setup.ts',
    restoreMocks: true,
  },
})
