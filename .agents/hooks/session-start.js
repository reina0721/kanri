'use strict';

const fs = require('node:fs');
const path = require('node:path');
const {
  readStdinJson,
  writeJson,
  resolveRepoRoot,
  toWslPath,
  fromWslPathIfWindows,
  shellQuote,
  execCmd,
  runInWsl,
} = require('./common.js');

const MARKER_GIT_STATUS = '__KANRI_GIT_STATUS__';
const MARKER_GIT_COMMON = '__KANRI_GIT_COMMON__';
const MARKER_TASKCOORD = '__KANRI_TASKCOORD__';
const MARKER_TASKCOORD_RC = '__KANRI_TASKCOORD_RC__=';

function parseSections(raw) {
  const lines = raw.replace(/\r\n/g, '\n').split('\n');
  let mode = '';
  const gitStatus = [];
  const gitCommon = [];
  const taskcoordOut = [];
  let taskcoordRc = 127;

  for (const line of lines) {
    if (line === MARKER_GIT_STATUS) { mode = 'status'; continue; }
    if (line === MARKER_GIT_COMMON) { mode = 'common'; continue; }
    if (line === MARKER_TASKCOORD) { mode = 'taskcoord'; continue; }
    if (line.startsWith(MARKER_TASKCOORD_RC)) {
      const parsed = Number.parseInt(line.slice(MARKER_TASKCOORD_RC.length).trim(), 10);
      if (!Number.isNaN(parsed)) taskcoordRc = parsed;
      mode = '';
      continue;
    }
    if (mode === 'status') gitStatus.push(line);
    else if (mode === 'common') gitCommon.push(line);
    else if (mode === 'taskcoord') taskcoordOut.push(line);
  }

  return {
    gitStatusText: gitStatus.join('\n').trim(),
    gitCommonDir: gitCommon.join('\n').trim(),
    taskcoordText: taskcoordOut.join('\n').trim(),
    taskcoordRc,
  };
}

function readBoardFallback(repoRoot, gitCommonDirRaw) {
  let commonDir = (gitCommonDirRaw || '').trim();
  if (!commonDir) {
    const res = execCmd('git', ['--no-optional-locks', 'rev-parse', '--git-common-dir'], {
      cwd: repoRoot,
      timeout: 1500,
    });
    if (res.status === 0) commonDir = res.stdout.trim();
  }
  if (!commonDir) return [];
  const adapted = fromWslPathIfWindows(commonDir);
  const absCommon = path.isAbsolute(adapted) ? adapted : path.resolve(repoRoot, adapted);
  const boardPath = path.join(absCommon, 'agent-tasks', 'board.json');
  try {
    if (!fs.existsSync(boardPath)) return [];
    const parsed = JSON.parse(fs.readFileSync(boardPath, 'utf8'));
    return Array.isArray(parsed.tasks) ? parsed.tasks : [];
  } catch {
    return [];
  }
}

function parseGitStatusSummary(statusText) {
  const lines = statusText.replace(/\r\n/g, '\n').split('\n').filter(Boolean);
  let branch = 'unknown';
  let changed = 0;
  let untracked = 0;

  for (const line of lines) {
    if (line.startsWith('## ')) {
      branch = line.slice(3).trim();
    } else if (line.startsWith('?? ')) {
      untracked++;
    } else {
      changed++;
    }
  }

  let worktreeState = 'clean';
  if (changed > 0 && untracked > 0) {
    worktreeState = `${changed} changed, ${untracked} untracked`;
  } else if (changed > 0) {
    worktreeState = `${changed} changed`;
  } else if (untracked > 0) {
    worktreeState = `${untracked} untracked`;
  }
  return { branch, worktreeState };
}

function formatTaskLine(t) {
  const id = t.id || 'unknown';
  const status = t.status || 'unknown';
  const mode = t.mode || 'unknown';
  const parts = [`- ${id} [${status}/${mode}]`];
  if (t.branch) parts.push(`branch=${t.branch}`);
  if (Array.isArray(t.writeScopes) && t.writeScopes.length > 0) {
    parts.push(`write=${t.writeScopes.join(',')}`);
  }
  if (Array.isArray(t.frozenScopes) && t.frozenScopes.length > 0) {
    parts.push(`frozen=${t.frozenScopes.join(',')}`);
  }
  if (Array.isArray(t.dependsOn) && t.dependsOn.length > 0) {
    parts.push(`depends=${t.dependsOn.join(',')}`);
  }
  return parts.join(' ');
}

