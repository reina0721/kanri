import assert from 'node:assert/strict';
import {execFileSync, spawnSync} from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import {test} from 'node:test';
import {fileURLToPath} from 'node:url';

const tool = path.dirname(fileURLToPath(import.meta.url));

function initRepo(dir) {
  execFileSync('git', ['init', '--quiet', dir]);
  execFileSync('git', ['-c', 'user.name=Fixture', '-c', 'user.email=fixture@localhost', '-c', 'commit.gpgsign=false', 'commit', '--allow-empty', '--quiet', '-m', 'baseline'], {cwd: dir});
}

function runCheck(fixture, expectedExit) {
  const result = spawnSync(process.execPath, [path.join(tool, 'check.mjs'), '--root', fixture], {encoding: 'utf8'});
  assert.equal(result.status, expectedExit, result.stderr);
  return JSON.parse(fs.readFileSync(path.join(fixture, 'backend/.cache/architecture-evidence/ci/documentation-links.json'), 'utf8')).issues;
}

test('governed docs validate exact targets, repeated heading slugs and source line ranges', t => {
  const cache = path.resolve(tool, '../../.cache');
  fs.mkdirSync(cache, {recursive: true});
  const fixture = fs.mkdtempSync(path.join(cache, 'doccheck-test-'));
  t.after(() => fs.rmSync(fixture, {recursive: true, force: true}));
  initRepo(fixture);

  const guide = path.join(fixture, 'backend/docs/guides/setup-guide.md');
  const code = path.join(fixture, 'backend/main.go');
  fs.mkdirSync(path.dirname(guide), {recursive: true});
  fs.writeFileSync(guide, '# 同名\n\n## 同名\n');
  fs.writeFileSync(code, 'package main\n\nfunc main() {}\n');

  const source = path.join(fixture, 'README.md');
  fs.writeFileSync(source, '[段落](backend/docs/guides/setup-guide.md#同名-1) [源码](backend/main.go#L1-L3)\n');
  assert.deepEqual(runCheck(fixture, 0), []);

  fs.writeFileSync(source, [
    '[片段](backend/docs/guides/setup-guide.md#错)',
    '[大小写](backend/docs/guides/Setup-Guide.md)',
    '[目录](backend/docs/guides/setup-guide.md/child)',
    '[越界](../outside.md)',
    '[行号](backend/main.go#L5)'
  ].join('\n\n'));
  assert.deepEqual(
    runCheck(fixture, 1).map(issue => issue.reason),
    ['missing-markdown-anchor', 'path-case-mismatch', 'missing-target', 'outside-repository', 'invalid-source-line']
  );
});

test('documentation location guard rejects root docs/ and ungoverned subdirectories', t => {
  const cache = path.resolve(tool, '../../.cache');
  fs.mkdirSync(cache, {recursive: true});
  const fixture = fs.mkdtempSync(path.join(cache, 'doccheck-layout-'));
  t.after(() => fs.rmSync(fixture, {recursive: true, force: true}));
  initRepo(fixture);

  for (const allowed of [
    'README.md',
    'backend/README.md',
    'backend/cmd/README.md',
    'backend/extensions/README.md',
    'backend/tools/localrelease/README.md',
    'backend/tests/arch/testdata/sample/README.md',
    'backend/docs/README.md',
    'backend/docs/architecture/overview.md',
    'backend/docs/specs/http-and-auth.md',
    'backend/docs/guides/development-and-testing.md',
    'backend/docs/plans/active-modernization.md',
    'backend/docs/changelog/architecture-evolution.md',
  ]) {
    const target = path.join(fixture, allowed);
    fs.mkdirSync(path.dirname(target), {recursive: true});
    fs.writeFileSync(target, '# Title\n');
  }
  assert.deepEqual(runCheck(fixture, 0), []);

  for (const forbidden of [
    'docs/legacy-dump.md',
    'backend/docs/stray-root.md',
    'backend/docs/adhoc-campaign/notes.md',
    'backend/docs/architecture/BadCase.md',
  ]) {
    const target = path.join(fixture, forbidden);
    fs.mkdirSync(path.dirname(target), {recursive: true});
    fs.writeFileSync(target, '# Forbidden\n');
  }
  const issues = runCheck(fixture, 1);
  assert.deepEqual(
    issues.map(i => [i.from, i.reason]),
    [
      ['backend/docs/adhoc-campaign/notes.md', 'ungoverned-doc-location'],
      ['backend/docs/architecture/BadCase.md', 'ungoverned-doc-location'],
      ['backend/docs/stray-root.md', 'ungoverned-doc-location'],
      ['docs/legacy-dump.md', 'ungoverned-doc-location'],
    ]
  );
});

test('same-repository permalinks verify the revision, object kind, exact case and line range', t => {
  const cache = path.resolve(tool, '../../.cache');
  fs.mkdirSync(cache, {recursive: true});
  const dir = fs.mkdtempSync(path.join(cache, 'doccheck-permalink-'));
  t.after(() => fs.rmSync(dir, {recursive: true, force: true}));
  const git = (...gitArgs) => execFileSync('git', gitArgs, {cwd: dir, encoding: 'utf8'}).trim();
  git('init', '--quiet');
  fs.mkdirSync(path.join(dir, 'src'));
  fs.writeFileSync(path.join(dir, 'src/original.go'), 'package original\n\nconst marker = 1\n');
  git('add', 'src');
  git('-c', 'user.name=Fixture', '-c', 'user.email=reader@localhost', '-c', 'commit.gpgsign=false', 'commit', '-qm', 'source');
  const ref = git('rev-parse', 'HEAD');
  fs.rmSync(path.join(dir, 'src'), {recursive: true});

  const base = 'https://github.com/reina0721/kanri/';
  const cases = [
    ['blob/' + ref + '/src/original.go#L1-L3', null],
    ['tree/' + ref + '/src', null],
    ['blob/' + ref + '/src/original.go#L4', 'invalid-source-line'],
    ['blob/' + ref + '/src/Original.go', 'path-case-mismatch'],
    ['tree/' + ref + '/src/original.go', 'archive-object-kind'],
    ['blob/' + ref + '/src/missing.go', 'missing-target'],
    ['blob/' + 'f'.repeat(40) + '/src/original.go', 'missing-archive-revision'],
  ];
  fs.writeFileSync(path.join(dir, 'README.md'), cases.map(([link]) => '[source](' + base + link + ')').join('\n\n'));
  assert.deepEqual(runCheck(dir, 1).map(x => x.reason), cases.map(x => x[1]).filter(Boolean));
});
