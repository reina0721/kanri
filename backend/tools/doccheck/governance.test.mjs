import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { parsers } from './dependencies.mjs';
import { validateGovernance } from './governance.mjs';

const toolDir = path.dirname(fileURLToPath(import.meta.url));
const backendDir = path.resolve(toolDir, '../..');
const { MarkdownIt, YAML } = await parsers(toolDir, backendDir);
const md = new MarkdownIt({ html: true });

function checkGov(root, relPath, rawSource, budgets = {}) {
  return validateGovernance(root, relPath, rawSource, budgets, {
    tokens: md.parse(rawSource.replaceAll('\r\n', '\n'), {}),
    parseYaml: YAML.parse,
  });
}

test('governance validates controlled locations, SKILL.md frontmatter, ADR/Plan skeletons, and budgets', t => {
  const cache = path.resolve(toolDir, '../../.cache');
  fs.mkdirSync(cache, { recursive: true });
  const root = fs.mkdtempSync(path.join(cache, 'docgov-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  fs.mkdirSync(path.join(root, 'backend/docs'), { recursive: true });

  // 1. Negative control: stray root docs/ and adhoc subdir rejected when legacy tree is absent.
  assert.deepEqual(
    checkGov(root, 'docs/stray.md', '# Stray\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );
  assert.deepEqual(
    checkGov(root, 'backend/docs/random-folder/note.md', '# Stray\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );

  assert.deepEqual(checkGov(root, 'deploy/README.md', '# Kanri Docker\n'), []);
  assert.deepEqual(
    checkGov(root, 'deploy/private.md', '# Stray\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );
  assert.deepEqual(checkGov(root, 'dev-scaffold/README.md', '# Kanri Dev Scaffold\n'), []);
  assert.deepEqual(
    checkGov(root, 'dev-scaffold/private.md', '# Stray\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );

  // 2. SKILL.md positive & negative controls (including folded multiline YAML and invalid YAML).
  const validSkill = [
    '---',
    'name: kanri-sample',
    'description: >-',
    '  Use when testing skill frontmatter validation in kanri:',
    '  supports colons, quotes, and multiline folded scalars.',
    '---',
    '',
    '# Sample',
    '',
  ].join('\n');
  assert.deepEqual(checkGov(root, '.agents/skills/kanri-sample/SKILL.md', validSkill), []);
  assert.deepEqual(
    checkGov(root, '.agents/skills/wrong-dir/SKILL.md', validSkill).map(i => i.reason),
    ['skill-name-mismatch']
  );
  assert.deepEqual(
    checkGov(root, '.agents/skills/kanri-sample/SKILL.md', '# No frontmatter\n').map(i => i.reason),
    ['invalid-skill-frontmatter']
  );
  assert.deepEqual(
    checkGov(root, '.agents/skills/kanri-sample/SKILL.md', '---\nname: [unclosed\ndescription: broken yaml syntax here\n---\n').map(i => i.reason),
    ['invalid-skill-frontmatter']
  );

  // 3. Dated Plan skeleton positive & negative controls (including quadruple-backtick nested code fences).
  const validPlan = `# Plan: Seam Split\n\nStatus: proposed\n\n## Problem\nx\n## Proposal\nx\n## Write & Seam Scopes\nx\n## Alternatives considered\nx\n## Verification\nx\n## Risks\nx\n`;
  assert.deepEqual(checkGov(root, 'backend/docs/plans/2026-12-04-seam-split.md', validPlan), []);
  const missingAltPlan = validPlan.replace('## Alternatives considered\nx\n', '');
  assert.deepEqual(
    checkGov(root, 'backend/docs/plans/2026-12-04-seam-split.md', missingAltPlan).map(i => i.reason),
    ['missing-plan-section']
  );
  const nestedFencePlanMissingProposal = [
    '# Plan: Nested Fence',
    '',
    'Status: proposed',
    '',
    '## Problem',
    '````markdown',
    '```markdown',
    '## Proposal',
    '```',
    '````',
    '## Write & Seam Scopes',
    'x',
    '## Alternatives considered',
    'x',
    '## Verification',
    'x',
    '## Risks',
    'x',
    '',
  ].join('\n');
  assert.deepEqual(
    checkGov(root, 'backend/docs/plans/2026-12-04-nested.md', nestedFencePlanMissingProposal).map(i => i.reason),
    ['missing-plan-section']
  );

  // 4. Dated ADR implemented vs spec-residue negative control (and nested fence immunity).
  const validAdr = [
    '# ADR: Event Bus',
    '',
    'Status: implemented',
    '',
    '## Problem',
    'x',
    '## Decision',
    '````markdown',
    '```markdown',
    '## Migration plan',
    '```',
    '````',
    '## Alternatives considered',
    'x',
    '## Consequences',
    'x',
    '',
  ].join('\n');
  assert.deepEqual(checkGov(root, 'backend/docs/changelog/adr/2026-12-04-event-bus.md', validAdr), []);
  const residueAdr = validAdr + '\n## Migration plan\nleftover future tense\n';
  assert.deepEqual(
    checkGov(root, 'backend/docs/changelog/adr/2026-12-04-event-bus.md', residueAdr).map(i => i.reason),
    ['implemented-adr-spec-residue']
  );

  // 5. Rejected ADR requires one-line rejection reason.
  const rejectedNoReason = `# ADR: Global Singleton\n\nStatus: rejected\n\n## Problem\nx\n## Alternatives considered\nx\n`;
  assert.deepEqual(
    checkGov(root, 'backend/docs/changelog/adr/2026-12-04-singleton.md', rejectedNoReason).map(i => i.reason),
    ['invalid-adr-status']
  );
  const rejectedWithReason = rejectedNoReason.replace('Status: rejected', 'Status: rejected — violates microkernel instance isolation');
  assert.deepEqual(checkGov(root, 'backend/docs/changelog/adr/2026-12-04-singleton.md', rejectedWithReason), []);

  // 6. Entry-doc character budget negative control.
  assert.deepEqual(
    checkGov(root, 'README.md', 'a'.repeat(101), { 'README.md': { maxChars: 100 } }).map(i => i.reason),
    ['doc-budget-exceeded']
  );

  // 7. Direct technical writing, brand case, legacy scripts, and facade structure positive & negative controls.
  fs.writeFileSync(path.join(root, 'backend/go.mod'), 'module example.test/backend\n');
  assert.deepEqual(
    checkGov(root, 'backend/docs/guides/dev-guide.md', '# 开发指南\n\n本指南面向后端日常研发，说明如何构建。\n\n## 一、后端工程师阅读导航（按认知顺序）\n\n运行 `.\\tools\\go.ps1` 启动 KANRI 服务。\n').map(i => i.reason),
    ['legacy-script-reference', 'meta-narration-opening', 'brand-case-drift', 'meta-narration-heading']
  );

  assert.deepEqual(
    checkGov(root, 'README.md', '# Kanri\n\n新一代沉浸式社区，包含反堆积守卫。\n\n## 一、简介\n\n| A | B |\n|---|---|\n| x | — |\n').map(i => i.reason),
    [
      'meta-narration-heading',
      'facade-structure-incomplete',
      'ai-jargon-pollution',
      'facade-structure-incomplete',
      'facade-structure-incomplete',
    ]
  );

  const cleanRootReadme = [
    '# Kanri',
    '',
    '支持自适应流媒体、弹幕互动与实时房间的视频社区系统。',
    '',
    '## 功能',
    '',
    '| 模块 | 说明 |',
    '|---|---|',
    '| 视频 | 自适应转码与弹幕 |',
    '',
    '## 架构',
    '',
    '```mermaid',
    'flowchart LR',
    '  A["Web"] --> B["Server"]',
    '```',
    '',
    '## 快速开始',
    '',
    '```sh',
    'cd backend && make run',
    '```',
    '',
  ].join('\n');
  assert.deepEqual(checkGov(root, 'README.md', cleanRootReadme), []);
});
