import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  AnimatedIcon,
  AsyncStage,
  Button,
  CollapsibleRegion,
  CoverAtmosphereScope,
  CoverSceneArt,
  DARK_CANVAS_HEX,
  DesignSystemProvider,
  Dialog,
  Drawer,
  DropdownMenu,
  EmptyState,
  FluidCollection,
  FluidItem,
  HoldButton,
  InfiniteFeedFooter,
  LIGHT_CANVAS_HEX,
  MediaImage,
  MorphSwap,
  NumberField,
  PillSwitcher,
  RollingNumber,
  SectionErrorBoundary,
  Segmented,
  SharedStageElement,
  SkeletonCommentThread,
  SkeletonCreatorHero,
  SkeletonFormPanel,
  SkeletonMediaTheaterStage,
  SkeletonSpotlightStage,
  Slider,
  StageBootVeil,
  StageTransition,
  Switch,
  THEME_PREF_WEB_STORAGE_FULL_KEY,
  TabBar,
  TagInput,
  ThumbCard,
  ToastStack,
  applyDerivedThemeToElement,
  clearKnownDecodedImageCache,
  createLazyPreloadable,
  deriveClampedCoverAtmosphere,
  getCriticalBootCss,
  getThemeBootInlineScript,
  useIntentPreload,
  useOptimisticToggle,
  useSpinDelay,
  useToastQueue,
} from '../../index.ts'

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

