import fs from 'node:fs';
import path from 'node:path';

const colocatedDocRe = /^(?:README\.md|AGENTS\.md|(?:frontend|web|console|deploy|desktop-win|cli|dev-scaffold)\/README\.md|(?:frontend|web|console|desktop-win|cli)\/AGENTS\.md|console\/(?:domains|platform|ui|sdk)\/[a-z0-9-]+\/README\.md|(?:frontend|web)\/(?:packages\/(?:[a-z0-9-]+|domains\/[a-z0-9-]+)|apps\/[a-z0-9-]+)\/README\.md|backend\/README\.md|backend\/(?:cmd|extensions)\/README\.md|backend\/extensions\/(?:(?:system|platform|integrations)\/[a-z0-9-]+|domains\/[a-z0-9-]+\/[a-z0-9-]+)\/README\.md|backend\/(?:tools|tests)\/(?:[^/]+\/)*README\.md)$/;
const domainLeafReadmeRe = /^backend\/extensions\/domains\/[a-z0-9-]+\/[a-z0-9-]+\/README\.md$/;
const workspaceDocRe = /^(?:backend|frontend|web|console|desktop-win)\/docs\/(?:README\.md|(?:architecture|specs|guides|plans|changelog)\/[a-z0-9][a-z0-9-]*\.md|changelog\/(?:adr|upgrades|postmortem)\/[a-z0-9][a-z0-9-]*\.md)$/;
const projectPlanRe = /^project_plans?\/(?:README\.md|[a-z0-9][a-z0-9-]*\/(?:README\.md|[a-z0-9][a-z0-9-]*\.md))$/;
const agentSkillAssetRe = /^\.agents\/skills\/([a-z0-9]+(?:-[a-z0-9]+)*)\/(?:SKILL\.md|(?:references|templates)\/[a-z0-9][a-z0-9-]*\.md)$/;
const agentDefRe = /^\.agents\/agents\/([a-z0-9]+(?:-[a-z0-9]+)*)(?:\.md|\/agent\.md)$/;
const isAllowedAgentAsset = relPath => agentSkillAssetRe.test(relPath) || agentDefRe.test(relPath);

const entryFacadeRe = /^(?:README\.md|(?:backend|frontend|web|console|desktop-win|cli|dev-scaffold)\/README\.md)$/;
const datedPlanRe = /^backend\/docs\/plans\/\d{4}-\d{2}-\d{2}-[a-z0-9-]+\.md$/;
const datedAdrRe = /^backend\/docs\/changelog\/adr\/\d{4}-\d{2}-\d{2}-[a-z0-9-]+\.md$/;
const upgradeDocRe = /^backend\/docs\/changelog\/upgrades\/[a-z0-9][a-z0-9-]*\.md$/;
const postmortemDocRe = /^backend\/docs\/changelog\/postmortem\/[a-z0-9][a-z0-9-]*\.md$/;
const featureInventoryRe = /^backend\/docs\/plans\/(?:backend|web|console|desktop-win)-features-(?:implemented|unimplemented)\.md$/;

