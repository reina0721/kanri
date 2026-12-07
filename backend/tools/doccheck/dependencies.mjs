import fs from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { execSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';

// Keep the parser and its exact locked dependencies out of Go source checkouts.
export async function parsers(toolDir, backend) {
  const cache = path.join(backend, '.cache', 'tools', 'doccheck');
  const lock = fs.readFileSync(path.join(toolDir, 'package-lock.json'));
  const version = createHash('sha256').update(lock).digest('hex');
  const installed = path.join(cache, version);
  fs.mkdirSync(cache, {recursive: true});
  if (!fs.existsSync(installed)) {
    const stage = fs.mkdtempSync(path.join(cache, 'install-'));
    try {
      for (const name of ['package.json', 'package-lock.json']) fs.copyFileSync(path.join(toolDir, name), path.join(stage, name));
      fs.writeFileSync(path.join(stage, 'npmrc'), '');
      execSync('npm ci --ignore-scripts --no-audit --no-fund', {
        cwd: stage, stdio: ['ignore', 'inherit', 'inherit'],
        env: {...process.env, NODE_USE_SYSTEM_CA: '1', npm_config_userconfig: path.join(stage, 'npmrc'),
          npm_config_cache: path.join(backend, '.cache', 'npm')}
      });
      try { fs.renameSync(stage, installed); }
      catch (err) { if (!fs.existsSync(installed)) throw err; }
    } finally { fs.rmSync(stage, {recursive: true, force: true}); }
  }
  const resolve = createRequire(path.join(installed, 'package.json'));
  const MarkdownIt = resolve('markdown-it');
  const {default: Slugger} = await import(pathToFileURL(resolve.resolve('github-slugger')).href);
  const YAML = await import(pathToFileURL(resolve.resolve('yaml')).href);
  return {MarkdownIt, Slugger, YAML};
}