describe('choreography primitives, async timing physics, scoped cover atmosphere, and interaction bug fixes', () => {
  it('clamps extreme cover colors in OKLCH, falls back on achromatic inputs, and never mutates global --dkf-bg', () => {
    const pureWhite = deriveClampedCoverAtmosphere('#ffffff', { dark: false, fallbackSeedHex: '#f06e8e' })
    const pureBlack = deriveClampedCoverAtmosphere('#000000', { dark: false, fallbackSeedHex: '#f06e8e' })
    const neutralGray = deriveClampedCoverAtmosphere('#7a7a7a', { dark: false, fallbackSeedHex: '#4581e1' })
    const neonGreen = deriveClampedCoverAtmosphere('#00ff44', { dark: false, fallbackSeedHex: '#f06e8e' })
    const neonDark = deriveClampedCoverAtmosphere('#00ff44', { dark: true, fallbackSeedHex: '#f06e8e' })

    expect(pureWhite.usedFallback).toBe(true)
    expect(pureBlack.usedFallback).toBe(true)
    expect(neutralGray.usedFallback).toBe(true)
    expect(neonGreen.usedFallback).toBe(false)
    expect(neonGreen.accentHex).not.toBe('#00ff44')
    expect(neonDark.usedFallback).toBe(false)

    render(
      <CoverAtmosphereScope coverHex="#00ff44" fallbackSeedHex="#f06e8e" testId="unit-cover-scope">
        <span>Hero</span>
      </CoverAtmosphereScope>,
    )
    const scope = screen.getByTestId('unit-cover-scope')
    expect(scope.style.getPropertyValue('--dkf-local-accent')).not.toBe('')
    expect(scope.style.getPropertyValue('--dkf-bg')).toBe('')
    expect(document.documentElement.style.getPropertyValue('--dkf-bg')).toBe('')
  })

  it('synchronizes <meta name="theme-color"> in lockstep with light and dark theme changes', () => {
    const root = document.documentElement
    applyDerivedThemeToElement(root, '#f06e8e', false)
    let meta = document.head.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    expect(meta?.getAttribute('content')).toBe(LIGHT_CANVAS_HEX)

    applyDerivedThemeToElement(root, '#f06e8e', true)
    meta = document.head.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    expect(meta?.getAttribute('content')).toBe(DARK_CANVAS_HEX)

    applyDerivedThemeToElement(root, '#f06e8e', false)
    expect(meta?.getAttribute('content')).toBe(LIGHT_CANVAS_HEX)
  })

  it('suppresses fast spinners (<120ms) and enforces minimum dwell (>=260ms) in useSpinDelay', () => {
    vi.useFakeTimers()

    function SpinProbe({ active }: { readonly active: boolean }) {
      const visible = useSpinDelay(active, { delayMs: 120, minDwellMs: 260 })
      return <span data-testid="spin-state">{visible ? 'visible' : 'hidden'}</span>
    }

    const { rerender } = render(<SpinProbe active={false} />)
    expect(screen.getByTestId('spin-state').textContent).toBe('hidden')

    // Fast request (60ms): spinner must NEVER flash
    rerender(<SpinProbe active={true} />)
    act(() => {
      vi.advanceTimersByTime(60)
    })
    expect(screen.getByTestId('spin-state').textContent).toBe('hidden')
    rerender(<SpinProbe active={false} />)
    act(() => {
      vi.advanceTimersByTime(200)
    })
    expect(screen.getByTestId('spin-state').textContent).toBe('hidden')

    // Slow request: becomes visible at 120ms, stays visible for >=260ms even if task finishes at 150ms
    rerender(<SpinProbe active={true} />)
    act(() => {
      vi.advanceTimersByTime(125)
    })
    expect(screen.getByTestId('spin-state').textContent).toBe('visible')

    rerender(<SpinProbe active={false} />)
    act(() => {
      vi.advanceTimersByTime(150)
    })
    expect(screen.getByTestId('spin-state').textContent).toBe('visible')

    act(() => {
      vi.advanceTimersByTime(150)
    })
    expect(screen.getByTestId('spin-state').textContent).toBe('hidden')
  })

  it('applies 0ms optimistic toggle, supersedes rapid clicks, and rolls back gently with retry on failure', async () => {
    let shouldFail = true
    const rollbacks: Array<{ attempted: boolean; retry: () => void }> = []

    function OptimisticProbe() {
      const [committed, setCommitted] = useState(false)
      const opt = useOptimisticToggle({
        value: committed,
        onCommit: async next => {
          await Promise.resolve()
          if (shouldFail) throw new Error('offline')
          setCommitted(next)
        },
        onRollback: (_err, attempted, retry) => {
          rollbacks.push({ attempted, retry })
        },
      })
      return (
        <button type="button" data-testid="opt-btn" onClick={opt.toggle}>
          {opt.active ? 'ON' : 'OFF'}
        </button>
      )
    }

    render(<OptimisticProbe />)
    const btn = screen.getByTestId('opt-btn')
    expect(btn.textContent).toBe('OFF')

    // Instant 0ms optimistic flip before commit resolves
    fireEvent.click(btn)
    expect(btn.textContent).toBe('ON')

    // Fails -> rolls back cleanly to OFF and provides working retry callback
    await waitFor(() => {
      expect(btn.textContent).toBe('OFF')
      expect(rollbacks).toHaveLength(1)
    })

    shouldFail = false
    act(() => {
      rollbacks[0]?.retry()
    })
    expect(btn.textContent).toBe('ON')
    await waitFor(() => {
      expect(btn.textContent).toBe('ON')
    })
  })

  it('completes HoldButton only after full duration (pointer & keyboard Space), cancelling cleanly on early release', () => {
    vi.useFakeTimers()
    const onComplete = vi.fn()
    render(
      <HoldButton holdDurationMs={500} onHoldComplete={onComplete} testId="unit-hold">
        按住清空
      </HoldButton>,
    )

    const btn = screen.getByTestId('unit-hold')
    // Early pointer release -> 0 calls
    fireEvent.pointerDown(btn, { button: 0, pointerId: 1 })
    act(() => {
      vi.advanceTimersByTime(250)
    })
    fireEvent.pointerUp(btn, { pointerId: 1 })
    act(() => {
      vi.advanceTimersByTime(400)
    })
    expect(onComplete).toHaveBeenCalledTimes(0)

    // Full pointer hold -> 1 call
    fireEvent.pointerDown(btn, { button: 0, pointerId: 2 })
    act(() => {
      vi.advanceTimersByTime(520)
    })
    expect(onComplete).toHaveBeenCalledTimes(1)
    fireEvent.pointerUp(btn, { pointerId: 2 })

    // Keyboard Space full hold -> 2nd call
    fireEvent.keyDown(btn, { key: ' ' })
    act(() => {
      vi.advanceTimersByTime(520)
    })
    expect(onComplete).toHaveBeenCalledTimes(2)
    fireEvent.keyUp(btn, { key: ' ' })
  })

  it('handles MorphSwap, CollapsibleRegion inert freezing, and SharedStageElement duplicate-name & bypass guards', () => {
    const { rerender } = render(
      <div>
        <MorphSwap stateKey="a" testId="unit-morph">
          Alpha
        </MorphSwap>
        <CollapsibleRegion open={true} testId="unit-collapse">
          <span>Visible Banner</span>
        </CollapsibleRegion>
      </div>,
    )

    expect(screen.getByTestId('unit-morph').dataset.morphState).toBe('a')
    expect(screen.getByTestId('unit-morph').querySelector('.dkf-morph-swap__layer--exiting')).toBeNull()
    expect(screen.getByTestId('unit-collapse').dataset.open).toBe('true')
    expect(screen.getByTestId('unit-collapse').hasAttribute('inert')).toBe(false)

    rerender(
      <div>
        <MorphSwap stateKey="b" testId="unit-morph">
          Beta
        </MorphSwap>
        <CollapsibleRegion open={false} testId="unit-collapse">
          {null}
        </CollapsibleRegion>
      </div>,
    )

    expect(screen.getByTestId('unit-morph').textContent).toContain('Beta')
    const collapseEl = screen.getByTestId('unit-collapse')
    expect(collapseEl.dataset.open).toBe('false')
    expect(collapseEl.getAttribute('aria-hidden')).toBe('true')
    expect(Boolean(collapseEl.inert || collapseEl.hasAttribute('inert'))).toBe(true)
    expect(collapseEl.textContent).toContain('Visible Banner')

    // SharedStageElement renders cleanly even with duplicate names or popstate bypass active
    render(
      <DesignSystemProvider runtime={{ shouldBypassViewTransition: () => false }}>
        <SharedStageElement sharedKey="hero-cover-1">
          <div data-testid="shared-1">One</div>
        </SharedStageElement>
        <SharedStageElement sharedKey="hero-cover-1">
          <div data-testid="shared-2">Two</div>
        </SharedStageElement>
      </DesignSystemProvider>,
    )
    expect(screen.getByTestId('shared-1').textContent).toBe('One')
    expect(screen.getByTestId('shared-2').textContent).toBe('Two')
  })

  it('keeps Slider hover pointermove at zero extra React re-renders in default tooltip="current" mode', () => {
    let renders = 0
    function SliderRenderProbe() {
      renders += 1
      const [val, setVal] = useState(40)
      return <Slider value={val} onValueChange={setVal} testId="perf-slider" />
    }

    const { container } = render(<SliderRenderProbe />)
    const control = container.querySelector('.dkf-slider__control')!
    const rendersBeforeHover = renders

    fireEvent.pointerEnter(control, { pointerType: 'mouse' })
    const rendersAfterEnter = renders

    for (let x = 10; x <= 200; x += 5) {
      fireEvent.pointerMove(control, { pointerType: 'mouse', clientX: x, clientY: 12 })
    }
    expect(renders).toBe(rendersAfterEnter)
    expect(rendersBeforeHover).toBeGreaterThanOrEqual(1)
  })

  it('unblocks explicit close button (×) on dirty Dialog and Drawer via discard confirmation without deadlock', async () => {
    const confirmDiscard = vi.fn<() => Promise<boolean>>().mockResolvedValueOnce(false).mockResolvedValueOnce(true)
    const onDialogOpen = vi.fn()
    const onDrawerOpen = vi.fn()

    render(
      <DesignSystemProvider runtime={{ confirmDiscardChanges: confirmDiscard }}>
        <Dialog open unsavedChanges onOpenChange={onDialogOpen} title="编辑草稿" testId="dirty-dlg">
          <p>内容</p>
        </Dialog>
        <Drawer open unsavedChanges onOpenChange={onDrawerOpen} title="筛选草稿" testId="dirty-drawer">
          <p>筛选</p>
        </Drawer>
      </DesignSystemProvider>,
    )

    // 1st click on Dialog × -> user clicks "Keep editing" (false) -> stays open
    fireEvent.click(screen.getByTestId('dirty-dlg-close'))
    await waitFor(() => expect(confirmDiscard).toHaveBeenCalledTimes(1))
    expect(onDialogOpen).not.toHaveBeenCalled()

    // 2nd click on Drawer × -> user clicks "Discard & Close" (true) -> closes cleanly!
    fireEvent.click(screen.getByTestId('dirty-drawer-close'))
    await waitFor(() => expect(confirmDiscard).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(onDrawerOpen).toHaveBeenCalledWith(false))
  })

  it('triggers NumberField boundary nudge during hold-to-repeat at max bound and mirrors TabBar RTL arrow keys', () => {
    vi.useFakeTimers()

    function NumberHarness() {
      const [n, setN] = useState(9)
      return (
        <NumberField
          value={n}
          min={0}
          max={10}
          step={1}
          onValueChange={next => {
            if (next !== null) setN(next)
          }}
          testId="unit-nf"
        />
      )
    }

    render(<NumberHarness />)
    const root = screen.getByTestId('unit-nf')
    const group = root.querySelector('.dkf-number-field')!
    const incBtn = screen.getByRole('button', { name: '增加' })
    fireEvent.pointerDown(incBtn, { button: 0, pointerId: 1 })
    fireEvent.click(incBtn)
    act(() => {
      vi.advanceTimersByTime(560)
    })
    fireEvent.pointerUp(incBtn, { pointerId: 1 })
    expect(group.getAttribute('data-boundary-nudge')).toMatch(/^(?:odd|even)$/)

    const onTab = vi.fn()
    render(
      <div dir="rtl">
        <TabBar
          ariaLabel="RTL tabs"
          value="b"
          onValueChange={onTab}
          testId="rtl-tabs"
          items={[
            { id: 'a', label: 'A' },
            { id: 'b', label: 'B' },
            { id: 'c', label: 'C' },
          ]}
        />
      </div>,
    )

    const tabB = screen.getByTestId('rtl-tabs-b')
    expect(tabB.querySelector('.dkf-label-reserve__sizer')?.textContent).toBe('B')
    // In RTL, ArrowLeft advances forward (b -> c) and ArrowRight goes backward (b -> a)
    fireEvent.keyDown(tabB, { key: 'ArrowLeft' })
    expect(onTab).toHaveBeenCalledWith('c', 'forward')
    fireEvent.keyDown(tabB, { key: 'ArrowRight' })
    expect(onTab).toHaveBeenCalledWith('a', 'backward')

    // ThumbCard renders clean <article> with zero role="button" outer nesting
    render(
      <ThumbCard
        genre="illustration"
        pageCount={18}
        title="水彩画集"
        creator="白羽"
        viewsText="6.1万"
        cover={<div>img</div>}
        testId="unit-illust-card"
        onClick={() => {}}
      />,
    )
    const card = screen.getByTestId('unit-illust-card')
    expect(card.tagName).toBe('ARTICLE')
    expect(card.getAttribute('role')).toBeNull()
    expect(card.textContent).toContain('18P')
  })

  it('rolls only changed digit slots by direction in RollingNumber without duplicating DOM textContent', () => {
    function OdometerHarness() {
      const [count, setCount] = useState(128)
      const [sec, setSec] = useState(258)
      const mm = String(Math.floor(sec / 60)).padStart(2, '0')
      const ss = String(sec % 60).padStart(2, '0')
      return (
        <div>
          <RollingNumber value={count} formatted={`${(count / 10).toFixed(1)}万`} testId="unit-roll-compact" />
          <RollingNumber value={sec} formatted={`${mm}:${ss}`} testId="unit-roll-time" />
          <button type="button" onClick={() => { setCount(c => c + 1); setSec(s => s + 1) }}>inc</button>
          <button type="button" onClick={() => { setCount(c => c - 1); setSec(s => s - 1) }}>dec</button>
        </div>
      )
    }

    render(<OdometerHarness />)
    const compact = screen.getByTestId('unit-roll-compact')
    const time = screen.getByTestId('unit-roll-time')
    expect(compact.textContent).toBe('12.8万')
    expect(compact.getAttribute('data-roll-seq')).toBe('0')
    expect(compact.getAttribute('data-roll-direction')).toBeNull()
    expect(time.textContent).toBe('04:18')

    fireEvent.click(screen.getByText('inc'))
    expect(compact.textContent).toBe('12.9万')
    expect(compact.getAttribute('data-roll-direction')).toBe('up')
    expect(time.textContent).toBe('04:19')
    const rolledDigits = time.querySelectorAll('.dkf-rolling-num__digit[data-roll="up"]')
    expect(rolledDigits).toHaveLength(1)
    expect(rolledDigits[0]?.getAttribute('data-prev')).toBe('8')
    expect(rolledDigits[0]?.textContent).toBe('9')

    fireEvent.click(screen.getByText('dec'))
    expect(compact.textContent).toBe('12.8万')
    expect(compact.getAttribute('data-roll-direction')).toBe('down')
    expect(time.textContent).toBe('04:18')
    const rolledDown = time.querySelectorAll('.dkf-rolling-num__digit[data-roll="down"]')
    expect(rolledDown).toHaveLength(1)
    expect(rolledDown[0]?.getAttribute('data-prev')).toBe('9')
  })

  it('supports setPointerCapture 1:1 drag-follow on Switch and Segmented without post-drag double-toggle', () => {
    const onSwitch = vi.fn()
    render(<Switch checked={false} onCheckedChange={onSwitch} ariaLabel="drag-switch" testId="unit-drag-switch" />)
    const sw = screen.getByTestId('unit-drag-switch')

    fireEvent.pointerDown(sw, { button: 0, pointerId: 7, clientX: 10 })
    fireEvent.pointerMove(sw, { pointerId: 7, clientX: 28 })
    expect(sw.dataset.dragging).toBe('true')
    expect(sw.dataset.dragChecked).toBe('true')
    fireEvent.pointerUp(sw, { pointerId: 7, clientX: 28 })
    fireEvent.click(sw)
    expect(onSwitch).toHaveBeenCalledTimes(1)
    expect(onSwitch).toHaveBeenCalledWith(true)
    expect(sw.dataset.dragging).toBeUndefined()

    const onSeg = vi.fn()
    render(
      <Segmented<'a' | 'b' | 'c'>
        ariaLabel="drag-seg"
        value="a"
        onValueChange={onSeg}
        testId="unit-drag-seg"
        options={[
          { id: 'a', label: 'A' },
          { id: 'b', label: 'B', disabled: true },
          { id: 'c', label: 'C' },
        ]}
      />,
    )
    const rail = screen.getByTestId('unit-drag-seg')
    const btnA = screen.getByTestId('unit-drag-seg-a')
    const btnB = screen.getByTestId('unit-drag-seg-b')
    const btnC = screen.getByTestId('unit-drag-seg-c')
    vi.spyOn(rail, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, right: 186, bottom: 38, width: 186, height: 38, x: 0, y: 0, toJSON: () => {},
    })
    vi.spyOn(btnA, 'getBoundingClientRect').mockReturnValue({
      left: 3, top: 3, right: 63, bottom: 35, width: 60, height: 32, x: 3, y: 3, toJSON: () => {},
    })
    vi.spyOn(btnB, 'getBoundingClientRect').mockReturnValue({
      left: 63, top: 3, right: 123, bottom: 35, width: 60, height: 32, x: 63, y: 3, toJSON: () => {},
    })
    vi.spyOn(btnC, 'getBoundingClientRect').mockReturnValue({
      left: 123, top: 3, right: 183, bottom: 35, width: 60, height: 32, x: 123, y: 3, toJSON: () => {},
    })

    fireEvent.pointerDown(rail, { button: 0, pointerId: 8, clientX: 30 })
    fireEvent.pointerMove(rail, { pointerId: 8, clientX: 150 })
    expect(rail.dataset.dragging).toBe('true')
    fireEvent.pointerUp(rail, { pointerId: 8, clientX: 150 })
    expect(onSeg).toHaveBeenCalledTimes(1)
    expect(onSeg).toHaveBeenCalledWith('c')
    expect(rail.dataset.dragging).toBeUndefined()
  })

  it('drags desktop Dialog via standalone CSS translate vars, ignores narrow mobile viewports, and keeps DropdownMenu non-instant', () => {
    const origWidth = window.innerWidth
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1280 })
    const onComplete = vi.fn()
    render(
      <>
        <Dialog open onOpenChange={() => {}} onOpenChangeComplete={onComplete} title="可拖拽窗" testId="unit-drag-dialog">
          <p>body</p>
        </Dialog>
        <DropdownMenu
          open
          testId="unit-dropdown"
          trigger={<button type="button">menu</button>}
          items={[
            {
              id: 'sub',
              type: 'submenu',
              label: '更多',
              items: [{ id: 'child', label: '子项' }],
            },
          ]}
        />
      </>,
    )

    const popup = screen.getByTestId('unit-drag-dialog')
    const header = screen.getByTestId('unit-drag-dialog-header')
    vi.spyOn(popup, 'getBoundingClientRect').mockReturnValue({
      left: 320, top: 180, right: 960, bottom: 520, width: 640, height: 340, x: 320, y: 180, toJSON: () => {},
    })
    fireEvent.pointerDown(header, { button: 0, pointerId: 11, clientX: 400, clientY: 200 })
    fireEvent.pointerMove(header, { pointerId: 11, clientX: 485, clientY: 255 })
    expect(popup.dataset.dragging).toBe('true')
    expect(popup.style.getPropertyValue('--dkf-dialog-drag-x')).toBe('85px')
    expect(popup.style.getPropertyValue('--dkf-dialog-drag-y')).toBe('55px')
    fireEvent.pointerUp(header, { pointerId: 11, clientX: 485, clientY: 255 })
    expect(popup.dataset.dragging).toBeUndefined()

    expect(screen.getByTestId('unit-dropdown').getAttribute('data-instant')).toBeNull()

    Object.defineProperty(window, 'innerWidth', { configurable: true, value: origWidth })
  })

  it('precompiles light/dark OKLab palette stylesheet in boot-script.ts with zero inline root style pollution', () => {
    const criticalCss = getCriticalBootCss()
    expect(criticalCss).toContain('#ffffff')
    expect(criticalCss).toContain('#141416')
    expect(criticalCss).toContain('color-scheme')
    expect(criticalCss).toContain(':where(svg:not([width]):not([height]):not([class]):not([style]))')

    localStorage.setItem(
      THEME_PREF_WEB_STORAGE_FULL_KEY,
      JSON.stringify({
        themeType: 'dark',
        paletteId: 'custom',
        customSeedHex: '#ffff00',
        acrylicEnabled: false,
        reducedMotion: true,
        coloredDock: true,
      }),
    )

    document.documentElement.removeAttribute('style')
    document.head.querySelector('style[data-dkf-palette="true"]')?.remove()

    // Execute inline boot script directly in the test DOM
    new Function(getThemeBootInlineScript())()

    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(document.documentElement.dataset.seed).toBe('#ffff00')
    expect(document.documentElement.dataset.acrylic).toBe('off')
    expect(document.documentElement.dataset.reducedMotion).toBe('true')
    expect(document.documentElement.dataset.coloredDock).toBe('true')
    expect(document.documentElement.style.length).toBe(0)

    const sheet = document.head.querySelector('style[data-dkf-palette="true"]')
    expect(sheet).not.toBeNull()
    expect(sheet?.getAttribute('data-dkf-palette-seed')).toBe('#ffff00')
    expect(sheet?.textContent).toContain('--dkf-bg:#ffffff;')
    expect(sheet?.textContent).toContain('--dkf-bg:#141416;')
    expect(sheet?.textContent).toContain('--dkf-on-accent:#18181b;')

    localStorage.removeItem(THEME_PREF_WEB_STORAGE_FULL_KEY)
    delete document.documentElement.dataset.acrylic
    delete document.documentElement.dataset.reducedMotion
    delete document.documentElement.dataset.coloredDock
    applyDerivedThemeToElement(document.documentElement, '#f06e8e', false)
  })

  it('handles StageBootVeil initial bypass, calm dwell, optical [data-ending-style] exit, and unmount', () => {
    vi.useFakeTimers()
    const onRevealComplete = vi.fn()

    const { rerender } = render(
      <StageBootVeil ready={true} testId="unit-veil-bypass" onRevealComplete={onRevealComplete} />,
    )
    expect(screen.queryByTestId('unit-veil-bypass')).toBeNull()

    rerender(
      <StageBootVeil
        ready={false}
        minDwellMs={220}
        exitDurationMs={180}
        testId="unit-veil-live"
        onRevealComplete={onRevealComplete}
      />,
    )
    expect(screen.getByTestId('unit-veil-live')).toBeTruthy()
    expect(screen.getByTestId('unit-veil-live').hasAttribute('data-ending-style')).toBe(false)

    // Ready after 60ms -> must still dwell until 220ms before entering ending-style
    act(() => {
      vi.advanceTimersByTime(60)
    })
    rerender(
      <StageBootVeil
        ready={true}
        minDwellMs={220}
        exitDurationMs={180}
        testId="unit-veil-live"
        onRevealComplete={onRevealComplete}
      />,
    )
    expect(screen.getByTestId('unit-veil-live').hasAttribute('data-ending-style')).toBe(false)

    act(() => {
      vi.advanceTimersByTime(170)
    })
    expect(screen.getByTestId('unit-veil-live').hasAttribute('data-ending-style')).toBe(true)

    act(() => {
      vi.advanceTimersByTime(190)
    })
    expect(screen.queryByTestId('unit-veil-live')).toBeNull()
    expect(onRevealComplete).toHaveBeenCalledTimes(1)
  })

  it('coordinates AsyncStage fast suppression, slow skeleton -> handoff -> ready, SWR keep-alive, and multi-genre skeletons', () => {
    vi.useFakeTimers()

    const renderStage = (loading: boolean, hasData: boolean) => (
      <div>
        <SkeletonSpotlightStage testId="unit-skel-spotlight" />
        <SkeletonMediaTheaterStage testId="unit-skel-theater" />
        <SkeletonCreatorHero testId="unit-skel-creator" />
        <SkeletonCommentThread replies={2} testId="unit-skel-comments" />
        <SkeletonFormPanel fields={2} testId="unit-skel-form" />
        <AsyncStage
          loading={loading}
          hasData={hasData}
          delayMs={120}
          minDwellMs={260}
          testId="unit-async"
          skeleton={<div data-testid="unit-async-skel-inner">Skel</div>}
        >
          <div data-testid="unit-async-live">Live Content</div>
        </AsyncStage>
      </div>
    )

    const { rerender } = render(renderStage(true, false))

    expect(screen.getByTestId('unit-skel-spotlight')).toBeTruthy()
    expect(screen.getByTestId('unit-skel-theater')).toBeTruthy()
    expect(screen.getByTestId('unit-skel-creator')).toBeTruthy()
    expect(screen.getByTestId('unit-skel-comments')).toBeTruthy()
    expect(screen.getByTestId('unit-skel-form')).toBeTruthy()

    // Fast cold load (<120ms): phase stays idle, zero skeleton rendered
    act(() => {
      vi.advanceTimersByTime(60)
    })
    expect(screen.getByTestId('unit-async').dataset.asyncPhase).toBe('idle')
    expect(screen.queryByTestId('unit-async-skeleton')).toBeNull()

    // Cross 120ms -> skeleton appears
    act(() => {
      vi.advanceTimersByTime(70)
    })
    expect(screen.getByTestId('unit-async').dataset.asyncPhase).toBe('skeleton')
    expect(screen.getByTestId('unit-async-skeleton')).toBeTruthy()

    // Settle after dwell -> enters handoff with both exiting skeleton and live content overlapped
    act(() => {
      vi.advanceTimersByTime(300)
    })
    rerender(renderStage(false, true))
    expect(screen.getByTestId('unit-async').dataset.asyncPhase).toBe('handoff')
    expect(screen.getByTestId('unit-async-skeleton-exiting')).toBeTruthy()
    expect(screen.getByTestId('unit-async-live')).toBeTruthy()

    // Handoff settles to ready
    act(() => {
      vi.advanceTimersByTime(240)
    })
    expect(screen.getByTestId('unit-async').dataset.asyncPhase).toBe('ready')
    expect(screen.queryByTestId('unit-async-skeleton-exiting')).toBeNull()

    // SWR refresh (loading=true, hasData=true) preserves live content and never flashes skeleton
    rerender(renderStage(true, true))
    act(() => {
      vi.advanceTimersByTime(200)
    })
    expect(screen.getByTestId('unit-async').dataset.asyncPhase).toBe('ready')
    expect(screen.getByTestId('unit-async').dataset.refreshing).toBe('true')
    expect(screen.getByTestId('unit-async-refresh-bar')).toBeTruthy()
    expect(screen.getByTestId('unit-async-live')).toBeTruthy()
    expect(screen.queryByTestId('unit-async-skeleton')).toBeNull()
  })

  it('handles MediaImage cached instant fast-path, container-scoped placeholderColor, and decode() gate', async () => {
    clearKnownDecodedImageCache()
    const decodeSpy = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(HTMLImageElement.prototype, 'decode', {
      configurable: true,
      value: decodeSpy,
    })

    const { rerender } = render(
      <MediaImage
        src="https://cdn.example.invalid/work-1.png"
        alt="Artwork"
        placeholderColor="#00ff44"
        testId="unit-media"
      />,
    )
    const box = screen.getByTestId('unit-media')
    expect(box.style.getPropertyValue('--dkf-media-placeholder-bg')).not.toBe('')
    expect(document.documentElement.style.getPropertyValue('--dkf-bg')).toBe('')

    const img = box.querySelector('img')!
    fireEvent.load(img)
    await waitFor(() => {
      expect(box.dataset.state).toBe('loaded')
    })
    expect(decodeSpy).toHaveBeenCalled()

    // Remounting same decoded src reveals synchronously with data-reveal="instant"
    rerender(
      <MediaImage
        key="remount"
        src="https://cdn.example.invalid/work-1.png"
        alt="Artwork"
        testId="unit-media"
      />,
    )
    const remounted = screen.getByTestId('unit-media')
    expect(remounted.dataset.state).toBe('loaded')
    expect(remounted.dataset.reveal).toBe('instant')
  })

  it('dedupes createLazyPreloadable, retries after failure, and warms on useIntentPreload hover/focus', async () => {
    let calls = 0
    const lazyMod = createLazyPreloadable(async () => {
      calls += 1
      if (calls === 1) throw new Error('transient network drop')
      return { default: () => <span>Loaded</span> }
    })

    await expect(lazyMod.preload()).rejects.toThrow('transient network drop')
    expect(lazyMod.getStatus()).toBe('error')

    // Second call retries cleanly after error cache reset and deduplicates concurrent callers
    const [r1, r2] = await Promise.all([lazyMod.preload(), lazyMod.preload()])
    expect(r1).toBeUndefined()
    expect(r2).toBeUndefined()
    expect(calls).toBe(2)
    expect(lazyMod.isLoaded()).toBe(true)

    const onWarm = vi.fn().mockResolvedValue(undefined)
    function IntentProbe() {
      const intent = useIntentPreload(onWarm)
      return (
        <button type="button" data-testid="unit-intent-btn" {...intent.handlers}>
          {intent.status}
        </button>
      )
    }

    render(<IntentProbe />)
    const btn = screen.getByTestId('unit-intent-btn')
    fireEvent.pointerEnter(btn)
    await waitFor(() => expect(btn.textContent).toBe('ready'))
    fireEvent.focus(btn)
    expect(onWarm).toHaveBeenCalledTimes(1)
  })

  it('renders InfiniteFeedFooter states, 5-variant EmptyState with onClearFilters, and isolates crashes in SectionErrorBoundary', () => {
    const onRetry = vi.fn()
    const onClear = vi.fn()
    const { rerender } = render(
      <div>
        <InfiniteFeedFooter status="error" autoLoad={false} onLoadMore={() => {}} onRetry={onRetry} testId="unit-feed-footer" />
        <EmptyState variant="search" title="无匹配" onClearFilters={onClear} testId="unit-empty" />
      </div>,
    )
    fireEvent.click(screen.getByTestId('unit-feed-footer-retry'))
    expect(onRetry).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByTestId('unit-empty-clear-filters'))
    expect(onClear).toHaveBeenCalledTimes(1)

    rerender(<InfiniteFeedFooter status="end" autoLoad={false} onLoadMore={() => {}} testId="unit-feed-footer" />)
    expect(screen.getByTestId('unit-feed-footer').dataset.feedStatus).toBe('end')

    const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    const onChunk = vi.fn().mockReturnValue(false)
    let mode: 'healthy' | 'runtime' | 'chunk' = 'runtime'

    function Boom() {
      if (mode === 'runtime') throw new Error('SecretInternalStackLine')
      if (mode === 'chunk') throw new TypeError('Failed to fetch dynamically imported module: /a.js')
      return <span data-testid="unit-recovered">Healthy</span>
    }

    const { rerender: rerenderErr } = render(
      <SectionErrorBoundary
        compact
        testId="unit-eb"
        onChunkError={onChunk}
        onReset={() => {
          mode = 'healthy'
        }}
      >
        <Boom />
      </SectionErrorBoundary>,
    )
    const fallback = screen.getByTestId('unit-eb')
    expect(fallback.textContent).not.toContain('SecretInternalStackLine')
    fireEvent.click(screen.getByTestId('unit-eb-retry'))
    expect(screen.getByTestId('unit-recovered')).toBeTruthy()

    mode = 'chunk'
    rerenderErr(
      <SectionErrorBoundary compact testId="unit-eb" onChunkError={onChunk} resetKeys={[mode]}>
        <Boom />
      </SectionErrorBoundary>,
    )
    expect(onChunk).toHaveBeenCalledTimes(1)
    consoleSpy.mockRestore()
  })

  it('scopes critical boot SVG cap away from classed fluid artwork and prevents Segmented/Slider zombie drags', () => {
    const criticalCss = getCriticalBootCss()
    expect(criticalCss).toContain(':where(svg:not([width]):not([height]):not([class]):not([style]))')

    const { container: artContainer } = render(<CoverSceneArt scene="summer-sea" />)
    const artSvg = artContainer.querySelector('svg')
    expect(artSvg?.classList.contains('dkf-cover-scene-art')).toBe(true)

    // Segmented: pressing inactive right tab must NEVER start drag session or shift thumb;
    // pressing active thumb with buttons=1 then re-entering with buttons=0 must self-heal cleanly
    const onSeg = vi.fn()
    render(
      <Segmented<'left' | 'right'>
        ariaLabel="zombie-guard-seg"
        value="left"
        onValueChange={onSeg}
        testId="unit-zombie-seg"
        options={[
          { id: 'left', label: '一体式浮层' },
          { id: 'right', label: '独立分卡' },
        ]}
      />,
    )
    const rail = screen.getByTestId('unit-zombie-seg')
    const btnLeft = screen.getByTestId('unit-zombie-seg-left')
    const btnRight = screen.getByTestId('unit-zombie-seg-right')
    vi.spyOn(rail, 'getBoundingClientRect').mockReturnValue({
      left: 0, top: 0, right: 166, bottom: 38, width: 166, height: 38, x: 0, y: 0, toJSON: () => {},
    })
    vi.spyOn(btnLeft, 'getBoundingClientRect').mockReturnValue({
      left: 3, top: 3, right: 83, bottom: 35, width: 80, height: 32, x: 3, y: 3, toJSON: () => {},
    })
    vi.spyOn(btnRight, 'getBoundingClientRect').mockReturnValue({
      left: 83, top: 3, right: 163, bottom: 35, width: 80, height: 32, x: 83, y: 3, toJSON: () => {},
    })

    // 1. Press right (inactive) button + jitter mouse -> must NOT enter dragging state
    fireEvent.pointerDown(btnRight, { button: 0, buttons: 1, pointerId: 21, clientX: 120, pointerType: 'mouse' })
    fireEvent.pointerMove(rail, { buttons: 1, pointerId: 21, clientX: 100, pointerType: 'mouse' })
    expect(rail.dataset.dragging).toBeUndefined()
    expect(rail.dataset.pressedActive).toBeUndefined()

    // 2. Press left (active) button with buttons=1, simulate release outside without pointerup, re-enter with buttons=0 -> self-heals!
    fireEvent.pointerDown(btnLeft, { button: 0, buttons: 1, pointerId: 22, clientX: 40, pointerType: 'mouse' })
    expect(rail.dataset.pressedActive).toBe('true')
    fireEvent.pointerMove(rail, { buttons: 0, pointerId: 22, clientX: 130, pointerType: 'mouse' })
    expect(rail.dataset.dragging).toBeUndefined()
    expect(rail.dataset.pressedActive).toBeUndefined()
    expect(onSeg).not.toHaveBeenCalled()

    // 3. Slider: pressing on control then releasing on window cleanly clears dragging bubble
    const onSlider = vi.fn()
    render(<Slider value={50} onValueChange={onSlider} ariaLabel="global-release-slider" testId="unit-slider-rel" />)
    const sliderControl = screen.getByTestId('unit-slider-rel').querySelector('.dkf-slider__control')!
    fireEvent.pointerDown(sliderControl, { button: 0, buttons: 1, pointerId: 23, clientX: 50, pointerType: 'mouse' })
    expect(screen.getByTestId('unit-slider-rel').querySelector('.dkf-slider__bubble')).toBeTruthy()
    fireEvent.pointerUp(window, { pointerId: 23 })
    expect(screen.getByTestId('unit-slider-rel').querySelector('.dkf-slider__bubble')).toBeNull()
  })

  it('supports PillSwitcher keyboard navigation, non-occluding KIRAKIRA loading Buttons, and multi-part/custom AnimatedIcon', () => {
    const onPill = vi.fn()
    render(
      <PillSwitcher<'a' | 'b' | 'c'>
        ariaLabel="mode-pills"
        value="a"
        onValueChange={onPill}
        testId="unit-pills"
        options={[
          { id: 'a', label: 'Alpha' },
          { id: 'b', label: 'Beta' },
          { id: 'c', label: 'Gamma' },
        ]}
      />,
    )
    const pillGroup = screen.getByTestId('unit-pills')
    fireEvent.keyDown(pillGroup, { key: 'ArrowRight' })
    expect(onPill).toHaveBeenCalledWith('b')
    fireEvent.keyDown(pillGroup, { key: 'End' })
    expect(onPill).toHaveBeenCalledWith('c')

    // Multi-style sliding Segmented variants: recessed uses dual-layer clip-path overlay,
    // while surface / soft / glass slide clean ceramic/tinted/acrylic thumbs directly behind items
    render(
      <div>
        <Segmented variant="recessed" ariaLabel="seg-rec" value="a" onValueChange={() => {}} testId="unit-seg-recessed" options={[{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }]} />
        <Segmented variant="surface" ariaLabel="seg-surf" value="a" onValueChange={() => {}} testId="unit-seg-surface" options={[{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }]} />
        <Segmented variant="soft" ariaLabel="seg-soft" value="a" onValueChange={() => {}} testId="unit-seg-soft" options={[{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }]} />
        <Segmented variant="glass" ariaLabel="seg-glass" value="a" onValueChange={() => {}} testId="unit-seg-glass" options={[{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }]} />
      </div>,
    )
    expect(screen.getByTestId('unit-seg-recessed').querySelector('.dkf-segmented__overlay')).toBeTruthy()
    expect(screen.getByTestId('unit-seg-surface').getAttribute('data-variant')).toBe('surface')
    expect(screen.getByTestId('unit-seg-surface').querySelector('.dkf-segmented__overlay')).toBeNull()
    expect(screen.getByTestId('unit-seg-soft').getAttribute('data-variant')).toBe('soft')
    expect(screen.getByTestId('unit-seg-glass').classList.contains('dkf-acrylic')).toBe(true)

    const onClickBusy = vi.fn()
    render(
      <div>
        <Button variant="primary" loading onClick={onClickBusy} testId="unit-btn-loading-active">
          加载中的按钮
        </Button>
        <Button variant="primary" loading disabled testId="unit-btn-loading-disabled">
          加载中的禁用按钮
        </Button>
      </div>,
    )
    const activeLoading = screen.getByTestId('unit-btn-loading-active') as HTMLButtonElement
    const disabledLoading = screen.getByTestId('unit-btn-loading-disabled') as HTMLButtonElement
    expect(activeLoading.disabled).toBe(false)
    expect(activeLoading.getAttribute('aria-busy')).toBe('true')
    expect(activeLoading.dataset.loading).toBe('true')
    expect(activeLoading.querySelector('.dkf-btn__label')?.className).not.toContain('hidden')
    expect(activeLoading.querySelector('.dkf-btn__loading-bar')).toBeTruthy()
    fireEvent.click(activeLoading)
    expect(onClickBusy).not.toHaveBeenCalled()

    expect(disabledLoading.disabled).toBe(true)
    expect(disabledLoading.dataset.loading).toBe('true')
    expect(disabledLoading.querySelector('.dkf-btn__loading-bar')).toBeTruthy()

    const { rerender } = render(
      <AnimatedIcon name="compass" size={20} pulse={0} testId="unit-ico-compass" />,
    )
    expect(screen.getByTestId('unit-ico-compass').querySelector('[data-part="needle"]')).toBeTruthy()
    rerender(<AnimatedIcon name="compass" size={20} pulse={1} testId="unit-ico-compass" />)
    expect(screen.getByTestId('unit-ico-compass').dataset.pulseParity).toBe('odd')

    render(
      <AnimatedIcon name="custom" customMotion="pendulum" motionVars={{ rotateDeg: -20 }} testId="unit-ico-custom">
        <svg width={20} height={20} viewBox="0 0 24 24">
          <path data-part="primary" d="M12 2L14 12L12 22Z" />
        </svg>
      </AnimatedIcon>,
    )
    const customIco = screen.getByTestId('unit-ico-custom')
    expect(customIco.dataset.customMotion).toBe('pendulum')
    expect(customIco.style.getPropertyValue('--dkf-icon-rotate')).toBe('-20deg')
  })

  it('guards HoldButton settle/disable races, TagInput maxTags focus reset, CollapsibleRegion wrapper freeze, StageTransition 0ms mount, FluidCollection bypass, and ToastStack plain/synced queues', async () => {
    vi.useFakeTimers()
    const onHold = vi.fn()
    const { rerender: rerenderHold } = render(
      <HoldButton holdDurationMs={400} disabled={false} onHoldComplete={onHold} testId="race-hold">
        Hold
      </HoldButton>,
    )
    const holdBtn = screen.getByTestId('race-hold')
    // Start hold then disable mid-hold -> must abort and never fire onHoldComplete
    fireEvent.pointerDown(holdBtn, { button: 0, pointerId: 1 })
    act(() => {
      vi.advanceTimersByTime(200)
    })
    rerenderHold(
      <HoldButton holdDurationMs={400} disabled={true} onHoldComplete={onHold} testId="race-hold">
        Hold
      </HoldButton>,
    )
    act(() => {
      vi.advanceTimersByTime(400)
    })
    expect(onHold).not.toHaveBeenCalled()

    // Re-enable, complete hold, immediately re-hold within 650ms settle window -> phase stays holding without stray idle reset
    rerenderHold(
      <HoldButton holdDurationMs={400} disabled={false} onHoldComplete={onHold} testId="race-hold">
        Hold
      </HoldButton>,
    )
    fireEvent.pointerDown(holdBtn, { button: 0, pointerId: 2 })
    act(() => {
      vi.advanceTimersByTime(420)
    })
    expect(onHold).toHaveBeenCalledTimes(1)
    fireEvent.pointerUp(holdBtn, { pointerId: 2 })
    fireEvent.pointerDown(holdBtn, { button: 0, pointerId: 3 })
    act(() => {
      vi.advanceTimersByTime(250)
    })
    expect(holdBtn.dataset.holdPhase).toBe('holding')
    fireEvent.pointerUp(holdBtn, { pointerId: 3 })

    // CollapsibleRegion preserves previous text even when closing with a non-null empty wrapper element
    const { rerender: rerenderCol } = render(
      <CollapsibleRegion open={true} testId="wrap-collapse">
        <span>Keep me while collapsing</span>
      </CollapsibleRegion>,
    )
    rerenderCol(
      <CollapsibleRegion open={false} testId="wrap-collapse">
        <span />
      </CollapsibleRegion>,
    )
    expect(screen.getByTestId('wrap-collapse').textContent).toContain('Keep me while collapsing')

    // StageTransition renders silently at 0ms on initial mount then animates on key change
    const { rerender: rerenderStage } = render(
      <StageTransition stageKey="k1">
        <div data-testid="st-body">First</div>
      </StageTransition>,
    )
    expect(screen.getByTestId('st-body').parentElement?.dataset.initial).toBe('true')
    rerenderStage(
      <StageTransition stageKey="k2">
        <div data-testid="st-body">Second</div>
      </StageTransition>,
    )
    expect(screen.getByTestId('st-body').parentElement?.dataset.initial).toBeUndefined()

    // FluidCollection respects runtime shouldBypassViewTransition
    render(
      <DesignSystemProvider runtime={{ shouldBypassViewTransition: () => true }}>
        <FluidCollection scopeId="bypass-test">
          <FluidItem itemKey="a" index={0}>
            <div data-testid="fluid-bypass-item">Bypassed</div>
          </FluidItem>
        </FluidCollection>
      </DesignSystemProvider>,
    )
    expect(screen.getByTestId('fluid-bypass-item').textContent).toBe('Bypassed')

    // TagInput clears focused when reaching maxTags so deleting a tag later does not pop up ghost suggestions
    function TagMaxHarness() {
      const [tags, setTags] = useState<string[]>(['one'])
      return (
        <TagInput
          tags={tags}
          onTagsChange={setTags}
          maxTags={2}
          suggestions={['two', 'three']}
          testId="max-tag-input"
        />
      )
    }
    render(<TagMaxHarness />)
    const entry = screen.getByTestId('max-tag-input-entry')
    fireEvent.focus(entry)
    fireEvent.change(entry, { target: { value: 'two' } })
    fireEvent.keyDown(entry, { key: 'Enter' })
    // Let Base UI exit transition settle while at maxTags=2
    act(() => {
      vi.advanceTimersByTime(300)
    })
    // Now at maxTags=2, input unmounts; removing a tag must NOT pop up suggestions while unfocused
    const removeBtns = screen.getByTestId('max-tag-input').querySelectorAll('.dkf-tag__remove')
    fireEvent.click(removeBtns[0]!)
    const suggestionsEl = screen.queryByTestId('max-tag-input-suggestions')
    expect(suggestionsEl === null || suggestionsEl.hasAttribute('data-closed')).toBe(true)

    // ToastStack supports plain ToastItem[] and useToastQueue syncs updateToast / promiseToast
    vi.useRealTimers()
    const onDismiss = vi.fn()
    render(
      <ToastStack
        items={[
          {
            id: 'plain-1',
            message: 'Plain array toast',
            tone: 'success',
            durationMs: 0,
            phase: 'open',
          },
        ]}
        onDismiss={onDismiss}
      />,
    )
    await waitFor(() => expect(screen.getByText('Plain array toast')).toBeTruthy())

    function SyncToastHarness() {
      const q = useToastQueue()
      return (
        <div>
          <button
            type="button"
            data-testid="sync-toast-trigger"
            onClick={() => {
              const id = q.pushToast('initial', 'info', { durationMs: 0 })
              q.updateToast(id, 'updated-msg', 'success', { durationMs: 0 })
            }}
          >
            go
          </button>
          <span data-testid="sync-toast-count">{q.items.map(i => `${i.tone}:${i.message}`).join(',')}</span>
          <ToastStack manager={q.manager} />
        </div>
      )
    }
    render(<SyncToastHarness />)
    fireEvent.click(screen.getByTestId('sync-toast-trigger'))
    expect(screen.getByTestId('sync-toast-count').textContent).toBe('success:updated-msg')
  })
})