const legacyScriptRefRe = /\b(?:go\.ps1|run\.ps1|go\.cmd|Taskfile\.ya?ml|powershell(?:\.exe)?)\b/i;
const metaHeadingRe = /(?:阅读导航|按认知顺序|What\s*&\s*Why|\bSOP\b|三步规程|执行纪律|铁律|硬门槛|外简内熟|外简内深|全景|速览|守卫矩阵|活代码参照|\d+\s*分钟.*启动)/i;
const numberedEntryHeadingRe = /^[一二三四五六七八九十]+、/;
const metaOpeningRe = /(?:本(?:指南|手册|文档|规范|页)(?:面向|旨在|是新|按时间顺序记录|汇总)|初次接手(?:后端)?|为彻底杜绝|为杜绝[“"])/;
const facadePollutionRe = /(?:反堆积|连坐|防白升维|四环守卫|假守卫|手搓|新一代|沉浸式|全方位赋能|赋能)/;

export function loadBudgets(toolDir) {
  const budgetFile = path.join(toolDir, 'budgets.json');
  if (!fs.existsSync(budgetFile)) return {};
  return JSON.parse(fs.readFileSync(budgetFile, 'utf8'));
}

export function isIgnoredAgentRuntimePath(relPath) {
  if (relPath.startsWith('.agents/worktrees/') || relPath.startsWith('.agents/scratch/')) {
    return true;
  }
  if (/(?:^|\/)(?:MEMO|tmp)\.md$/.test(relPath)) {
    return true;
  }
  return false;
}

function parseFrontmatter(text, parseYaml) {
  if (typeof parseYaml !== 'function') {
    throw new Error('validateGovernance requires options.parseYaml for SKILL.md frontmatter');
  }
  const match = /^---\n([\s\S]*?)\n---(?:\n|$)/.exec(text);
  if (!match) return null;
  let parsed;
  try {
    parsed = parseYaml(match[1]);
  } catch {
    return null;
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
  return parsed;
}

function extractHeadingsFromTokens(tokens) {
  if (!Array.isArray(tokens)) {
    throw new Error('validateGovernance requires options.tokens from markdown-it');
  }
  const all = [];
  const h2 = [];
  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i];
    if (token.type === 'heading_open' && token.level === 0) {
      const inline = tokens[i + 1];
      const title = inline && inline.type === 'inline' ? inline.content.trim() : '';
      const line = token.map ? token.map[0] + 1 : 1;
      all.push({ tag: token.tag, title, line });
      if (token.tag === 'h2') h2.push(title);
    }
  }
  return { all, h2 };
}

function inlineProseWithoutCode(inlineToken) {
  if (!inlineToken || !Array.isArray(inlineToken.children)) return '';
  return inlineToken.children
    .map(c => (c.type === 'text' ? c.content : c.type === 'softbreak' || c.type === 'hardbreak' ? ' ' : ''))
    .join('');
}

export function validateGovernance(root, relPath, rawSource, budgets = {}, options = {}) {
  const issues = [];
  if (isIgnoredAgentRuntimePath(relPath)) return issues;

  const text = rawSource.replaceAll('\r\n', '\n');
  const enforceModernPlacement =
    fs.existsSync(path.join(root, 'backend/docs')) &&
    !fs.existsSync(path.join(root, 'docs/architecture-upgrade'));

  // 1. Controlled Markdown location check.
  if (relPath.startsWith('.agents/') && !isAllowedAgentAsset(relPath)) {
    issues.push({ from: relPath, line: 1, reason: 'ungoverned-doc-location' });
    return issues;
  }
  if (enforceModernPlacement) {
    const validPlacement =
      colocatedDocRe.test(relPath) ||
      workspaceDocRe.test(relPath) ||
      projectPlanRe.test(relPath) ||
      isAllowedAgentAsset(relPath);
    if (!validPlacement) {
      issues.push({ from: relPath, line: 1, reason: 'ungoverned-doc-location' });
      return issues;
    }
  }

  // 2. Entry-document character budget check.
  const budget = budgets[relPath];
  if (budget && typeof budget.maxChars === 'number' && [...text].length > budget.maxChars) {
    issues.push({
      from: relPath,
      line: 1,
      reason: 'doc-budget-exceeded',
      fragment: `${[...text].length}>${budget.maxChars}`,
    });
    return issues;
  }

  // 3. SKILL.md frontmatter, directory-name parity & legacy script check.
  const skillMatch = /^\.agents\/skills\/([a-z0-9]+(?:-[a-z0-9]+)*)\/SKILL\.md$/.exec(relPath);
  if (skillMatch) {
    const dirName = skillMatch[1];
    const fm = parseFrontmatter(text, options.parseYaml);
    const name = fm && typeof fm.name === 'string' ? fm.name.trim() : '';
    const desc = fm && typeof fm.description === 'string' ? fm.description.trim() : '';
    const validDisableSlash =
      !fm || !Object.hasOwn(fm, 'disable-slash-command') || typeof fm['disable-slash-command'] === 'boolean';
    if (!name || desc.length < 20 || !validDisableSlash) {
      issues.push({ from: relPath, line: 1, reason: 'invalid-skill-frontmatter' });
    } else if (name !== dirName) {
      issues.push({ from: relPath, line: 2, reason: 'skill-name-mismatch', fragment: name });
    }
    const lines = text.split('\n');
    for (let i = 0; i < lines.length; i++) {
      const m = legacyScriptRefRe.exec(lines[i]);
      if (m) {
        issues.push({ from: relPath, line: i + 1, reason: 'legacy-script-reference', fragment: m[0] });
      }
    }
    return issues;
  }

  // 3b. Custom subagent frontmatter (.agents/agents/<name>.md or <name>/agent.md).
  const agentMatch = agentDefRe.exec(relPath);
  if (agentMatch) {
    const expectedName = agentMatch[1];
    const fm = parseFrontmatter(text, options.parseYaml);
    const name = fm && typeof fm.name === 'string' ? fm.name.trim() : '';
    const desc = fm && typeof fm.description === 'string' ? fm.description.trim() : '';
    const isStringArray = v => Array.isArray(v) && v.every(item => typeof item === 'string' && item.trim().length > 0);
    const boolKeys = ['subagent', 'mainAgent', 'excludeDefaultComponents'];
    const listKeys = ['tools', 'skills', 'plugins', 'rules', 'agents', 'hooks'];
    const strKeys = ['model', 'commandExecutionPolicy'];
    const validOptionalFields =
      !!fm &&
      boolKeys.every(k => !Object.hasOwn(fm, k) || typeof fm[k] === 'boolean') &&
      listKeys.every(k => !Object.hasOwn(fm, k) || isStringArray(fm[k])) &&
      strKeys.every(k => !Object.hasOwn(fm, k) || (typeof fm[k] === 'string' && fm[k].trim().length > 0));
    if (!name || desc.length < 20 || !validOptionalFields) {
      issues.push({ from: relPath, line: 1, reason: 'invalid-agent-frontmatter' });
    } else if (name !== expectedName) {
      issues.push({ from: relPath, line: 2, reason: 'agent-name-mismatch', fragment: name });
    }
    const lines = text.split('\n');
    for (let i = 0; i < lines.length; i++) {
      const m = legacyScriptRefRe.exec(lines[i]);
      if (m) {
        issues.push({ from: relPath, line: i + 1, reason: 'legacy-script-reference', fragment: m[0] });
      }
    }
    return issues;
  }

  const { all: allHeadings, h2: headings } = extractHeadingsFromTokens(options.tokens);
  const topLines = text.split('\n').slice(0, 8);

  // 4. Dated sharded proposal check (backend/docs/plans/YYYY-MM-DD-*.md).
  if (datedPlanRe.test(relPath)) {
    const statusLine = topLines.find(l => l.startsWith('Status: '));
    if (!statusLine || (statusLine !== 'Status: proposed' && statusLine !== 'Status: active')) {
      issues.push({ from: relPath, line: 3, reason: 'invalid-plan-status' });
    }
    for (const req of ['Problem', 'Proposal', 'Write & Seam Scopes', 'Alternatives considered', 'Verification', 'Risks']) {
      if (!headings.includes(req)) {
        issues.push({ from: relPath, line: 1, reason: 'missing-plan-section', fragment: req });
      }
    }
  }

  // 5. Dated ADR check (backend/docs/changelog/adr/YYYY-MM-DD-*.md).
  if (datedAdrRe.test(relPath)) {
    const statusLine = topLines.find(l => l.startsWith('Status: '));
    const isImplemented = statusLine === 'Status: implemented';
    const isRejected = statusLine && /^Status: rejected — \S+/.test(statusLine);
    if (!isImplemented && !isRejected) {
      issues.push({ from: relPath, line: 3, reason: 'invalid-adr-status' });
    }
    for (const common of ['Problem', 'Alternatives considered']) {
      if (!headings.includes(common)) {
        issues.push({ from: relPath, line: 1, reason: 'missing-adr-section', fragment: common });
      }
    }
    if (isImplemented) {
      for (const req of ['Decision', 'Consequences']) {
        if (!headings.includes(req)) {
          issues.push({ from: relPath, line: 1, reason: 'missing-adr-section', fragment: req });
        }
      }
      for (const forbidden of ['Proposal', 'Plan', 'Migration plan', 'Acceptance criteria']) {
        if (headings.includes(forbidden)) {
          issues.push({ from: relPath, line: 1, reason: 'implemented-adr-spec-residue', fragment: forbidden });
        }
      }
    }
  }

  // 6. Upgrade guide check (backend/docs/changelog/upgrades/*.md).
  if (upgradeDocRe.test(relPath)) {
    for (const req of ['变更', '迁移', '回切与双向兼容']) {
      if (!headings.includes(req)) {
        issues.push({ from: relPath, line: 1, reason: 'missing-upgrade-section', fragment: req });
      }
    }
    const wordTokens = text.trim().split(/\s+/).filter(Boolean).length;
    if (wordTokens > 500 || [...text].length > 2500) {
      issues.push({ from: relPath, line: 1, reason: 'doc-budget-exceeded' });
    }
  }

  // 7. Systemic postmortem check (backend/docs/changelog/postmortem/*.md).
  if (postmortemDocRe.test(relPath)) {
    for (const req of ['执行摘要', '根因与逃逸路径', '永久防护措施']) {
      if (!headings.includes(req)) {
        issues.push({ from: relPath, line: 1, reason: 'missing-postmortem-section', fragment: req });
      }
    }
  }

  // 7b. HTTP/stream domain extension leaf usage manual skeleton check.
  if (domainLeafReadmeRe.test(relPath)) {
    const manifestPath = path.join(root, path.dirname(relPath), 'extension.json');
    let hasExternalRoutes = false;
    let hasHTTPRoutes = false;
    if (fs.existsSync(manifestPath)) {
      try {
        const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
        for (const u of manifest.units || []) {
          for (const c of u.contributes || []) {
            if (c.slot === 'transport.http.routes' && Array.isArray(c.ids) && c.ids.length > 0) {
              hasExternalRoutes = true;
              hasHTTPRoutes = true;
            }
            if (c.slot === 'transport.stream.routes' && Array.isArray(c.ids) && c.ids.length > 0) {
              hasExternalRoutes = true;
            }
          }
        }
      } catch {
        issues.push({ from: relPath, line: 1, reason: 'invalid-leaf-manifest' });
      }
    }
    if (hasExternalRoutes) {
      for (const req of ['接口与鉴权', '能力详解与调用示例', '错误示范与排障']) {
        if (!headings.includes(req)) {
          issues.push({ from: relPath, line: 1, reason: 'missing-api-doc-section', fragment: req });
        }
      }
      if (hasHTTPRoutes && !/\((?:\.\/)?openapi\.yaml(?:#[^)]+)?\)/.test(text)) {
        issues.push({ from: relPath, line: 1, reason: 'missing-openapi-link', fragment: 'openapi.yaml' });
      }
    }
  }

  // 8. Legacy script references across governed docs and templates (excluding historical retirement ledger).
  if (relPath !== 'backend/docs/changelog/legacy-retirement-ledger.md') {
    const lines = text.split('\n');
    for (let i = 0; i < lines.length; i++) {
      const m = legacyScriptRefRe.exec(lines[i]);
      if (m) {
        issues.push({ from: relPath, line: i + 1, reason: 'legacy-script-reference', fragment: m[0] });
      }
    }
  }

  // 9. Human-facing documentation prose, heading & facade craft checks (skip .agents/* and workspace AGENTS.md).
  const isAgentInternal =
    relPath === 'AGENTS.md' ||
    /^(?:web|console|desktop-win|cli)\/AGENTS\.md$/.test(relPath) ||
    relPath.startsWith('.agents/');
  const isHistoricalOrPlanningDoc =
    relPath.startsWith('backend/docs/changelog/') ||
    datedPlanRe.test(relPath) ||
    projectPlanRe.test(relPath);
  if (!isAgentInternal) {
    // 9a. Brand casing consistency (Kanri vs stray all-caps KANRI in prose outside code spans).
    for (const tok of options.tokens) {
      if (tok.type !== 'inline') continue;
      const prose = inlineProseWithoutCode(tok);
      if (/\bKANRI\b/.test(prose)) {
        issues.push({
          from: relPath,
          line: tok.map ? tok.map[0] + 1 : 1,
          reason: 'brand-case-drift',
          fragment: 'KANRI',
        });
      }
      if (!isHistoricalOrPlanningDoc) {
        const metaMatch = metaOpeningRe.exec(prose);
        if (metaMatch) {
          issues.push({
            from: relPath,
            line: tok.map ? tok.map[0] + 1 : 1,
            reason: 'meta-narration-opening',
            fragment: metaMatch[0],
          });
        }
      }
    }

    // 9b. Direct noun headings (no meta-commentary, stage directions, or bureaucratic slogans).
    if (!featureInventoryRe.test(relPath) && !isHistoricalOrPlanningDoc) {
      for (const h of allHeadings) {
        const metaH = metaHeadingRe.exec(h.title);
        if (metaH) {
          issues.push({
            from: relPath,
            line: h.line,
            reason: 'meta-narration-heading',
            fragment: metaH[0],
          });
        }
        if (entryFacadeRe.test(relPath) && h.tag === 'h2' && numberedEntryHeadingRe.test(h.title)) {
          issues.push({
            from: relPath,
            line: h.line,
            reason: 'meta-narration-heading',
            fragment: h.title,
          });
        }
      }
    }

    // 9c. Entry README facade structure & anti-jargon-pollution checks.
    if (enforceModernPlacement && entryFacadeRe.test(relPath)) {
      const lines = text.split('\n');
      for (let i = 0; i < lines.length; i++) {
        if (/\|\s*[—–]\s*\|/.test(lines[i])) {
          issues.push({
            from: relPath,
            line: i + 1,
            reason: 'facade-structure-incomplete',
            fragment: 'empty-table-cell',
          });
        }
      }
      for (const tok of options.tokens) {
        if (tok.type !== 'inline') continue;
        const prose = inlineProseWithoutCode(tok);
        const bad = facadePollutionRe.exec(prose);
        if (bad) {
          issues.push({
            from: relPath,
            line: tok.map ? tok.map[0] + 1 : 1,
            reason: 'ai-jargon-pollution',
            fragment: bad[0],
          });
        }
      }
      const isFullCheckout = fs.existsSync(path.join(root, 'backend/go.mod'));
      if (isFullCheckout && relPath === 'README.md' && allHeadings.length > 0) {
        const fences = options.tokens.filter(t => t.type === 'fence').map(t => t.info.trim().split(/\s+/)[0]);
        if (!fences.includes('mermaid')) {
          issues.push({ from: relPath, line: 1, reason: 'facade-structure-incomplete', fragment: 'mermaid' });
        }
        if (!fences.includes('sh') && !fences.includes('bash')) {
          issues.push({ from: relPath, line: 1, reason: 'facade-structure-incomplete', fragment: 'quickstart-sh' });
        }
      }
    }
  }

  return issues;
}
