import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'

const scriptDir = path.dirname(fileURLToPath(import.meta.url))
const appDir = path.resolve(scriptDir, '..')

await build({
  root: appDir,
  configFile: false,
  logLevel: 'info',
  ssr: {
    noExternal: true,
    target: 'node',
  },
  build: {
    ssr: path.join(appDir, 'server', 'index.ts'),
    outDir: path.join(appDir, '.output', 'server'),
    emptyOutDir: true,
    target: 'node22',
    minify: false,
    sourcemap: false,
    rolldownOptions: {
      output: {
        format: 'es',
        entryFileNames: 'index.mjs',
      },
    },
  },
})

console.log('[build-server] Bundled standalone Hono BFF server into .output/server/index.mjs')
