'use strict';

const path = require('node:path');
const {
  readStdinJson,
  writeJson,
  resolveRepoRoot,
  toWslPath,
  toRepoRelativePosix,
  shellQuote,
  execCmd,
  runInWsl,
} = require('./common.js');

const MISSING_TOOLCHAIN_MARKER = '__KANRI_WSL_DOCCHECK_TOOLCHAIN_MISSING__';

function isGovernedAgentDoc(relPath) {
  if (!relPath) return false;
  if (relPath === 'AGENTS.md') return true;
  if (/^[^/]+\/AGENTS\.md$/.test(relPath)) return true;
  if (/^\.agents\/skills\/.+\.md$/.test(relPath)) return true;
  return false;
}

function extractTargetPath(payload) {
  const args = (payload && payload.toolCall && payload.toolCall.args) || {};
  for (const key of ['Path', 'path', 'TargetFile', 'targetFile', 'filePath', 'file_path']) {
    if (typeof args[key] === 'string' && args[key].trim()) {
      return args[key].trim();
    }
  }
  return '';
}

function extractDoccheckErrorLines(stdout, stderr) {
  const combined = `${stderr || ''}\n${stdout || ''}`
    .replace(/\r\n/g, '\n')
    .split('\n')
    .map((l) => l.trimEnd());

  // Primary: exact `file:line reason [to] [fragment]` lines emitted by doccheck/check.mjs.
  const issueLines = [];
  const seen = new Set();
  for (const raw of combined) {
    const line = raw.trim().replace(/\s+/g, ' ');
    if (!line) continue;
    if (/^[^\s:]+:\d+\s+[a-z0-9-]+(?:\s+.*)?$/i.test(line) && !/^make:/i.test(line)) {
      if (!seen.has(line)) {
        seen.add(line);
        issueLines.push(line);
      }
    }
  }
  if (issueLines.length > 0) {
    const capped = issueLines.slice(0, 30);
    if (issueLines.length > 30) capped.push(`... (+${issueLines.length - 30} more issues)`);
    return capped;
  }

  // Secondary: unexpected failure output (strip make noise and TAP pass chatter).
  const fallback = [];
  for (const raw of combined) {
    const line = raw.trim();
    if (!line) continue;
    if (line === MISSING_TOOLCHAIN_MARKER) continue;
    if (/^make:\s*(?:Entering|Leaving) directory/i.test(line)) continue;
    if (/^make:\s*\*\*\*/.test(line)) continue;
    if (/^\{"documents":\d+,/.test(line)) continue;
    if (/^(?:ok \d+|# (?:tests|suites|pass|fail|cancelled|skipped|todo|duration_ms)|✔|▶|TAP version)/i.test(line)) continue;
    fallback.push(line);
  }
  return fallback.slice(-15);
}

function runDoccheck(repoRoot) {
  if (process.platform !== 'win32') {
    return execCmd('make', ['-C', 'backend', 'doccheck'], {
      cwd: repoRoot,
      timeout: 12000,
    });
  }

  const { wslPath } = toWslPath(repoRoot);
  const qRoot = shellQuote(wslPath);
  const shScript = [
    'export PATH="$PATH:/usr/local/go/bin:$HOME/.local/bin:$HOME/go/bin"',
    `cd ${qRoot} || exit 1`,
    'if command -v make >/dev/null 2>&1 && command -v node >/dev/null 2>&1 && (command -v go >/dev/null 2>&1 || [ -n "${GO:-}" ] || ls backend/.cache/tools/go*/bin/go >/dev/null 2>&1); then',
    '  make -C backend doccheck',
    'else',
    `  printf '%s\\n' '${MISSING_TOOLCHAIN_MARKER}' >&2`,
    '  exit 127',
    'fi',
  ].join('\n');

  const wslRes = runInWsl(shScript, 12000);
  if (!wslRes.stderr.includes(MISSING_TOOLCHAIN_MARKER) && !(wslRes.error && wslRes.status === 127)) {
    return wslRes;
  }

  // Fallback when WSL distro lacks Linux make/go/node: run read-only doccheck validator directly.
  const checkScript = path.join(repoRoot, 'backend', 'tools', 'doccheck', 'check.mjs');
  return execCmd(process.execPath, [checkScript], {
    cwd: repoRoot,
    timeout: 10000,
  });
}

function main() {
  const payload = readStdinJson();

  // Skip when the write/edit tool itself failed.
  if (payload && payload.error) {
    writeJson({});
    return;
  }

  const targetPath = extractTargetPath(payload);
  if (!targetPath) {
    writeJson({});
    return;
  }

  const repoRoot = resolveRepoRoot(payload);
  const relPath = toRepoRelativePosix(repoRoot, targetPath);
  if (!isGovernedAgentDoc(relPath)) {
    writeJson({});
    return;
  }

  const res = runDoccheck(repoRoot);
  if (res.status === 0) {
    // Pass silently to save context tokens.
    writeJson({});
    return;
  }

  const errorLines = extractDoccheckErrorLines(res.stdout, res.stderr);
  const details =
    errorLines.length > 0
      ? errorLines.join('\n')
      : `doccheck exited with status ${res.status}`;

  writeJson({
    overwriteResult: `已写入 ${relPath}，但 doccheck 检测到以下问题：\n${details}`,
  });
}

main();
