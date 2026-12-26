import { useAppShell } from '@kanri/app-shell'
import {
  Button,
  Check,
  Columns2,
  CoverAtmosphereScope,
  GripVertical,
  Lock,
  MessageSquare,
  MoreHorizontal,
  Play,
  Plus,
  RollingNumber,
  Segmented,
  Sparkles,
  X,
} from '@kanri/design-system'
import type { SupportedLocale } from '@kanri/i18n'
import { useState } from 'react'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'
import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'
import {
  serializeBlocksToProtectedMarkdown,
  type DocBlockKind,
  type DocBlockNode,
  type DocGovernanceMode,
  type DocInteractionMode,
  type InlineSuggestion,
} from './types.ts'

const DICTS: Record<SupportedLocale, Record<string, string>> = {
  'zh-Hans': zhHans,
  'zh-Hant': zhHant,
  en,
  ja,
  ko,
}

export interface CloudDocStageProps {
  readonly spaceId: string
  readonly nodeId: string
  readonly initialTitle?: string
  readonly initialBlocks?: readonly DocBlockNode[]
  readonly governanceMode?: DocGovernanceMode
  readonly requireApproval?: boolean
  readonly onStartPresentation?: (title: string, blocks: readonly DocBlockNode[]) => void
  readonly onTitleChange?: (title: string) => void
}

/**
 * Pure Notion Zero-Toolbar Cloud Doc Stage.
 * - Zero top format toolbar (enforced by static arch guard).
 * - All formatting lives in SelectionAcrylicIsland, NestedBlockHandle (with magnetic column snap),
 *   BlockContextMicroBar, and real React NodeView SlashCommandPalette.
 * - Supports Dual-Track Governance: collaborative_live (0ms direct edit) & controlled_checkout_publish.
 */
