'use strict';

const fs = require('node:fs');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

function readStdinJson() {
  try {
    const raw = fs.readFileSync(0, 'utf8').replace(/^\uFEFF/, '').trim();
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
}

function writeJson(obj) {
  process.stdout.write(JSON.stringify(obj) + '\n');
}

function findGitRoot(startDir) {
  if (!startDir || typeof startDir !== 'string') return null;
  let cur;
  try {
    cur = path.resolve(startDir);
    if (!fs.existsSync(cur)) return null;
    if (!fs.statSync(cur).isDirectory()) cur = path.dirname(cur);
  } catch {
    return null;
  }
  while (true) {
    if (fs.existsSync(path.join(cur, '.git'))) return cur;
    const parent = path.dirname(cur);
    if (parent === cur) return null;
    cur = parent;
  }
}

function resolveRepoRoot(payload) {
  const candidates = [];
  if (payload && typeof payload.cwd === 'string' && payload.cwd.trim()) {
    candidates.push(payload.cwd.trim());
  }
  if (payload && Array.isArray(payload.workspacePaths)) {
    for (const p of payload.workspacePaths) {
      if (typeof p === 'string' && p.trim()) candidates.push(p.trim());
    }
  }
  candidates.push(path.resolve(__dirname, '../..'));

  for (const cand of candidates) {
    const root = findGitRoot(cand);
    if (root) return root;
  }
  return path.resolve(__dirname, '../..');
}

function toWslPath(hostPath) {
  const raw = String(hostPath || '').trim();
  const uncMatch = /^\\\\wsl(?:\$|\.localhost)\\[^\\]+(?:\\(.*))?$/i.exec(raw);
  if (uncMatch) {
    const rest = (uncMatch[1] || '').replace(/\\/g, '/').replace(/^\/+/, '');
    return { wslPath: '/' + rest, isDrvFs: false };
  }
  const driveMatch = /^([a-zA-Z]):(?:[\\/](.*))?$/.exec(raw);
  if (driveMatch) {
    const drive = driveMatch[1].toLowerCase();
    const rest = (driveMatch[2] || '').replace(/\\/g, '/').replace(/^\/+/, '');
    return { wslPath: rest ? `/mnt/${drive}/${rest}` : `/mnt/${drive}`, isDrvFs: true };
  }
  const normalized = raw.replace(/\\/g, '/');
  return {
    wslPath: normalized,
    isDrvFs: /^\/mnt\/[a-z](?:\/|$)/.test(normalized),
  };
}

function fromWslPathIfWindows(p) {
  if (process.platform !== 'win32') return p;
  const m = /^\/mnt\/([a-zA-Z])(?:\/(.*))?$/.exec(String(p || '').trim());
  if (!m) return p;
  const drive = m[1].toUpperCase();
  const rest = (m[2] || '').replace(/\//g, '\\');
  return rest ? `${drive}:\\${rest}` : `${drive}:\\`;
}

function toRepoRelativePosix(repoRoot, targetPath) {
  if (!targetPath || typeof targetPath !== 'string') return null;
  const adapted = fromWslPathIfWindows(targetPath.trim());
  if (!adapted) return null;

  const absRoot = path.resolve(repoRoot);
  const absTarget = path.isAbsolute(adapted)
    ? path.resolve(adapted)
    : path.resolve(absRoot, adapted);

  const rootPosix = absRoot.replace(/\\/g, '/').replace(/\/+$/, '');
  const targetPosix = absTarget.replace(/\\/g, '/');

  if (process.platform === 'win32') {
    const rootLower = rootPosix.toLowerCase();
    const targetLower = targetPosix.toLowerCase();
    if (targetLower === rootLower) return '';
    if (!targetLower.startsWith(rootLower + '/')) return null;
    return targetPosix.slice(rootPosix.length + 1);
  }

  if (targetPosix === rootPosix) return '';
  if (!targetPosix.startsWith(rootPosix + '/')) return null;
  return targetPosix.slice(rootPosix.length + 1);
}

function shellQuote(str) {
  return "'" + String(str).replace(/'/g, "'\\''") + "'";
}

function execCmd(cmd, args, opts = {}) {
  const res = spawnSync(cmd, args, {
    encoding: 'utf8',
    windowsHide: true,
    maxBuffer: 4 * 1024 * 1024,
    ...opts,
  });
  return {
    status: typeof res.status === 'number' ? res.status : (res.error ? 127 : 1),
    stdout: typeof res.stdout === 'string' ? res.stdout : '',
    stderr: typeof res.stderr === 'string' ? res.stderr : '',
    error: res.error || null,
    timedOut: Boolean(res.error && res.error.code === 'ETIMEDOUT'),
  };
}

function runInWsl(shScript, timeoutMs) {
  if (process.platform === 'win32') {
    return execCmd('wsl.exe', ['-e', 'sh', '-c', shScript], { timeout: timeoutMs });
  }
  return execCmd('sh', ['-c', shScript], { timeout: timeoutMs });
}

module.exports = {
  readStdinJson,
  writeJson,
  resolveRepoRoot,
  toWslPath,
  fromWslPathIfWindows,
  toRepoRelativePosix,
  shellQuote,
  execCmd,
  runInWsl,
};
