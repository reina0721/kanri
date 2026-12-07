import fs from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { parsers } from './dependencies.mjs';
import { openEvidence } from './archive.mjs';
import { isIgnoredAgentRuntimePath, loadBudgets, validateGovernance } from './governance.mjs';

const toolDir = path.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const fixture = args.length === 2 && args[0] === '--root';
if (args.length && !fixture) throw new Error('Unexpected doccheck argument');

const root = fs.realpathSync(fixture ? args[1] : path.resolve(toolDir, '../../..'));
const evidence = path.join(root, 'backend/.cache/architecture-evidence/ci');
const git = (cwd, gitArgs) => execFileSync('git', gitArgs, { cwd, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 }).trimEnd();

const { MarkdownIt, Slugger: GithubSlugger, YAML } = await parsers(toolDir, path.resolve(toolDir, '../..'));
const md = new MarkdownIt({ html: true });
const documents = new Map();
const posix = value => value.split(path.sep).join('/');
const display = filename => posix(path.relative(root, filename));

const textOf = tokens => tokens.map(token => {
  if (token.children) return textOf(token.children);
  if (token.type === 'text' || token.type === 'code_inline') return token.content;
  if (token.type === 'softbreak' || token.type === 'hardbreak') return ' ';
  return '';
}).join('');

function parseMarkdown(source) {
  const tokens = md.parse(source, {});
  const slugger = new GithubSlugger();
  const ids = new Set();
  const links = [];
  function addHtml(fragment, line) {
    for (const tag of fragment.matchAll(/<(?:a|img)\b[^>]*>/gi)) {
      for (const a of tag[0].matchAll(/\b(href|src|name|id)\s*=\s*(?:"([^"]+)"|'([^']+)'|([^\s>]+))/gi)) {
        const value = a[2] ?? a[3] ?? a[4];
        if (/^(name|id)$/i.test(a[1])) ids.add(value);
        else links.push({ target: value, line });
      }
    }
  }
  function visit(list, line) {
    for (const t of list) {
      if (t.type === 'link_open' || t.type === 'image') {
        const target = t.attrGet(t.type === 'image' ? 'src' : 'href');
        if (target) links.push({ target, line });
      }
      if (t.type === 'html_block' || t.type === 'html_inline') addHtml(t.content, line);
      if (t.children) visit(t.children, line);
    }
  }
  let blockLine = 1;
  for (let i = 0; i < tokens.length; i++) {
    const t = tokens[i];
    if (t.map) blockLine = t.map[0] + 1;
    if (t.type === 'heading_open') ids.add(slugger.slug(textOf(tokens[i + 1].children || [])));
    visit([t], blockLine);
  }
  return { source, tokens, ids, links };
}

function readMarkdown(filename, snapshot) {
  const key = snapshot ? snapshot.revision + ':' + filename : filename;
  if (!documents.has(key)) {
    const source = snapshot ? snapshot.read(display(filename)) : fs.readFileSync(filename, 'utf8');
    documents.set(key, parseMarkdown(source));
  }
  return documents.get(key);
}

const names = git(root, ['ls-files', '-z', '--cached', '--others', '--exclude-standard', '--', '*.md'])
  .split('\0')
  .filter(Boolean)
  .filter(p => !isIgnoredAgentRuntimePath(posix(p)));
if (fs.existsSync(path.join(root, 'AGENTS.md'))) names.push('AGENTS.md');
const files = [...new Set(names)].sort().map(p => path.join(root, p)).filter(p => fs.existsSync(p));
const docBudgets = loadBudgets(toolDir);
const treeHash = createHash('sha256');
const issues = [];
const localCheckoutTargets = [];
const totals = { local: 0, withFragment: 0, checkoutOnly: 0, external: 0, markdownHeadings: 0 };
const rows = [];
const directoryEntries = new Map();

function fileStatus(filename) {
  let parent = root;
  for (const part of path.relative(root, filename).split(path.sep).filter(Boolean)) {
    if (!directoryEntries.has(parent)) {
      if (!fs.statSync(parent).isDirectory()) return 'missing-target';
      directoryEntries.set(parent, fs.readdirSync(parent));
    }
    const entries = directoryEntries.get(parent);
    if (!entries.includes(part)) {
      return entries.some(n => n.toLowerCase() === part.toLowerCase()) ? 'path-case-mismatch' : 'missing-target';
    }
    parent = path.join(parent, part);
    if (fs.lstatSync(parent).isSymbolicLink()) {
      if (!fs.existsSync(parent)) return 'missing-target';
      const relative = path.relative(root, fs.realpathSync(parent));
      if (relative === '..' || relative.startsWith('..' + path.sep) || path.isAbsolute(relative)) return 'outside-repository';
    }
  }
  return null;
}