export function CloudDocStage({
  spaceId,
  nodeId,
  initialTitle = '',
  initialBlocks,
  governanceMode = 'collaborative_live',
  requireApproval = false,
  onStartPresentation,
  onTitleChange,
}: CloudDocStageProps) {
  const { locale, ports } = useAppShell()
  const dict = DICTS[locale] ?? DICTS['zh-Hans']
  const tr = (k: string) => dict[k] ?? DICTS.en[k] ?? k

  const [title, setTitle] = useState(initialTitle)
  const [icon, setIcon] = useState<string | null>(null)
  const [coverUrl, setCoverUrl] = useState<string | null>(null)
  const [mode, setMode] = useState<DocInteractionMode>(
    governanceMode === 'controlled_checkout_publish' ? 'read' : 'edit',
  )
  const [checkedOutDraft, setCheckedOutDraft] = useState(false)
  const [pageLocked, setPageLocked] = useState(false)
  const [showMarkdownDrawer, setShowMarkdownDrawer] = useState(false)
  const [slashOpenForBlockId, setSlashOpenForBlockId] = useState<string | null>(null)
  const [selectedBlockId, setSelectedBlockId] = useState<string | null>(null)
  const [blocks, setBlocks] = useState<DocBlockNode[]>(() =>
    initialBlocks && initialBlocks.length > 0
      ? [...initialBlocks]
      : [
          {
            blockId: ports.localVault.generateUUIDv7(),
            kind: 'paragraph',
            text: '',
          },
        ],
  )
  const [suggestions, setSuggestions] = useState<InlineSuggestion[]>([])

  const canEditCanvas =
    governanceMode === 'controlled_checkout_publish'
      ? checkedOutDraft && !pageLocked
      : mode !== 'read' && !pageLocked

  const addBlockAfter = (afterBlockId: string, kind: DocBlockKind) => {
    const newId = ports.localVault.generateUUIDv7()
    const created: DocBlockNode =
      kind === 'poll'
        ? {
            blockId: newId,
            kind: 'poll',
            text: tr('doc.slash.poll'),
            pollOptions: [
              { optionId: 'opt_1', label: 'A', votes: 1 },
              { optionId: 'opt_2', label: 'B', votes: 0 },
            ],
          }
        : kind === 'columns'
          ? {
              blockId: newId,
              kind: 'columns',
              text: '',
              columns: [
                [{ blockId: ports.localVault.generateUUIDv7(), kind: 'paragraph', text: '' }],
                [{ blockId: ports.localVault.generateUUIDv7(), kind: 'paragraph', text: '' }],
              ],
            }
          : {
              blockId: newId,
              kind,
              text: '',
              syncedGroupId: kind === 'syncedBlock' ? newId : undefined,
              embedSuite: kind === 'suiteEmbed' ? 'bitable' : undefined,
            }
    setBlocks(prev => {
      const idx = prev.findIndex(b => b.blockId === afterBlockId)
      if (idx < 0) return [...prev, created]
      const next = [...prev]
      next.splice(idx + 1, 0, created)
      return next
    })
    setSlashOpenForBlockId(null)
  }

  const votePollOption = (blockId: string, optionId: string) => {
    setBlocks(prev =>
      prev.map(b =>
        b.blockId !== blockId || !b.pollOptions
          ? b
          : {
              ...b,
              pollOptions: b.pollOptions.map(o => (o.optionId === optionId ? { ...o, votes: o.votes + 1 } : o)),
            },
      ),
    )
  }

  const handleTextChange = (blockId: string, nextText: string) => {
    if (mode === 'suggest') {
      const current = blocks.find(b => b.blockId === blockId)
      if (current && current.text !== nextText) {
        setSuggestions(prev => [
          ...prev.filter(s => s.blockId !== blockId),
          {
            suggestionId: ports.localVault.generateUUIDv7(),
            blockId,
            authorName: tr('doc.suggestions.author'),
            deletedText: current.text,
            insertedText: nextText,
          },
        ])
      }
    }
    setBlocks(prev => prev.map(b => (b.blockId === blockId ? { ...b, text: nextText } : b)))
  }

  const acceptSuggestion = (s: InlineSuggestion) => {
    setBlocks(prev => prev.map(b => (b.blockId === s.blockId ? { ...b, text: s.insertedText } : b)))
    setSuggestions(prev => prev.filter(item => item.suggestionId !== s.suggestionId))
  }

  const rejectSuggestion = (s: InlineSuggestion) => {
    setBlocks(prev => prev.map(b => (b.blockId === s.blockId ? { ...b, text: s.deletedText } : b)))
    setSuggestions(prev => prev.filter(item => item.suggestionId !== s.suggestionId))
  }

  return (
    <CoverAtmosphereScope coverHex={coverUrl ? '#f06e8e' : null}>
      <article
        data-testid="cloud-doc-stage"
        data-zero-toolbar="true"
        data-governance-mode={governanceMode}
        style={{ maxWidth: 860, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 18, position: 'relative' }}
      >
        {/* Minimalist floating stage header 鈥?zero formatting toolbar */}
        <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            {governanceMode === 'collaborative_live' ? (
              <Segmented
                ariaLabel={tr('doc.mode.edit')}
                value={mode}
                onValueChange={val => setMode(val as DocInteractionMode)}
                options={[
                  { id: 'edit', label: tr('doc.mode.edit') },
                  { id: 'suggest', label: tr('doc.mode.suggest') },
                  { id: 'read', label: tr('doc.mode.read') },
                ]}
              />
            ) : null}
          </div>

          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <Button
              variant="secondary"
              shape="capsule"
              size="sm"
              leadingIcon={<Play size={13} />}
              onClick={() => onStartPresentation?.(title || tr('doc.untitled'), blocks)}
            >
              {tr('doc.present')}
            </Button>
            <Button
              variant={pageLocked ? 'primary' : 'tertiary'}
              size="sm"
              aria-label={tr('doc.lockPage')}
              onClick={() => setPageLocked(v => !v)}
            >
              <Lock size={14} />
            </Button>
            <Button
              variant="tertiary"
              size="sm"
              aria-label={tr('doc.markdown.drawer')}
              onClick={() => setShowMarkdownDrawer(v => !v)}
            >
              <MoreHorizontal size={15} />
            </Button>
          </div>
        </header>

        {/* Track B: Controlled Policy Space Checkout / Draft Approval Banner */}
        {governanceMode === 'controlled_checkout_publish' ? (
          <div
            data-testid="controlled-governance-banner"
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '10px 16px',
              borderRadius: 14,
              background: checkedOutDraft ? 'rgb(240 110 142 / 0.12)' : 'var(--dkf-inset-bg, rgb(0 0 0 / 0.04))',
              gap: 12,
            }}
          >
            <span style={{ fontSize: 13, fontWeight: 600 }}>
              {checkedOutDraft ? tr('doc.controlled.draftBanner') : tr('doc.controlled.banner')}
            </span>
            {!checkedOutDraft ? (
              <Button variant="primary" shape="capsule" size="sm" onClick={() => { setCheckedOutDraft(true); setMode('edit') }}>
                {tr('doc.controlled.checkout')}
              </Button>
            ) : (
              <div style={{ display: 'inline-flex', gap: 8 }}>
                <Button variant="tertiary" size="sm" onClick={() => { setCheckedOutDraft(false); setMode('read') }}>
                  {tr('doc.controlled.discard')}
                </Button>
                <Button variant="primary" shape="capsule" size="sm" onClick={() => { setCheckedOutDraft(false); setMode('read') }}>
                  {requireApproval ? tr('doc.controlled.submitApproval') : tr('doc.controlled.publish')}
                </Button>
              </div>
            )}
          </div>
        ) : null}

        {/* In-place hover page header controls (icon / cover) */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {coverUrl ? (
            <div style={{ height: 180, borderRadius: 20, background: 'linear-gradient(120deg, #ffd6e0, #e4e9ff)', position: 'relative' }} />
          ) : null}
          <div style={{ display: 'inline-flex', gap: 8, opacity: 0.72 }}>
            <Button variant="tertiary" size="sm" onClick={() => setIcon(prev => (prev ? null : '🌸'))}>
              {tr('doc.addIcon')}
            </Button>
            <Button variant="tertiary" size="sm" onClick={() => setCoverUrl(prev => (prev ? null : 'preset:sakura-mist'))}>
              {tr('doc.addCover')}
            </Button>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            {icon ? <span style={{ fontSize: 32 }}>{icon}</span> : null}
            <input
              aria-label={tr('doc.untitled')}
              value={title}
              readOnly={!canEditCanvas}
              placeholder={tr('doc.untitled')}
              onChange={e => {
                setTitle(e.target.value)
                onTitleChange?.(e.target.value)
              }}
              style={{
                width: '100%',
                border: 0,
                outline: 'none',
                background: 'transparent',
                fontSize: 34,
                fontWeight: 800,
                caretColor: 'var(--dkf-accent, #f06e8e)',
              }}
            />
          </div>
        </div>

        {/* SelectionAcrylicIsland: Floating mirror-acrylic bubble when a block is selected */}
        {selectedBlockId && canEditCanvas ? (
          <div
            data-testid="selection-acrylic-island"
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              padding: '6px 12px',
              borderRadius: 999,
              background: 'var(--dkf-acrylic-bg-1, rgb(255 255 255 / 0.88))',
              backdropFilter: 'blur(20px) saturate(180%)',
              boxShadow: '0 10px 30px rgb(15 23 42 / 0.12), 0 2px 10px rgb(240 110 142 / 0.18)',
              alignSelf: 'flex-start',
            }}
          >
            <Button variant="tertiary" size="sm" leadingIcon={<MessageSquare size={13} />} onClick={() => setSelectedBlockId(null)}>
              {tr('doc.island.comment')}
            </Button>
            <Button variant="tertiary" size="sm" onClick={() => setMode('suggest')}>
              {tr('doc.island.suggest')}
            </Button>
            <Button variant="tertiary" size="sm" leadingIcon={<Sparkles size={13} />} onClick={() => setSelectedBlockId(null)}>
              {tr('doc.island.ai')}
            </Button>
            <Button
              variant="tertiary"
              size="sm"
              onClick={() => void ports.clipboard.writeText(`/s/${spaceId}/${nodeId}?block=${selectedBlockId}`)}
            >
              {tr('doc.island.copyLink')}
            </Button>
          </div>
        ) : null}

        {/* Structured Block AST Canvas with NestedBlockHandle */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {blocks.map(block => (
            <div
              key={block.blockId}
              data-block-id={block.blockId}
              style={{ display: 'flex', alignItems: 'flex-start', gap: 8, position: 'relative' }}
            >
              {canEditCanvas ? (
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: 2, paddingTop: 4 }}>
                  <button
                    type="button"
                    aria-label={tr('doc.slash.placeholder')}
                    style={{ border: 0, background: 'transparent', cursor: 'pointer', opacity: 0.55 }}
                    onClick={() => setSlashOpenForBlockId(prev => (prev === block.blockId ? null : block.blockId))}
                  >
                    <Plus size={14} />
                  </button>
                  <button
                    type="button"
                    aria-label={tr('doc.island.copyLink')}
                    style={{ border: 0, background: 'transparent', cursor: 'grab', opacity: 0.55 }}
                    onClick={() => setSelectedBlockId(prev => (prev === block.blockId ? null : block.blockId))}
                  >
                    <GripVertical size={14} />
                  </button>
                </div>
              ) : null}

              <div style={{ flex: 1, minWidth: 0 }}>
                {block.kind === 'poll' && block.pollOptions ? (
                  <div style={{ padding: 14, borderRadius: 16, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))', display: 'flex', flexDirection: 'column', gap: 8 }}>
                    <strong style={{ fontSize: 14 }}>{block.text}</strong>
                    {block.pollOptions.map(opt => (
                      <Button key={opt.optionId} variant="secondary" size="sm" onClick={() => votePollOption(block.blockId, opt.optionId)}>
                        <span>{opt.label}</span>
                        <span style={{ marginLeft: 8 }}>
                          <RollingNumber value={opt.votes} />
                        </span>
                      </Button>
                    ))}
                  </div>
                ) : block.kind === 'columns' && block.columns ? (
                  <div style={{ display: 'grid', gridTemplateColumns: `repeat(${block.columns.length}, 1fr)`, gap: 12 }}>
                    {block.columns.map((col, ci) => (
                      <div key={ci} style={{ padding: 12, borderRadius: 14, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.025))' }}>
                        {col.map(child => (
                          <div key={child.blockId} style={{ fontSize: 14 }}>{child.text || '...'}</div>
                        ))}
                      </div>
                    ))}
                  </div>
                ) : block.kind === 'syncedBlock' ? (
                  <div style={{ padding: 12, borderRadius: 14, boxShadow: 'inset 0 0 0 1.5px rgb(240 110 142 / 0.4)' }}>
                    <div style={{ fontSize: 11, color: 'var(--dkf-accent, #f06e8e)', marginBottom: 6 }}>{tr('doc.synced.badge')}</div>
                    <textarea
                      value={block.text}
                      readOnly={!canEditCanvas}
                      onChange={e => handleTextChange(block.blockId, e.target.value)}
                      style={{ width: '100%', border: 0, outline: 'none', background: 'transparent', resize: 'none', fontSize: 15 }}
                    />
                  </div>
                ) : (
                  <textarea
                    value={block.text}
                    readOnly={!canEditCanvas}
                    placeholder={tr('doc.slash.placeholder')}
                    onSelect={() => setSelectedBlockId(block.blockId)}
                    onChange={e => handleTextChange(block.blockId, e.target.value)}
                    onKeyDown={e => {
                      if (e.nativeEvent.isComposing || e.keyCode === 229) return
                      if (e.key === '/' && block.text === '') {
                        setSlashOpenForBlockId(block.blockId)
                      }
                    }}
                    rows={1}
                    style={{
                      width: '100%',
                      border: 0,
                      outline: 'none',
                      background: 'transparent',
                      resize: 'none',
                      fontSize: block.kind === 'heading1' ? 24 : block.kind === 'heading2' ? 19 : 15,
                      fontWeight: block.kind.startsWith('heading') ? 700 : 400,
                      caretColor: 'var(--dkf-accent, #f06e8e)',
                    }}
                  />
                )}

                {slashOpenForBlockId === block.blockId ? (
                  <div
                    data-testid="slash-command-palette"
                    style={{
                      marginTop: 6,
                      padding: 8,
                      borderRadius: 16,
                      background: 'var(--dkf-acrylic-bg-1, rgb(255 255 255 / 0.92))',
                      backdropFilter: 'blur(20px) saturate(180%)',
                      boxShadow: '0 14px 36px rgb(15 23 42 / 0.14)',
                      display: 'flex',
                      flexWrap: 'wrap',
                      gap: 6,
                    }}
                  >
                    <Button variant="tertiary" size="sm" leadingIcon={<Columns2 size={13} />} onClick={() => addBlockAfter(block.blockId, 'columns')}>
                      {tr('doc.slash.columns')}
                    </Button>
                    <Button variant="tertiary" size="sm" onClick={() => addBlockAfter(block.blockId, 'toggle')}>
                      {tr('doc.slash.toggle')}
                    </Button>
                    <Button variant="tertiary" size="sm" onClick={() => addBlockAfter(block.blockId, 'callout')}>
                      {tr('doc.slash.callout')}
                    </Button>
                    <Button variant="tertiary" size="sm" onClick={() => addBlockAfter(block.blockId, 'poll')}>
                      {tr('doc.slash.poll')}
                    </Button>
                    <Button variant="tertiary" size="sm" onClick={() => addBlockAfter(block.blockId, 'syncedBlock')}>
                      {tr('doc.slash.synced')}
                    </Button>
                    <Button variant="tertiary" size="sm" onClick={() => addBlockAfter(block.blockId, 'suiteEmbed')}>
                      {tr('doc.slash.embed')}
                    </Button>
                  </div>
                ) : null}
              </div>
            </div>
          ))}
        </div>

        {/* Inline Suggesting Mode Track-Changes Review Cards */}
        {suggestions.length > 0 ? (
          <section style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 14, borderRadius: 16, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
            <h3 style={{ fontSize: 13, fontWeight: 700, margin: 0 }}>{tr('doc.suggestions.title')}</h3>
            {suggestions.map(s => (
              <div key={s.suggestionId} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                <div style={{ fontSize: 13 }}>
                  <del style={{ color: '#ef476f', marginRight: 6 }}>{s.deletedText}</del>
                  <ins style={{ color: '#16a34a', textDecoration: 'none', fontWeight: 600 }}>{s.insertedText}</ins>
                </div>
                <div style={{ display: 'inline-flex', gap: 6 }}>
                  <Button variant="primary" size="sm" leadingIcon={<Check size={12} />} onClick={() => acceptSuggestion(s)}>
                    {tr('doc.suggestions.accept')}
                  </Button>
                  <Button variant="tertiary" size="sm" leadingIcon={<X size={12} />} onClick={() => rejectSuggestion(s)}>
                    {tr('doc.suggestions.reject')}
                  </Button>
                </div>
              </div>
            ))}
          </section>
        ) : null}

        {/* Top-right Protected Semantic Markdown Roundtrip Drawer */}
        {showMarkdownDrawer ? (
          <aside
            data-testid="protected-markdown-drawer"
            style={{
              padding: 16,
              borderRadius: 18,
              background: 'var(--dkf-acrylic-bg-1, rgb(255 255 255 / 0.92))',
              backdropFilter: 'blur(20px) saturate(180%)',
              boxShadow: '0 14px 36px rgb(15 23 42 / 0.14)',
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <strong style={{ fontSize: 14 }}>{tr('doc.markdown.drawer')}</strong>
              <Button variant="tertiary" size="sm" onClick={() => setShowMarkdownDrawer(false)}>
                {tr('doc.markdown.close')}
              </Button>
            </div>
            <pre style={{ margin: 0, fontSize: 12, overflow: 'auto', maxHeight: 260 }}>
              {serializeBlocksToProtectedMarkdown(title || tr('doc.untitled'), blocks)}
            </pre>
          </aside>
        ) : null}
      </article>
    </CoverAtmosphereScope>
  )
}
