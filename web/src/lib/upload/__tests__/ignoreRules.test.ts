import {
  appendPatternToRulesText,
  buildUploadIgnoreMatcher,
  CompiledIgnoreMatcher,
  DEFAULT_UPLOAD_IGNORE_CONFIG,
  detectSecretRisk,
  matchGlobSegment,
  suggestIgnorePatternsForPath,
  validateIgnoreRulesText,
} from '@/lib/upload/ignoreRules'
import { describe, expect, it } from 'vitest'

describe('Upload Ignore Rules Engine (.gitignore-compatible)', () => {
  it('supports wildcards, comments, escaped #, directory trailing /, anchored /, **, and !negation', () => {
    const matcher = new CompiledIgnoreMatcher([
      {
        layer: 'global',
        sourceLabel: 'Global',
        patternsText: [
          '# ignore logs and temp',
          '*.log',
          '\\#special.txt',
          'build/',
          '/root-only.txt',
          '**/cache/**',
          '.env.*',
          '!.env.example',
        ].join('\n'),
      },
    ])

    expect(matcher.evaluate('app.log').ignored).toBe(true)
    expect(matcher.evaluate('nested/debug.log').ignored).toBe(true)
    expect(matcher.evaluate('#special.txt').ignored).toBe(true)
    expect(matcher.evaluate('build/output.js').ignored).toBe(true)
    expect(matcher.evaluate('sub/build/output.js').ignored).toBe(true)
    // Directory-only rule must not match a file named "build"
    expect(matcher.evaluate('build', false).ignored).toBe(false)
    // Root-anchored rule
    expect(matcher.evaluate('root-only.txt').ignored).toBe(true)
    expect(matcher.evaluate('docs/root-only.txt').ignored).toBe(false)
    // Double-star glob
    expect(matcher.evaluate('a/b/cache/c/item.bin').ignored).toBe(true)
    // Negation re-includes file
    expect(matcher.evaluate('.env.local').ignored).toBe(true)
    const example = matcher.evaluate('.env.example')
    expect(example.ignored).toBe(false)
    expect(example.reason?.negated).toBe(true)
    expect(example.reason?.pattern).toBe('!.env.example')
  })

  it('evaluates 4-layer precedence stack with provenance and enforces space guardrails', () => {
    const matcher = buildUploadIgnoreMatcher({
      userConfig: {
        ...DEFAULT_UPLOAD_IGNORE_CONFIG,
        enabledPresets: ['secrets'],
        globalPatterns: '*.tmp',
        spacePatterns: {
          'sp-1': '!secret.key\n*.bak',
        },
      },
      spaceId: 'sp-1',
      spaceSharedPatterns: 'secret.key\nprivate/',
      spaceEnforced: true,
      localIgnoreFiles: [
        { baseDir: 'sub', filename: '.gitignore', content: '*.generated.ts' },
        { baseDir: 'sub', filename: '.kanriignore', content: '!keep.generated.ts' },
      ],
      labels: {
        preset: (id) => `Preset:${id}`,
        global: 'Global',
        spaceShared: 'SpaceShared',
        spacePersonal: 'SpacePersonal',
        spaceFile: '.kanriignore',
        localFile: (p) => `Local:${p}`,
      },
    })

    // Space enforced rule cannot be negated by personal space rule
    const enforced = matcher.evaluate('secret.key')
    expect(enforced.ignored).toBe(true)
    expect(enforced.enforced).toBe(true)
    expect(enforced.reason?.layer).toBe('space_shared')

    // Local .kanriignore overrides local .gitignore at same directory depth
    expect(matcher.evaluate('sub/a.generated.ts').ignored).toBe(true)
    expect(matcher.evaluate('sub/keep.generated.ts').ignored).toBe(false)
    expect(matcher.evaluate('other/a.generated.ts').ignored).toBe(false)
  })

  it('prunes ignored directories safely and respects negation exceptions', () => {
    const simple = new CompiledIgnoreMatcher([
      { layer: 'preset', sourceLabel: 'VCS', patternsText: 'node_modules/\n.git/' },
    ])
    expect(simple.canPruneDirectory('proj/node_modules')?.ignored).toBe(true)
    expect(simple.canPruneDirectory('proj/src')).toBeNull()

    const withNeg = new CompiledIgnoreMatcher([
      { layer: 'global', sourceLabel: 'Global', patternsText: 'dist/\n!dist/keep.txt' },
    ])
    expect(withNeg.canPruneDirectory('dist')).toBeNull()
  })

  it('detects secret risks, suggests idiomatic patterns, and guards against ReDoS/oversized payloads', () => {
    expect(detectSecretRisk('config/.env.production')).toBe(true)
    expect(detectSecretRisk('keys/id_ed25519')).toBe(true)
    expect(detectSecretRisk('.env.example')).toBe(false)

    const suggestions = suggestIgnorePatternsForPath('secrets/local/prod.pem')
    expect(suggestions.map((s) => s.pattern)).toEqual([
      '/secrets/local/prod.pem',
      'secrets/local/',
      '*.pem',
    ])

    expect(appendPatternToRulesText('*.log', '*.log')).toBe('*.log')
    expect(appendPatternToRulesText('*.log', 'dist/')).toBe('*.log\ndist/\n')

    // Linear-time glob check on pathological backtracking input
    const start = performance.now()
    const hit = matchGlobSegment('a*a*a*a*a*a*a*a*b', `${'a'.repeat(80)}c`)
    expect(hit).toBe(false)
    expect(performance.now() - start).toBeLessThan(100)

    expect(validateIgnoreRulesText('x'.repeat(70000)).some((i) => i.code === 'too_large')).toBe(true)
  })
})
