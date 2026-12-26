import viteReact from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  base: './',
  resolve: {
    tsconfigPaths: true,
  },
  plugins: [viteReact()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