// Same-repository permalinks verify exact Git objects offline, even when their
// historical paths have been retired from the working tree.
const permalink = /^https:\/\/github\.com\/reina0721\/kanri\/(blob|tree)\/([a-f0-9]{40})(?:\/([^?#]*))?(?:#(.*))?$/;
const snapshots = new Map();

function fragmentIssue(checked, fragment, snapshot) {
  if (!fragment) return null;
  const name = display(checked);
  const directory = snapshot ? snapshot.directory(name) : fs.statSync(checked).isDirectory();
  const markdown = directory ? path.join(checked, 'README.md') : checked;
  if (/\.md$/i.test(markdown) && (snapshot ? snapshot.file(display(markdown)) : fs.existsSync(markdown))) {
    return readMarkdown(markdown, snapshot).ids.has(fragment) ? null : 'missing-markdown-anchor';
  }
  const lines = /^L([1-9]\d*)(?:-L([1-9]\d*))?$/.exec(fragment);
  if (!lines || directory) return 'unverified-non-markdown-anchor';
  const source = snapshot ? snapshot.read(name) : fs.readFileSync(checked, 'utf8');
  const count = source.replace(/\r?\n$/, '').split(/\r?\n/).length;
  const start = Number(lines[1]), end = Number(lines[2] ?? lines[1]);
  return start > end || end > count ? 'invalid-source-line' : null;
}

function permalinkIssue(match) {
  const [, kind, revision, rawPath = '', rawFragment = ''] = match;
  let name, fragment;
  try {
    name = decodeURIComponent(rawPath);
    fragment = decodeURIComponent(rawFragment);
  } catch { return 'invalid-percent-encoding'; }
  if (name && name.split('/').some(part => !part || part === '.' || part === '..' || part.includes('\\'))) return 'invalid-archive-path';
  if (!snapshots.has(revision)) {
    try { snapshots.set(revision, openEvidence(root, revision)); }
    catch { snapshots.set(revision, null); }
  }
  const tree = snapshots.get(revision);
  if (!tree) return 'missing-archive-revision';
  const missing = tree.status(name);
  if (missing) return missing;
  if (kind === 'tree' ? !tree.directory(name) : !tree.file(name)) return 'archive-object-kind';
  return fragmentIssue(path.join(root, name), fragment, tree);
}

for (const file of files) {
  const { source, tokens, links, ids } = readMarkdown(file);
  const from = display(file);
  treeHash.update(from).update('\0').update(source.replaceAll('\r\n', '\n')).update('\0');
  issues.push(...validateGovernance(root, from, source, docBudgets, { tokens, parseYaml: YAML.parse }));

  const row = { source: from, local: 0, withFragment: 0, checkoutOnly: 0, external: 0, markdownHeadings: ids.size };
  for (const { target, line } of links) {
    const archive = permalink.exec(target);
    if (archive) {
      row.local++;
      if (archive[4]) row.withFragment++;
      const reason = permalinkIssue(archive);
      if (reason) issues.push({ from, line, to: target, reason });
      continue;
    }
    if (/^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(target)) { row.external++; continue; }
    row.local++;
    const hashAt = target.indexOf('#');
    const queryAt = target.indexOf('?');
    const cut = [hashAt, queryAt, target.length].filter(v => v >= 0).reduce((a, b) => Math.min(a, b));
    let local, fragment;
    try {
      local = decodeURIComponent(target.slice(0, cut));
      fragment = hashAt === -1 ? '' : decodeURIComponent(target.slice(hashAt + 1));
    } catch { issues.push({ from, line, reason: 'invalid-percent-encoding' }); continue; }
    if (fragment) row.withFragment++;
    const filename = local === '' ? file : local.startsWith('/') ? path.resolve(root, '.' + local) : path.resolve(path.dirname(file), local);
    const to = display(filename);
    if (to === '..' || to.startsWith('../') || path.isAbsolute(to)) { issues.push({ from, line, reason: 'outside-repository' }); continue; }
    if (to === 'AGENTS.md') {
      row.checkoutOnly++;
      localCheckoutTargets.push({ from, line, to });
      if (!fs.existsSync(filename) && !fragment) continue;
    }
    const missing = fileStatus(filename);
    if (missing) { issues.push({ from, line, to, fragment, reason: missing }); continue; }
    const reason = fragmentIssue(filename, fragment, null);
    if (reason) issues.push({ from, line, to, fragment, reason });
  }
  rows.push(row);
  for (const k of Object.keys(totals)) totals[k] += row[k];
}

fs.mkdirSync(evidence, { recursive: true });
const report = {
  schema: 2,
  gitHead: execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim(),
  scope: 'Git-tracked and non-ignored repository Markdown under governed backend/docs partitions, .agents skills/templates, and colocated READMEs, plus optional local AGENTS.md.',
  parser: 'markdown-it, github-slugger, and yaml from the checked-in lockfile; exact path component case, governance checks, and offline Git object permalinks.',
  scopeHash: 'SHA-256 over each sorted UTF-8 relative POSIX path, NUL, UTF-8 text normalized to LF, NUL.',
  scopeSha256: treeHash.digest('hex'),
  documentCount: rows.length,
  totals,
  issues,
  localCheckoutTargets,
  rows
};
fs.writeFileSync(path.join(evidence, 'documentation-links.json'), JSON.stringify(report, null, 2) + '\n');
process.stdout.write(JSON.stringify({ documents: rows.length, ...totals, issues: issues.length, sha256: report.scopeSha256 }) + '\n');
if (issues.length) {
  for (const issue of issues) console.error(`${issue.from}:${issue.line} ${issue.reason} ${issue.to ?? ''} ${issue.fragment ?? ''}`);
  process.exitCode = 1;
}
