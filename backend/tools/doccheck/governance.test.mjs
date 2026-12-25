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

test('governance validates controlled locations, SKILL.md frontmatter, ADR/Plan skeletons, leaf manuals, workspace docs, project_plan, and budgets', t => {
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
  const hiddenSkill = validSkill.replace('\n---\n', '\ndisable-slash-command: true\n---\n');
  assert.deepEqual(checkGov(root, '.agents/skills/kanri-sample/SKILL.md', hiddenSkill), []);
  const badHiddenSkill = validSkill.replace('\n---\n', '\ndisable-slash-command: "yes"\n---\n');
  assert.deepEqual(
    checkGov(root, '.agents/skills/kanri-sample/SKILL.md', badHiddenSkill).map(i => i.reason),
    ['invalid-skill-frontmatter']
  );

  // 2b. Custom subagent (.agents/agents/<name>.md) positive & negative controls.
  const validAgent = [
    '---',
    'name: spi-arch-auditor',
    'description: >-',
    '  Read-only backend architecture auditor for Kanri multi-file reviews.',
    'tools:',
    '  - read_file',
    '  - run_command',
    '  - send_message',
    'subagent: true',
    'mainAgent: false',
    'model: inherit',
    'commandExecutionPolicy: sandbox',
    '---',
    '',
    '# Auditor',
    '',
  ].join('\n');
  assert.deepEqual(checkGov(root, '.agents/agents/spi-arch-auditor.md', validAgent), []);
  assert.deepEqual(checkGov(root, '.agents/agents/spi-arch-auditor/agent.md', validAgent), []);
  assert.deepEqual(
    checkGov(root, '.agents/agents/wrong-name.md', validAgent).map(i => i.reason),
    ['agent-name-mismatch']
  );
  assert.deepEqual(
    checkGov(root, '.agents/agents/spi-arch-auditor.md', validAgent.replace('subagent: true', 'subagent: "yes"')).map(i => i.reason),
    ['invalid-agent-frontmatter']
  );
  assert.deepEqual(
    checkGov(root, '.agents/agents/spi-arch-auditor.md', validAgent.replace('tools:\n  - read_file\n  - run_command\n  - send_message', 'tools: read_file')).map(i => i.reason),
    ['invalid-agent-frontmatter']
  );
  assert.deepEqual(
    checkGov(root, '.agents/agents/nested/deep/stray.md', validAgent).map(i => i.reason),
    ['ungoverned-doc-location']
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
    checkGov(root, 'README.md', '# Kanri\n\n新一代沉浸式知识库，包含反堆积守卫。\n\n## 一、简介\n\n| A | B |\n|---|---|\n| x | — |\n').map(i => i.reason),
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
    '支持细粒度权限、原子空间修订与异构多存储拓扑的知识与文档仓库。',
    '',
    '## 功能',
    '',
    '| 模块 | 说明 |',
    '|---|---|',
    '| 空间 | 原子版本修订与内容寻址去重 |',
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

  // 8. Colocated HTTP domain leaf README positive & negative controls.
  const leafDir = path.join(root, 'backend/extensions/domains/access/acl');
  fs.mkdirSync(leafDir, { recursive: true });
  fs.writeFileSync(
    path.join(leafDir, 'extension.json'),
    JSON.stringify({
      format: 2,
      id: 'domains.acl',
      units: [
        {
          id: 'domains.acl.http',
          contributes: [{ slot: 'transport.http.routes', major: 1, ids: ['GET /api/v1/acl/presets'] }],
        },
      ],
    })
  );
  assert.deepEqual(
    checkGov(root, 'backend/extensions/domains/access/acl/NOTES.md', '# Notes\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );
  const validLeafReadme = [
    '# 访问控制（`domains.acl`）',
    '',
    '[OpenAPI 契约](openapi.yaml)',
    '',
    '管理空间、文件夹与单文件细粒度权限。',
    '',
    '## 接口与鉴权',
    '',
    '| 方法与路径 | 鉴权 |',
    '|---|---|',
    '| `GET /api/v1/acl/presets` | `RequireSession` |',
    '',
    '## 能力详解与调用示例',
    '',
    '查询预设权限集。',
    '',
    '## 错误示范与排障',
    '',
    '校验空间级继承屏障。',
    '',
  ].join('\n');
  assert.deepEqual(checkGov(root, 'backend/extensions/domains/access/acl/README.md', validLeafReadme), []);
  const brokenLeafReadme = [
    '# 访问控制',
    '',
    '## 接口与鉴权',
    '',
    'x',
    '',
    '## 能力详解与调用示例',
    '',
    'x',
    '',
  ].join('\n');
  assert.deepEqual(
    checkGov(root, 'backend/extensions/domains/access/acl/README.md', brokenLeafReadme).map(i => i.reason),
    ['missing-api-doc-section', 'missing-openapi-link']
  );

  // 9. Root & workspace AGENTS.md auto-activation (no .agents/templates/AGENTS.md), workspace docs, project_plan multi-doc epics, and MEMO/tmp scratch exemption.
  assert.deepEqual(checkGov(root, 'AGENTS.md', '# AGENTS.md\n\n## 一、全局契约\n', { 'AGENTS.md': { maxChars: 8000 } }), []);
  assert.deepEqual(
    checkGov(root, 'AGENTS.md', 'a'.repeat(101), { 'AGENTS.md': { maxChars: 100 } }).map(i => i.reason),
    ['doc-budget-exceeded']
  );
  assert.deepEqual(
    checkGov(root, '.agents/templates/AGENTS.md', '# Legacy Template\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );
  assert.deepEqual(checkGov(root, 'web/AGENTS.md', '# web/AGENTS.md\n\n## 一、内部约定\n'), []);
  assert.deepEqual(checkGov(root, 'console/AGENTS.md', '# console/AGENTS.md\n\n## 一、内部约定\n'), []);
  assert.deepEqual(checkGov(root, 'desktop-win/AGENTS.md', '# desktop-win/AGENTS.md\n\n## 一、内部约定\n'), []);
  assert.deepEqual(checkGov(root, 'web/docs/architecture/interaction-details-and-invariants.md', '# 交互细节\n\n## 令牌\n\nx\n'), []);
  assert.deepEqual(checkGov(root, 'console/docs/architecture/overview.md', '# 控制台架构\n\n## 分层\n\nx\n'), []);
  assert.deepEqual(checkGov(root, 'project_plan/2026-12-24-overhaul/README.md', '# Kanri 重构总纲\n\n## 波次\n\nx\n'), []);
  assert.deepEqual(checkGov(root, 'project_plan/2026-12-24-overhaul/01-audit.md', '# Kanri 现状审计\n\n## 证据\n\nx\n'), []);
  assert.deepEqual(checkGov(root, 'project_plans/2026-12-24-feishu/README.md', '# Kanri 飞书对齐计划\n\n## 目标\n\nx\n'), []);
  assert.deepEqual(
    checkGov(root, 'project_plan/2026-12-24-overhaul/deep/nested/stray.md', '# Stray\n').map(i => i.reason),
    ['ungoverned-doc-location']
  );
  assert.deepEqual(checkGov(root, 'deploy/tmp.md', '# 个人部署草稿\n'), []);
  assert.deepEqual(checkGov(root, 'web/MEMO.md', '# 个人备忘\n'), []);
});
