'use strict';

const path = require('node:path');
const {
  readStdinJson,
  writeJson,
  resolveRepoRoot,
  toWslPath,
  toRepoRelativePosix,
} = require('./common.js');

const JS_PKG_CMDS = new Set(['pnpm', 'npm', 'yarn', 'vite']);
const JS_WRAPPER_CMDS = new Set(['npx', 'pnpx', 'corepack']);
const WSL_DOCKER_WRAPPERS = new Set(['wsl', 'docker', 'podman']);
const DIR_CHANGE_CMDS = new Set(['cd', 'chdir', 'set-location', 'sl', 'push-location', 'pushd']);
const DIR_POP_CMDS = new Set(['pop-location', 'popd']);
const GO_BLOCKED_SUBCMDS = new Set(['build', 'test']);

function normalizeCmdName(token) {
  if (!token) return '';
  const cleaned = token.replace(/^['"]|['"]$/g, '');
  const base = cleaned.split(/[\\/]/).pop() || '';
  return base.replace(/\.(?:exe|cmd|bat|ps1)$/i, '').toLowerCase();
}

function splitStatements(commandLine) {
  const statements = [];
  let cur = '';
  let inSingle = false;
  let inDouble = false;
  let braceDepth = 0;

  for (let i = 0; i < commandLine.length; i++) {
    const ch = commandLine[i];
    const next = commandLine[i + 1];

    if (inSingle) {
      cur += ch;
      if (ch === "'" && next === "'") {
        cur += next;
        i++;
      } else if (ch === "'") {
        inSingle = false;
      }
      continue;
    }

    if (inDouble) {
      cur += ch;
      if ((ch === '\\' || ch === '`') && next !== undefined) {
        cur += next;
        i++;
      } else if (ch === '"') {
        inDouble = false;
      }
      continue;
    }

    if (ch === "'") { inSingle = true; cur += ch; continue; }
    if (ch === '"') { inDouble = true; cur += ch; continue; }
    if (ch === '`' && next !== undefined) { cur += ch + next; i++; continue; }

    if (ch === '{') { braceDepth++; cur += ch; continue; }
    if (ch === '}') { if (braceDepth > 0) braceDepth--; cur += ch; continue; }

    if (braceDepth === 0) {
      if (ch === ';' || ch === '\n' || ch === '\r') {
        if (cur.trim()) statements.push(cur.trim());
        cur = '';
        continue;
      }
      if ((ch === '&' && next === '&') || (ch === '|' && next === '|')) {
        if (cur.trim()) statements.push(cur.trim());
        cur = '';
        i++;
        continue;
      }
      if (ch === '|') {
        if (cur.trim()) statements.push(cur.trim());
        cur = '';
        continue;
      }
    }

    cur += ch;
  }

  if (cur.trim()) statements.push(cur.trim());
  return statements;
}

function tokenize(stmt) {
  const tokens = [];
  let cur = '';
  let inSingle = false;
  let inDouble = false;
  let braceDepth = 0;
  let hasToken = false;

  for (let i = 0; i < stmt.length; i++) {
    const ch = stmt[i];
    const next = stmt[i + 1];

    if (inSingle) {
      if (ch === "'" && next === "'") {
        cur += "'";
        i++;
      } else if (ch === "'") {
        inSingle = false;
      } else {
        cur += ch;
      }
      hasToken = true;
      continue;
    }

    if (inDouble) {
      if ((ch === '\\' || ch === '`') && next !== undefined) {
        cur += next;
        i++;
      } else if (ch === '"') {
        inDouble = false;
      } else {
        cur += ch;
      }
      hasToken = true;
      continue;
    }

    if (ch === "'") { inSingle = true; hasToken = true; continue; }
    if (ch === '"') { inDouble = true; hasToken = true; continue; }
    if (ch === '`' && next !== undefined) { cur += next; hasToken = true; i++; continue; }

    if (ch === '{') { braceDepth++; cur += ch; hasToken = true; continue; }
    if (ch === '}') { if (braceDepth > 0) braceDepth--; cur += ch; hasToken = true; continue; }

    if (braceDepth === 0 && /\s/.test(ch)) {
      if (hasToken) {
        tokens.push(cur);
        cur = '';
        hasToken = false;
      }
      continue;
    }

    cur += ch;
    hasToken = true;
  }

  if (hasToken) tokens.push(cur);
  return tokens;
}

function isPosixEnvAssignment(tok) {
  return /^[A-Za-z_][A-Za-z0-9_]*=/.test(tok);
}

function isPowerShellEnvAssignment(tokens) {
  if (tokens.length === 0) return false;
  if (/^\$env:[A-Za-z_][A-Za-z0-9_]*=/i.test(tokens[0])) return true;
  if (/^\$env:[A-Za-z_][A-Za-z0-9_]*$/i.test(tokens[0]) && tokens[1] === '=') return true;
  return false;
}

function isUnderSubdir(targetDir, repoRoot, subdirName) {
  const rel = toRepoRelativePosix(repoRoot, targetDir);
  if (rel === null) return false;
  const lower = rel.toLowerCase();
  const prefix = subdirName.toLowerCase();
  return lower === prefix || lower.startsWith(prefix + '/');
}

function extractDirFlag(args, flagNames) {
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    for (const f of flagNames) {
      if (a === f && i + 1 < args.length) return args[i + 1];
      if (a.startsWith(f + '=')) return a.slice(f.length + 1);
    }
  }
  return null;
}

function parseGoInvocation(args) {
  let cDir = null;
  let subcmd = '';
  const restArgs = [];
  let i = 0;

  while (i < args.length) {
    const a = args[i];
    if (a === '-C' && i + 1 < args.length) {
      cDir = args[i + 1];
      i += 2;
      continue;
    }
    if (a.startsWith('-C=')) {
      cDir = a.slice(3);
      i++;
      continue;
    }
    if (a === '--fast' || a === '-fast') {
      i++;
      continue;
    }
    if (a.startsWith('-')) {
      i++;
      continue;
    }
    subcmd = a.toLowerCase();
    i++;
    break;
  }

  // Standard Go CLI places `-C <dir>` immediately after the subcommand (e.g. `go test -C backend ./...`).
  while (i < args.length) {
    const a = args[i];
    if (!cDir && a === '-C' && i + 1 < args.length) {
      cDir = args[i + 1];
      i += 2;
      continue;
    }
    if (!cDir && a.startsWith('-C=')) {
      cDir = a.slice(3);
      i++;
      continue;
    }
    restArgs.push(a);
    i++;
  }

  return { cDir, subcmd, restArgs };
}

function goArgsReferenceBackend(restArgs, baseDir, repoRoot) {
  for (const a of restArgs) {
    if (!a || a.startsWith('-')) continue;
    const norm = a.replace(/\\/g, '/').replace(/\/\.\.\.$/, '');
    if (norm === 'backend' || norm === './backend' || norm.startsWith('backend/') || norm.startsWith('./backend/')) {
      const resolved = path.resolve(baseDir, norm);
      if (isUnderSubdir(resolved, repoRoot, 'backend')) return true;
    }
    if (path.isAbsolute(a) && isUnderSubdir(a, repoRoot, 'backend')) return true;
  }
  return false;
}

function formatDenyReason(cmdLabel, targetDir, repoRoot, originalStmt) {
  const rel = toRepoRelativePosix(repoRoot, targetDir);
  const displayDir = rel === null ? targetDir : (rel === '' ? '.' : rel);
  const { wslPath } = toWslPath(targetDir);
  const cleanStmt = originalStmt.trim().replace(/\s+/g, ' ');
  return [
    `已拦截在 Windows 宿主机非 desktop-win 路径直接执行 \`${cmdLabel}\`（目录: \`${displayDir}\`）。`,
    '依据 AGENTS.md，除 desktop-win 原生层外，pnpm/npm/yarn/vite 与 backend 的 go build/test 必须在 WSL Linux（或 Docker/DevContainer）中执行，以保护跨平台锁文件与工具链一致性。',
    `请改用 WSL 执行，例如：\`wsl bash -lc "cd '${wslPath}' && ${cleanStmt.replace(/"/g, '\\"')}"\`。`,
  ].join('');
}

function inspectCommandLine(commandLine, initialDir, repoRoot, depth = 0) {
  if (depth > 3) return null;
  let effectiveDir = initialDir;
  const dirStack = [];
  const statements = splitStatements(commandLine);

  for (const stmt of statements) {
    const tokens = tokenize(stmt);
    if (tokens.length === 0) continue;
    if (isPowerShellEnvAssignment(tokens)) continue;

    let idx = 0;
    while (idx < tokens.length) {
      const tok = tokens[idx];
      if (tok === '&' || tok === 'env' || isPosixEnvAssignment(tok)) {
        idx++;
        continue;
      }
      break;
    }
    if (idx >= tokens.length) continue;

    const rawCmd = tokens[idx];
    const cmdName = normalizeCmdName(rawCmd);
    const args = tokens.slice(idx + 1);

    // Exempt commands wrapped in WSL or Docker/Podman.
    if (WSL_DOCKER_WRAPPERS.has(cmdName)) {
      continue;
    }

    // Track directory switches across chained statements.
    if (DIR_CHANGE_CMDS.has(cmdName)) {
      let target = null;
      for (let i = 0; i < args.length; i++) {
        const a = args[i];
        if (/^-(?:path|literalpath)$/i.test(a) && i + 1 < args.length) {
          target = args[i + 1];
          break;
        }
        if (/^\/d$/i.test(a) || a.startsWith('-')) continue;
        target = a;
        break;
      }
      if (target) {
        if (cmdName === 'pushd' || cmdName === 'push-location') {
          dirStack.push(effectiveDir);
        }
        effectiveDir = path.resolve(effectiveDir, target);
      }
      continue;
    }

    if (DIR_POP_CMDS.has(cmdName)) {
      if (dirStack.length > 0) effectiveDir = dirStack.pop();
      continue;
    }

    // Unwrap nested shell runners like cmd /c "..." or powershell -Command "..." or Measure-Command { ... }.
    if (cmdName === 'cmd' || cmdName === 'powershell' || cmdName === 'pwsh') {
      const flagIdx = args.findIndex((a) => /^(\/c|\/k|-c|-command)$/i.test(a));
      if (flagIdx >= 0 && flagIdx + 1 < args.length) {
        const inner = args.slice(flagIdx + 1).join(' ');
        const nested = inspectCommandLine(inner, effectiveDir, repoRoot, depth + 1);
        if (nested) return nested;
      }
      continue;
    }

    if (cmdName === 'measure-command' && args.length > 0) {
      const block = args.find((a) => a.startsWith('{') && a.endsWith('}'));
      if (block) {
        const inner = block.slice(1, -1);
        const nested = inspectCommandLine(inner, effectiveDir, repoRoot, depth + 1);
        if (nested) return nested;
      }
      continue;
    }

    // 1. Direct pnpm / npm / yarn / vite (or npx/pnpx vite, corepack pnpm/yarn).
    let blockedJsCmd = null;
    if (JS_PKG_CMDS.has(cmdName)) {
      blockedJsCmd = cmdName;
    } else if (JS_WRAPPER_CMDS.has(cmdName)) {
      const firstPos = args.find((a) => a && !a.startsWith('-'));
      const subName = normalizeCmdName(firstPos || '');
      if (JS_PKG_CMDS.has(subName)) {
        blockedJsCmd = `${cmdName} ${subName}`;
      }
    }

    if (blockedJsCmd) {
      const dirFlag = extractDirFlag(args, ['--dir', '-C', '--prefix', '--cwd']);
      const targetDir = dirFlag ? path.resolve(effectiveDir, dirFlag) : effectiveDir;
      if (!isUnderSubdir(targetDir, repoRoot, 'desktop-win')) {
        return formatDenyReason(blockedJsCmd, targetDir, repoRoot, stmt);
      }
      continue;
    }

    // 2. Direct backend `go build` / `go test` on Windows host.
    if (cmdName === 'go' || cmdName === 'devgo' || cmdName === 'devgo-windows-amd64') {
      const { cDir, subcmd, restArgs } = parseGoInvocation(args);
      if (GO_BLOCKED_SUBCMDS.has(subcmd)) {
        const targetDir = cDir ? path.resolve(effectiveDir, cDir) : effectiveDir;
        if (isUnderSubdir(targetDir, repoRoot, 'desktop-win')) {
          continue;
        }
        const hitsBackend =
          isUnderSubdir(targetDir, repoRoot, 'backend') ||
          goArgsReferenceBackend(restArgs, targetDir, repoRoot);
        if (hitsBackend) {
          return formatDenyReason(`go ${subcmd}`, targetDir, repoRoot, stmt);
        }
      }
    }
  }

  return null;
}

function main() {
  const payload = readStdinJson();

  // Only guard Windows host sessions.
  if (process.platform !== 'win32') {
    writeJson({ decision: 'allow' });
    return;
  }

  const toolCall = payload.toolCall || {};
  const toolName = String(toolCall.name || '').toLowerCase();
  if (toolName && toolName !== 'run_command') {
    writeJson({ decision: 'allow' });
    return;
  }

  const args = toolCall.args || {};
  const commandLine = String(args.CommandLine ?? args.commandLine ?? args.command ?? '');
  if (!commandLine.trim()) {
    writeJson({ decision: 'allow' });
    return;
  }

  const repoRoot = resolveRepoRoot(payload);
  const initialDir =
    typeof payload.cwd === 'string' && payload.cwd.trim()
      ? path.resolve(payload.cwd.trim())
      : repoRoot;

  const denyReason = inspectCommandLine(commandLine, initialDir, repoRoot);
  if (denyReason) {
    writeJson({
      decision: 'deny',
      reason: denyReason,
    });
    return;
  }

  writeJson({ decision: 'allow' });
}

main();
