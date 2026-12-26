import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = path.dirname(fileURLToPath(import.meta.url))
const frontendDir = path.resolve(scriptDir, '../..')
const repoRoot = path.resolve(frontendDir, '..')
const desktopDistDir = path.join(frontendDir, 'apps', 'desktop-win', 'dist')
const embedTargetDir = path.join(repoRoot, 'desktop-win', 'internal', 'webui', 'dist')

execFileSync('pnpm', ['--filter', '@kanri/desktop-win', 'build'], {
  cwd: frontendDir,
  stdio: 'inherit',
  shell: process.platform === 'win32',
})

fs.rmSync(embedTargetDir, { recursive: true, force: true })
fs.mkdirSync(path.dirname(embedTargetDir), { recursive: true })
fs.cpSync(desktopDistDir, embedTargetDir, { recursive: true })
console.log(`Copied desktop-win static SPA bundle to ${path.relative(repoRoot, embedTargetDir)}`)
