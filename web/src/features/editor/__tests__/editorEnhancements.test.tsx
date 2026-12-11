import {
  getLanguageExtension,
  resolveEditorLanguage,
} from '@/features/editor/languageRegistry'
import { createSlashCommandCompletionSource } from '@/features/editor/slashCommandCompletion'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { formatDateTime } from '@/lib/dateLocale'
import i18n from '@/lib/i18n'
import { useUserSettingsStore } from '@/stores/userSettings'
import { CompletionContext } from '@codemirror/autocomplete'
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

describe('Editor language registry, slash commands, GitHub callouts, and timezone settings', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en')
  })

  it('resolves multi-language extensions for code, config, shell, dockerfile, and MIME fallbacks', () => {
    const cases: Array<[string, string | undefined, string]> = [
      ['app.ts', undefined, 'typescript'],
      ['Component.tsx', undefined, 'tsx'],
      ['script.jsx', undefined, 'jsx'],
      ['main.go', undefined, 'go'],
      ['train.py', undefined, 'python'],
      ['schema.sql', undefined, 'sql'],
      ['index.html', undefined, 'html'],
      ['styles.css', undefined, 'css'],
      ['config.xml', undefined, 'xml'],
      ['lib.rs', undefined, 'rust'],
      ['Main.java', undefined, 'java'],
      ['package.json', undefined, 'json'],
      ['deploy.yml', undefined, 'yaml'],
      ['README.md', undefined, 'markdown'],
      ['build.sh', undefined, 'shell'],
      ['Dockerfile', undefined, 'dockerfile'],
      ['Cargo.toml', undefined, 'toml'],
      ['noext', 'application/json', 'json'],
      ['unknown.bin', undefined, 'plaintext'],
    ]

    for (const [filename, mime, expected] of cases) {
      expect(resolveEditorLanguage(filename, mime), filename).toBe(expected)
      expect(getLanguageExtension(filename, mime), filename).toBeDefined()
    }
  })

  it('triggers slash command completions at line start/after whitespace and applies snippets & attachment action', () => {
    const onAttachment = vi.fn()
    const source = createSlashCommandCompletionSource(onAttachment)

    // Line start `/` lists all slash commands
    const state1 = EditorState.create({ doc: '/' })
    const res1 = source(new CompletionContext(state1, 1, false))
    expect(res1).not.toBeNull()
    expect(res1!.options.some((o) => o.label === '/h1')).toBe(true)
    expect(res1!.options.some((o) => o.label === '/math')).toBe(true)
    expect(res1!.options.some((o) => o.label === '/mermaid-flow')).toBe(true)
    expect(res1!.options.some((o) => o.label === '/note')).toBe(true)
    expect(res1!.options.some((o) => o.label === '/caution')).toBe(true)

    // Mid-URL slash does NOT trigger
    const stateUrl = EditorState.create({ doc: 'https://example.com/note' })
    expect(source(new CompletionContext(stateUrl, 24, false))).toBeNull()

    // Filter `/note` after whitespace and apply it to an EditorView
    const container = document.createElement('div')
    document.body.appendChild(container)
    const view = new EditorView({
      state: EditorState.create({ doc: 'Intro /note' }),
      parent: container,
    })
    const resNote = source(new CompletionContext(view.state, 11, false))
    expect(resNote?.options).toHaveLength(1)
    const noteOpt = resNote!.options[0]!
    expect(typeof noteOpt.apply).toBe('function')
    ;(noteOpt.apply as (v: EditorView, c: unknown, from: number, to: number) => void)(
      view,
      noteOpt,
      resNote!.from,
      resNote!.to!,
    )
    expect(view.state.doc.toString()).toBe('Intro > [!NOTE]\n> ')

    // Apply `/attachment` triggers callback
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: '/attach' } })
    const resAttach = source(new CompletionContext(view.state, 7, false))
    const attachOpt = resAttach!.options[0]!
    ;(attachOpt.apply as (v: EditorView, c: unknown, from: number, to: number) => void)(
      view,
      attachOpt,
      resAttach!.from,
      resAttach!.to!,
    )
    expect(onAttachment).toHaveBeenCalledTimes(1)
    expect(view.state.doc.toString()).toBe('')

    view.destroy()
    container.remove()
  })

  it('renders all 5 GitHub Callout alert types in single-paragraph and multi-paragraph markdown', () => {
    const md = [
      '> [!NOTE]',
      '> Helpful note body',
      '',
      '> [!TIP]',
      '> Useful tip body',
      '',
      '> [!IMPORTANT]',
      '> Key requirement body',
      '',
      '> [!WARNING]',
      '> Caution ahead body',
      '',
      '> [!CAUTION]',
      '>',
      '> Destructive risk body',
    ].join('\n')

    const { container } = render(<MarkdownPreview content={md} />)
    for (const kind of ['note', 'tip', 'important', 'warning', 'caution']) {
      const aside = container.querySelector(`aside.markdown-shoutout--${kind}`)
      expect(aside, `callout ${kind}`).not.toBeNull()
    }
    expect(screen.getByText('Helpful note body')).toBeVisible()
    expect(screen.getByText('Useful tip body')).toBeVisible()
    expect(screen.getByText('Key requirement body')).toBeVisible()
    expect(screen.getByText('Caution ahead body')).toBeVisible()
    expect(screen.getByText('Destructive risk body')).toBeVisible()
  })

  it('honors user timezone with safe fallback and hydrates accent/reducedMotion/editorMode', () => {
    useUserSettingsStore.getState().hydrateFromServer({
      locale: 'en',
      timezone: 'Asia/Tokyo',
      accentColor: 'violet',
      reducedMotion: true,
      editorMode: 'markdown',
    })
    const state = useUserSettingsStore.getState()
    expect(state.timezone).toBe('Asia/Tokyo')
    expect(state.accentColor).toBe('violet')
    expect(state.reducedMotion).toBe(true)
    expect(state.editorMode).toBe('markdown')

    const formattedTokyo = formatDateTime('2026-06-01T00:00:00Z', 'en', 'Asia/Tokyo')
    const formattedUtc = formatDateTime('2026-06-01T00:00:00Z', 'en', 'UTC')
    expect(formattedTokyo).not.toBe(formattedUtc)

    // Invalid timezone falls back gracefully without throwing
    const fallback = formatDateTime('2026-06-01T00:00:00Z', 'en', 'Invalid/Zone_XYZ')
    expect(fallback.length).toBeGreaterThan(0)
  })
})