function main() {
  const payload = readStdinJson();
  const repoRoot = resolveRepoRoot(payload);
  const { wslPath, isDrvFs } = toWslPath(repoRoot);
  const qRoot = shellQuote(wslPath);

  // On Windows NTFS mounted into WSL2 (/mnt/<drive>/), Linux git status over 9P takes ~13s;
  // invoking git.exe inside WSL preserves identical output in ~0.15s with --no-optional-locks.
  const shScript = [
    `cd ${qRoot} || exit 1`,
    `printf '%s\\n' '${MARKER_GIT_STATUS}'`,
    isDrvFs
      ? 'if command -v git.exe >/dev/null 2>&1; then git.exe --no-optional-locks status --short --branch 2>/dev/null || true; else git --no-optional-locks status --short --branch 2>/dev/null || true; fi'
      : 'git --no-optional-locks status --short --branch 2>/dev/null || true',
    `printf '%s\\n' '${MARKER_GIT_COMMON}'`,
    isDrvFs
      ? 'if command -v git.exe >/dev/null 2>&1; then git.exe rev-parse --git-common-dir 2>/dev/null || true; else git rev-parse --git-common-dir 2>/dev/null || true; fi'
      : 'git rev-parse --git-common-dir 2>/dev/null || true',
    `printf '%s\\n' '${MARKER_TASKCOORD}'`,
    'export PATH="$PATH:/usr/local/go/bin:$HOME/.local/bin:$HOME/go/bin"',
    'rc=127',
    'if [ -x ./backend/tools/go ]; then',
    '  if command -v timeout >/dev/null 2>&1; then',
    '    (cd backend && timeout 2 ./tools/go --fast run ./tools/taskcoord list 2>/dev/null)',
    '    rc=$?',
    '  else',
    '    (cd backend && ./tools/go --fast run ./tools/taskcoord list 2>/dev/null)',
    '    rc=$?',
    '  fi',
    'fi',
    `printf '\\n%s%d\\n' '${MARKER_TASKCOORD_RC}' "$rc"`,
  ].join('\n');

  const wslRes = runInWsl(shScript, 2600);
  let gitStatusText = '';
  let gitCommonDir = '';
  let tasks = null;

  if (wslRes.status === 0 && wslRes.stdout) {
    const sections = parseSections(wslRes.stdout);
    gitStatusText = sections.gitStatusText;
    gitCommonDir = sections.gitCommonDir;
    if (sections.taskcoordRc === 0 && sections.taskcoordText) {
      try {
        const parsed = JSON.parse(sections.taskcoordText);
        if (parsed && Array.isArray(parsed.tasks)) {
          tasks = parsed.tasks;
        } else if (parsed && parsed.tasks === null) {
          tasks = [];
        }
      } catch {
        // Fall through to direct board.json read.
      }
    }
  }

  if (!gitStatusText) {
    const localGit = execCmd('git', ['--no-optional-locks', 'status', '--short', '--branch'], {
      cwd: repoRoot,
      timeout: 1500,
    });
    if (localGit.status === 0) gitStatusText = localGit.stdout.trim();
  }

  if (tasks === null) {
    tasks = readBoardFallback(repoRoot, gitCommonDir);
  }

  const { branch, worktreeState } = parseGitStatusSummary(gitStatusText);
  const activeTasks = tasks.filter((t) => t && t.status !== 'completed');

  let message;
  if (activeTasks.length === 0) {
    message = `[Kanri] branch=${branch} (${worktreeState}) | taskcoord: no active concurrent tasks`;
  } else {
    const header = `[Kanri] branch=${branch} (${worktreeState}) | taskcoord: ${activeTasks.length} active (follow kanri-task-triage)`;
    const rows = activeTasks.slice(0, 8).map(formatTaskLine);
    if (activeTasks.length > 8) rows.push(`- ... (+${activeTasks.length - 8} more)`);
    message = [header, ...rows].join('\n');
  }

  writeJson({
    injectSteps: [
      {
        systemMessage: {
          systemMessage: message,
        },
      },
    ],
  });
}

main();
