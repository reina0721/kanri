import react from '@vitejs/plugin-react'
import path from 'path'
import { defineConfig, loadEnv } from 'vite'

function manualChunks(id: string): string | undefined {
  const normalizedId = id.replaceAll('\\', '/')

  if (
    normalizedId.includes('/node_modules/@codemirror/') ||
    normalizedId.includes('/node_modules/@lezer/') ||
    normalizedId.includes('/node_modules/@fsegurai/')
  ) {
    return 'codemirror'
  }

  if (normalizedId.includes('/node_modules/pdfjs-dist/')) {
    return 'pdfjs'
  }

  return undefined
}

export default defineConfig(({ mode }) => ({
  define: {
    __APP_VERSION__: JSON.stringify(
      process.env.APP_VERSION?.trim() || 'v0.1.0',
    ),
  },
  plugins: [react()],
  server: {
    host: 'localhost',
    port: 5173,
    strictPort: true,
    proxy: {
      '^/(?:api|healthz|readyz)(?:[/?]|$)': {
        target:
          loadEnv(mode, import.meta.dirname, 'KANRI_API_TARGET')
            .KANRI_API_TARGET || 'http://127.0.0.1:30000',
        changeOrigin: false,
        secure: false,
        ws: true,
      },
    },
  },
  optimizeDeps: {
    include: ['mermaid'],
  },
  build: {
    assetsDir: 'static',
    rollupOptions: {
      output: {
        manualChunks,
      },
    },
  },
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
}))
