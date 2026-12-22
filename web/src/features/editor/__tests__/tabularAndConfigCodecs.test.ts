import {
  parseStructuredConfig,
  serializeStructuredConfig,
} from '@/features/editor/config/configCodec'
import {
  parseIgnoreDocument,
  serializeIgnoreDocument,
} from '@/features/editor/ignore/ignoreRulesCodec'
import {
  parseClipboardGrid,
  parseTabularDocument,
  serializeTabularDocument,
} from '@/features/editor/tabular/tabularCodec'
import { describe, expect, it } from 'vitest'

describe('CSV/TSV, structured config, and ignore rules lossless codecs', () => {
  it('round-trips CSV with RFC-4180 quoting, BOM, and CRLF', () => {
    const raw = '\uFEFFName,Role,Note\r\nAlice,"Lead, Ops","Line 1"\r\nBob,Engineer,Ready\r\n'
    const doc = parseTabularDocument(raw, 'team.csv')
    expect(doc.hasBom).toBe(true)
    expect(doc.eol).toBe('\r\n')
    expect(doc.delimiter).toBe(',')
    expect(doc.headers).toEqual(['Name', 'Role', 'Note'])
    expect(doc.rows[0]).toEqual(['Alice', 'Lead, Ops', 'Line 1'])

    doc.rows[1]![2] = 'Updated, "quoted"'
    const out = serializeTabularDocument(doc)
    expect(out.startsWith('\uFEFF')).toBe(true)
    expect(out).toContain('\r\n')
    expect(out).toContain('"Updated, ""quoted"""')
  })

  it('parses multi-cell Excel TSV clipboard paste cleanly', () => {
    const grid = parseClipboardGrid('A1\tB1\r\nA2\tB2\r\n')
    expect(grid).toEqual([
      ['A1', 'B1'],
      ['A2', 'B2'],
    ])
  })

  it('preserves YAML comments and anchors when updating values', () => {
    const raw = [
      '# Main service configuration',
      'service:',
      '  port: 8080 # HTTP port',
      '  debug: false',
      'defaults: &def',
      '  retries: 3',
      'worker: *def',
      '',
    ].join('\n')

    const parsed = parseStructuredConfig('yaml', raw)
    expect(parsed.ok).toBe(true)
    const service = parsed.nodes.find((n) => n.key === 'service')!
    const port = service.children!.find((c) => c.key === 'port')!
    port.value = 9090

    const out = serializeStructuredConfig('yaml', raw, parsed.nodes)
    expect(out).toContain('# Main service configuration')
    expect(out).toContain('port: 9090')
    expect(out).toContain('# HTTP port')
    expect(out).toContain('*def')
  })

  it('preserves JSON indentation and handles invalid JSON non-destructively', () => {
    const raw = '{\n    "name": "kanri",\n    "port": 3000\n}\n'
    const parsed = parseStructuredConfig('json', raw)
    expect(parsed.ok).toBe(true)
    parsed.nodes[1]!.value = 4000
    const out = serializeStructuredConfig('json', raw, parsed.nodes)
    expect(out).toBe('{\n    "name": "kanri",\n    "port": 4000\n}\n')

    const broken = parseStructuredConfig('json', '{ "broken": ')
    expect(broken.ok).toBe(false)
    expect(broken.error).toBeTruthy()
  })

  it('preserves ENV comments, export prefix, quoting, and flags duplicate keys & secrets', () => {
    const raw = [
      '# Database settings',
      'export DB_HOST=localhost',
      'API_SECRET="s3cr3t value" # keep secret',
      'DB_HOST=override',
      '',
    ].join('\n')

    const parsed = parseStructuredConfig('env', raw)
    expect(parsed.ok).toBe(true)
    expect(parsed.warnings.length).toBe(1)
    const secretNode = parsed.nodes.find((n) => n.key === 'API_SECRET')!
    expect(secretNode.isSecret).toBe(true)
    secretNode.value = 'new secret'

    const out = serializeStructuredConfig('env', raw, parsed.nodes)
    expect(out).toContain('# Database settings')
    expect(out).toContain('export DB_HOST=localhost')
    expect(out).toContain('API_SECRET="new secret" # keep secret')
  })

  it('preserves INI and TOML sections and comments on targeted edits', () => {
    const iniRaw = '# App config\n[server]\nhost = 127.0.0.1\nport = 8080\n'
    const iniParsed = parseStructuredConfig('ini', iniRaw)
    iniParsed.nodes[0]!.children![1]!.value = '9000'
    const iniOut = serializeStructuredConfig('ini', iniRaw, iniParsed.nodes)
    expect(iniOut).toContain('# App config')
    expect(iniOut).toContain('[server]')
    expect(iniOut).toContain('port = 9000')

    const tomlRaw = '# Service\n[http]\nport = 8080 # default\nenabled = true\n'
    const tomlParsed = parseStructuredConfig('toml', tomlRaw)
    tomlParsed.nodes[0]!.children![0]!.value = 9090
    const tomlOut = serializeStructuredConfig('toml', tomlRaw, tomlParsed.nodes)
    expect(tomlOut).toContain('# Service')
    expect(tomlOut).toContain('port = 9090 # default')
    expect(tomlOut).toContain('enabled = true')
  })

  it('round-trips ignore rules preserving untouched lines verbatim', () => {
    const raw = '# Build artifacts\ndist/\n*.log\n!.env.example\n'
    const parsed = parseIgnoreDocument(raw)
    expect(serializeIgnoreDocument(parsed)).toBe(raw)

    parsed.entries[2]!.negated = true
    parsed.entries[2]!.dirty = true
    expect(serializeIgnoreDocument(parsed)).toBe('# Build artifacts\ndist/\n!*.log\n!.env.example\n')
  })
})
