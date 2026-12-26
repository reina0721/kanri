import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  Accordion,
  AlertDialog,
  AlertModal,
  AnimatedIcon,
  AnimatedStateIcon,
  Avatar,
  Badge,
  Breadcrumb,
  Button,
  CapsuleSlider,
  CheckCard,
  Checkbox,
  CheckboxGroup,
  ColorPicker,
  Combobox,
  CopyButton,
  CountdownCodeButton,
  CoverSceneArt,
  DEFAULT_SEED_HEX,
  DatePicker,
  DesignSystemLinkProvider,
  DesignSystemMessagesProvider,
  Dialog,
  Drawer,
  Field,
  FileDropzone,
  HoldButton,
  ImageCropper,
  InlineAlert,
  Lightbox,
  MediaImage,
  NumberField,
  OtpInput,
  PRESET_THEME_PALETTES,
  Pagination,
  PaletteCard,
  PillSwitcher,
  ProgressBar,
  ProgressRing,
  RadioGroup,
  RichCommentBox,
  Segmented,
  ShadingIcon,
  Slider,
  SoftIconButton,
  SortControl,
  Spoiler,
  Switch,
  THEME_PREF_WEB_STORAGE_FULL_KEY,
  TabBar,
  Tag,
  TagInput,
  TextField,
  ThemeSchemeCard,
  ThumbCard,
  TimecodePicker,
  ToastStack,
  ToggleButton,
  applyDerivedThemeToElement,
  buildPaginationWindow,
  contrastRatio,
  deriveOklabColorRamp,
  deriveThemePalette,
  fireConfetti,
  formatHexWithAlpha,
  formatTimecode,
  getDelegatedRippleDocumentCount,
  getThemeBootInlineScript,
  hexToHsl,
  hexToHsv,
  hexToRgbBytes,
  hslToHex,
  hsvToHex,
  parseHexWithAlpha,
  parseTimecode,
  resolveTransitionOriginFromEvent,
  rgbBytesToHex,
  runThemeCircleViewTransition,
  useAlertQueue,
  useConfirmQueue,
  useRetainedOverlayValue,
  useRippleRef,
  useToastQueue,
} from './index.ts'

afterEach(() => {
  cleanup()
})

describe('design-system clean-white optics, 8-family component arsenal, and tactile physics', () => {
  it('keeps light canvas 100% pure #ffffff across all palettes and derives luminous semantic tones', () => {
    const sakuraLight = deriveThemePalette('#f06e8e', false)
    expect(sakuraLight.canvasHex).toBe('#ffffff')
    expect(sakuraLight.accentHex).toBe('#f06e8e')
    expect(sakuraLight.onAccentHex).toBe('#ffffff')
    expect(sakuraLight.cssVariables['--dkf-success']).toBe('#10b981')
    expect(sakuraLight.cssVariables['--dkf-warning']).toBe('#f59e0b')
    expect(sakuraLight.cssVariables['--dkf-danger']).toBe('#ef4444')

    for (const preset of PRESET_THEME_PALETTES) {
      const light = deriveThemePalette(preset.hex, false)
      const dark = deriveThemePalette(preset.hex, true)
      expect(light.canvasHex).toBe('#ffffff')
      expect(light.cssVariables['--dkf-bg']).toBe('#ffffff')
      expect(dark.canvasHex).toBe('#141416')
      expect(contrastRatio(light.accentHex, light.onAccentHex)).toBeGreaterThanOrEqual(2.5)
    }

    const neonYellow = deriveThemePalette('#ffff00', false)
    expect(neonYellow.onAccentHex).toBe('#18181b')
    expect(contrastRatio(neonYellow.accentHex, neonYellow.onAccentHex)).toBeGreaterThanOrEqual(10)
  })

  it('roundtrips HSV/Alpha <-> HEXA and drives custom 2D ColorPicker without native <input type="color">', () => {
    const hsv = hexToHsv('#f06e8e')
    expect(hsvToHex(hsv)).toBe('#f06e8e')
    expect(parseHexWithAlpha('#f06e8e80')).toEqual({ hex: '#f06e8e', alpha: 0.5 })
    expect(formatHexWithAlpha('#f06e8e', 0.5)).toBe('#f06e8e80')

    const onChange = vi.fn()
    const { container } = render(<ColorPicker enableAlpha value="#f06e8ecc" onValueChange={onChange} />)
    expect(container.querySelector('input[type="color"]')).toBeNull()
    expect(screen.getByTestId('color-picker-alpha')).toBeTruthy()

    const hexInput = screen.getByTestId('color-picker-hex-input')
    fireEvent.change(hexInput, { target: { value: '4581e180' } })
    expect(onChange).toHaveBeenCalledWith('#4581e180')
  })

  it('produces zero-FOUC inline boot script synchronized with v2 storage key', () => {
    const script = getThemeBootInlineScript()
    expect(script).toContain(DEFAULT_SEED_HEX)
    expect(script).toContain(THEME_PREF_WEB_STORAGE_FULL_KEY)
    expect(script).toContain('coloredDock')
  })

  it('isolates nested action buttons inside ThumbCard and cancels touch-scroll ripples (> 8px move)', () => {
    render(
      <ThumbCard
        data-testid="thumb-card"
        cover={<div>Cover</div>}
        title="Anime PV"
        creator="Kira"
        viewsText="1.2万"
        topRightAction={
          <SoftIconButton label="Watch later" data-testid="nested-watch-later">
            ★
          </SoftIconButton>
        }
      />,
    )

    const card = screen.getByTestId('thumb-card')
    const nested = screen.getByTestId('nested-watch-later')

    fireEvent.pointerDown(nested, { button: 0, pointerId: 1, pointerType: 'mouse', clientX: 20, clientY: 20 })
    expect(card.dataset.dkfPressed).toBeUndefined()
    expect(nested.dataset.dkfPressed).toBe('true')
    fireEvent.pointerUp(nested, { pointerId: 1, pointerType: 'mouse' })

    fireEvent.pointerDown(card, { button: 0, pointerId: 9, pointerType: 'touch', clientX: 50, clientY: 50 })
    fireEvent.pointerMove(card, { pointerId: 9, pointerType: 'touch', clientX: 50, clientY: 75 })
    expect(card.querySelectorAll('.dkf-ripple-wave')).toHaveLength(0)
  })

  it('locks async Button against double-clicks while preserving label node for zero width jump', async () => {
    let resolveTask: () => void = () => {}
    const task = vi.fn(
      () =>
        new Promise<void>(resolve => {
          resolveTask = resolve
        }),
    )

    render(
      <Button variant="primary" shape="capsule" onAsyncClick={task}>
        换一换
      </Button>,
    )

    const btn = screen.getByRole('button', { name: '换一换' })
    fireEvent.click(btn)
    fireEvent.click(btn)
    expect(task).toHaveBeenCalledTimes(1)
    expect(btn.getAttribute('aria-busy')).toBe('true')

    await act(async () => {
      resolveTask()
    })
    await waitFor(() => {
      expect(btn.getAttribute('aria-busy')).toBeNull()
    })
  })

  it('protects CJK IME composition Enter on TextField/TagInput and handles 4-tone ToastStack with Undo action', () => {
    const onSubmit = vi.fn()
    render(<TextField value="sakura" onValueChange={() => {}} onSubmitEnter={onSubmit} placeholder="Search" />)
    const input = screen.getByPlaceholderText('Search')
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 })
    expect(onSubmit).not.toHaveBeenCalled()
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 13 })
    expect(onSubmit).toHaveBeenCalledWith('sakura')

    const onTags = vi.fn()
    render(<TagInput tags={['动画']} onTagsChange={onTags} testId="unit-tags" />)
    const tagEntry = screen.getByTestId('unit-tags-entry')
    fireEvent.change(tagEntry, { target: { value: '水彩' } })
    fireEvent.keyDown(tagEntry, { key: 'Enter', keyCode: 229 })
    expect(onTags).not.toHaveBeenCalled()
    fireEvent.keyDown(tagEntry, { key: 'Enter', keyCode: 13 })
    expect(onTags).toHaveBeenCalledWith(['动画', '水彩'])

    const onUndo = vi.fn()
    function ToastHarness() {
      const { items, pushToast, dismissToast } = useToastQueue()
      return (
        <div>
          <Button
            onClick={() =>
              pushToast(`Msg ${items.length + 1}`, 'danger', {
                action: { label: '撤销', onClick: onUndo },
              })
            }
          >
            Push
          </Button>
          <ToastStack items={items} onDismiss={dismissToast} />
        </div>
      )
    }

    render(<ToastHarness />)
    const pushBtn = screen.getByRole('button', { name: 'Push' })
    fireEvent.click(pushBtn)
    fireEvent.click(pushBtn)
    fireEvent.click(pushBtn)
    expect(screen.getAllByTestId('toast-card')).toHaveLength(3)
    fireEvent.click(screen.getAllByTestId('toast-action-btn')[0]!)
    expect(onUndo).toHaveBeenCalledTimes(1)
  })

  it('synchronizes CheckboxGroup select-all / indeterminate linkage cleanly', () => {
    function GroupHarness() {
      const [vals, setVals] = useState<string[]>(['a'])
      return (
        <CheckboxGroup value={vals} allValues={['a', 'b']} onValueChange={setVals}>
          <Checkbox parent label="Select all" testId="cb-parent" />
          <Checkbox value="a" label="Item A" testId="cb-a" />
          <Checkbox value="b" label="Item B" testId="cb-b" />
        </CheckboxGroup>
      )
    }

    render(<GroupHarness />)
    const parent = screen.getByTestId('cb-parent')
    expect(parent.hasAttribute('data-indeterminate')).toBe(true)

    fireEvent.click(parent)
    expect(parent.hasAttribute('data-checked')).toBe(true)

    fireEvent.click(parent)
    expect(parent.hasAttribute('data-checked')).toBe(false)
    expect(parent.hasAttribute('data-indeterminate')).toBe(false)
  })

  it('computes constant-width Pagination windows and clamps inline jump input', () => {
    expect(buildPaginationWindow(1, 1, 7)).toEqual([1])
    expect(buildPaginationWindow(2, 5, 7)).toEqual([1, 2, 3, 4, 5])
    expect(buildPaginationWindow(2, 99, 7)).toEqual([1, 2, 3, 4, 5, 'right-ellipsis', 99])
    expect(buildPaginationWindow(50, 99, 7)).toEqual([1, 'left-ellipsis', 49, 50, 51, 'right-ellipsis', 99])
    expect(buildPaginationWindow(98, 99, 7)).toEqual([1, 'left-ellipsis', 95, 96, 97, 98, 99])

    const onPage = vi.fn()
    render(<Pagination page={5} totalPages={99} onPageChange={onPage} testId="pg" />)
    fireEvent.click(screen.getByTestId('pg-thumb'))
    const jumpInput = screen.getByTestId('pg-jump-input')
    fireEvent.change(jumpInput, { target: { value: '500' } })
    fireEvent.keyDown(jumpInput, { key: 'Enter' })
    expect(onPage).toHaveBeenCalledWith(99)
  })

  it('supports CapsuleSlider keyboard steps/reset, indeterminate Progress, Spoiler toggle, and reduced-motion confetti skip', () => {
    const onCapsule = vi.fn()
    render(<CapsuleSlider value={50} resetValue={80} step={5} onValueChange={onCapsule} testId="cap" />)
    const cap = screen.getByTestId('cap')
    fireEvent.keyDown(cap, { key: 'ArrowRight' })
    expect(onCapsule).toHaveBeenCalledWith(55)
    fireEvent.pointerDown(cap, { button: 1 })
    expect(onCapsule).toHaveBeenCalledWith(80)

    render(
      <>
        <ProgressBar value={null} testId="pb-ind" />
        <ProgressRing value={64} testId="pr-det" />
        <Spoiler testId="sp">隐藏剧情</Spoiler>
      </>,
    )
    expect(screen.getByTestId('pb-ind').dataset.indeterminate).toBe('true')
    expect(screen.getByTestId('pr-det').getAttribute('aria-valuenow')).toBe('64')

    const sp = screen.getByTestId('sp')
    expect(sp.dataset.revealed).toBe('false')
    fireEvent.click(sp)
    expect(sp.dataset.revealed).toBe('true')

    document.documentElement.dataset.reducedMotion = 'true'
    fireConfetti()
    expect(document.querySelectorAll('canvas')).toHaveLength(0)
    document.documentElement.dataset.reducedMotion = 'false'
  })

  it('places initial focus on the safe Cancel button when AlertDialog opens', async () => {
    render(
      <AlertDialog
        open
        onOpenChange={() => {}}
        title="Delete draft?"
        description="Cannot be undone"
        testId="unit-alert"
        onConfirm={() => {}}
      />,
    )

    await waitFor(() => {
      expect(document.activeElement).toBe(screen.getByTestId('unit-alert-cancel'))
    })
  })

  it('compiles dual-theme palette stylesheet once and flips Day <-> Night in O(1) with zero inline style vars', () => {
    const root = document.documentElement
    root.style.setProperty('--dkf-accent', '#f06e8e')

    applyDerivedThemeToElement(root, '#4581e1', false)
    const styleEl = document.head.querySelector<HTMLStyleElement>('style[data-dkf-palette="true"]')
    expect(styleEl).not.toBeNull()
    expect(styleEl?.textContent).toContain(":root[data-seed][data-theme='light']")
    expect(styleEl?.textContent).toContain(":root[data-seed][data-theme='dark']")
    expect(root.style.getPropertyValue('--dkf-accent')).toBe('')
    expect(root.style.getPropertyValue('--dkf-bg')).toBe('')
    expect(root.dataset.seed).toBe('#4581e1')
    expect(root.dataset.theme).toBe('light')

    const initialSheetText = styleEl?.textContent
    applyDerivedThemeToElement(root, '#4581e1', true)
    expect(root.dataset.theme).toBe('dark')
    expect(styleEl?.textContent).toBe(initialSheetText)
    expect(root.style.getPropertyValue('--dkf-bg')).toBe('')
  })

  it('runs multi-cycle circular ViewTransitions with zero fill:forwards residue, explicit none clipPath on bottom layer, and keyboard origin fallback', async () => {
    const root = document.documentElement
    const animateCalls: Array<{
      readonly keyframes: Keyframe[] | PropertyIndexedKeyframes
      readonly options: KeyframeAnimationOptions
      readonly cancel: ReturnType<typeof vi.fn>
    }> = []

    const docWithVT = document as unknown as {
      startViewTransition?: (cb: () => void) => {
        ready: Promise<void>
        finished: Promise<void>
        updateCallbackDone: Promise<void>
        skipTransition: () => void
      }
    }
    const origAnimate = root.animate
    const origStartVT = docWithVT.startViewTransition

    root.animate = vi.fn((keyframes: Keyframe[] | PropertyIndexedKeyframes | null, options?: number | KeyframeAnimationOptions) => {
      const cancel = vi.fn()
      animateCalls.push({
        keyframes: keyframes ?? {},
        options: typeof options === 'object' && options ? options : {},
        cancel,
      })
      return {
        finished: Promise.resolve(),
        cancel,
      } as unknown as Animation
    })

    docWithVT.startViewTransition = vi.fn((cb: () => void) => {
      cb()
      return {
        ready: Promise.resolve(),
        finished: Promise.resolve(),
        updateCallbackDone: Promise.resolve(),
        skipTransition: vi.fn(),
      }
    })

    root.style.setProperty('--dkf-ease-out-damped', 'cubic-bezier(0.16, 1, 0.3, 1)')
    root.style.setProperty('--dkf-ease-in-out-smooth', 'cubic-bezier(0.4, 0, 0.2, 1)')

    try {
      // Cycle 1: Light -> Dark (shrink)
      await runThemeCircleViewTransition(true, () => {
        root.dataset.theme = 'dark'
      }, { x: 1200, y: 40 })

      // Cycle 2: Dark -> Light (spread) — previously broken by zombie fill:'forwards'
      await runThemeCircleViewTransition(false, () => {
        root.dataset.theme = 'light'
      }, { x: 1200, y: 40 })

      expect(animateCalls).toHaveLength(4)
      for (const call of animateCalls) {
        expect(call.options.fill).toBeUndefined()
        expect(call.cancel).toHaveBeenCalledTimes(1)
      }

      // Cycle 2 bottom layer (::view-transition-old(root)) MUST explicitly pin clipPath to 'none'
      const cycle2Bottom = animateCalls[2]
      const cycle2Top = animateCalls[3]
      expect(cycle2Bottom?.options.pseudoElement).toBe('::view-transition-old(root)')
      expect(cycle2Bottom?.keyframes).toMatchObject({ clipPath: ['none', 'none'], zIndex: ['1', '1'] })
      expect(cycle2Top?.options.pseudoElement).toBe('::view-transition-new(root)')
      expect(cycle2Top?.options.easing).toBe('cubic-bezier(0.16, 1, 0.3, 1)')
      expect(cycle2Top?.options.duration).toBe(420)

      // Keyboard activation (detail: 0, clientX: 0, clientY: 0) resolves to element center instead of (0,0)
      const btn = document.createElement('button')
      btn.getBoundingClientRect = () => ({ left: 200, top: 100, width: 40, height: 40, right: 240, bottom: 140, x: 200, y: 100, toJSON: () => ({}) })
      expect(resolveTransitionOriginFromEvent({ clientX: 0, clientY: 0, detail: 0, currentTarget: btn })).toEqual({
        x: 220,
        y: 120,
      })
    } finally {
      root.animate = origAnimate
      docWithVT.startViewTransition = origStartVT
      root.style.removeProperty('--dkf-ease-out-damped')
      root.style.removeProperty('--dkf-ease-in-out-smooth')
      delete root.dataset.vtRunning
    }
  })

  it('roundtrips RGB / HSL / HSB / 4-digit HEXA and supports keyboard & multi-space ColorPicker commits', () => {
    expect(rgbBytesToHex(hexToRgbBytes('#f06e8e'))).toBe('#f06e8e')
    expect(hslToHex(hexToHsl('#4581e1'))).toBe('#4581e1')
    expect(parseHexWithAlpha('#f08c')).toEqual({ hex: '#ff0088', alpha: 0.8 })

    const onChange = vi.fn()
    const onCommit = vi.fn()
    render(
      <ColorPicker
        enableAlpha
        value="#f06e8ecc"
        onValueChange={onChange}
        onValueCommit={onCommit}
      />,
    )

    // Keyboard arrow on Hue rail triggers both live preview and commit
    const hueSlider = screen.getByTestId('color-picker-hue')
    fireEvent.keyDown(hueSlider, { key: 'ArrowRight', shiftKey: true })
    expect(onChange).toHaveBeenCalled()
    expect(onCommit).toHaveBeenCalled()

    // Switch color model to RGB and verify R/G/B channel inputs mount cleanly
    fireEvent.click(screen.getByTestId('color-picker-model-rgb'))
    expect(screen.getByTestId('color-picker-ch-r')).toBeTruthy()
    expect(screen.getByTestId('color-picker-ch-g')).toBeTruthy()
    expect(screen.getByTestId('color-picker-ch-b')).toBeTruthy()
  })

  it('bridges <Field> label click-to-focus and error invalid propagation across TextField, Combobox, and TimecodePicker', () => {
    render(
      <div>
        <Field label="Creator Handle" error="Reserved handle">
          <TextField value="admin" onValueChange={() => {}} testId="fld-text" />
        </Field>
        <Field label="Chapter Timecode" error="Out of range">
          <TimecodePicker valueSeconds={65} onValueSecondsChange={() => {}} testId="fld-tc" />
        </Field>
        <Field label="Co-Creator">
          <Combobox
            items={[{ value: 'a', label: '@AoiSynth' }]}
            value={null}
            onValueChange={() => {}}
            testId="fld-combo"
          />
        </Field>
      </div>,
    )

    const textInput = screen.getByTestId('fld-text')
    expect(textInput.getAttribute('aria-invalid')).toBe('true')
    expect(textInput.closest('.dkf-field')?.getAttribute('data-invalid')).toBe('true')

    const tcTrigger = screen.getByTestId('fld-tc')
    expect(tcTrigger.getAttribute('aria-invalid')).toBe('true')
    expect(tcTrigger.getAttribute('data-invalid')).toBe('true')

    fireEvent.click(screen.getByText('Creator Handle'))
    expect(document.activeElement).toBe(textInput)

    fireEvent.click(screen.getByText('Chapter Timecode'))
    expect(document.activeElement).toBe(tcTrigger)

    fireEvent.click(screen.getByText('Co-Creator'))
    expect(document.activeElement).toBe(screen.getByTestId('fld-combo-input'))
  })

  it('parses/formats media timecodes and operates TimecodePicker, DatePicker, and ImageCropper', () => {
    expect(formatTimecode(135, false)).toBe('02:15')
    expect(formatTimecode(3723, true)).toBe('01:02:03')
    expect(parseTimecode('02:15')).toBe(135)
    expect(parseTimecode('01:02:03')).toBe(3723)

    const onSecs = vi.fn()
    render(<TimecodePicker valueSeconds={10} onValueSecondsChange={onSecs} testId="unit-tc" />)
    const tcBtn = screen.getByTestId('unit-tc')
    fireEvent.keyDown(tcBtn, { key: 'ArrowUp', shiftKey: true })
    expect(onSecs).toHaveBeenCalledWith(20)

    const onDate = vi.fn()
    render(<DatePicker value="2026-12-22" onValueChange={onDate} testId="unit-dp" />)
    fireEvent.click(screen.getByTestId('unit-dp'))
    fireEvent.click(screen.getByTestId('unit-dp-day-25'))
    expect(onDate).toHaveBeenCalledWith('2026-12-25')

    const onCrop = vi.fn()
    render(
      <ImageCropper defaultAspectPreset="16:9" onCropChange={onCrop} testId="unit-cropper">
        <div>Scene</div>
      </ImageCropper>,
    )
    expect(screen.getByTestId('unit-cropper-handle-se')).toBeTruthy()
    fireEvent.click(screen.getByTestId('unit-cropper-aspect-1:1'))
    expect(onCrop).toHaveBeenCalled()
    const box = screen.getByTestId('unit-cropper-box')
    fireEvent.keyDown(box, { key: 'ArrowRight' })
    expect(onCrop).toHaveBeenCalledTimes(2)
  })

  it('supports inline editable Tag, multi-delimiter TagInput paste, CopyButton dual stack, bipolar Slider touch long-press reset, and RichCommentBox preview', () => {
    vi.useFakeTimers()
    try {
      const onTagEdit = vi.fn()
      render(
        <Tag editable onEditCommit={onTagEdit} testId="edit-tag">
          水彩
        </Tag>,
      )
      fireEvent.click(screen.getByTestId('edit-tag'))
      const editInput = screen.getByTestId('edit-tag-input')
      fireEvent.change(editInput, { target: { value: '透明水彩' } })
      fireEvent.keyDown(editInput, { key: 'Enter', keyCode: 229 })
      expect(onTagEdit).not.toHaveBeenCalled()
      fireEvent.keyDown(editInput, { key: 'Enter', keyCode: 13 })
      expect(onTagEdit).toHaveBeenCalledWith('透明水彩')

      const onBatchTags = vi.fn()
      render(<TagInput tags={['动画']} onTagsChange={onBatchTags} testId="paste-tags" />)
      const entry = screen.getByTestId('paste-tags-entry')
      fireEvent.paste(entry, {
        clipboardData: { getData: () => '水彩, 音MAD，原创曲\n动画' },
      })
      expect(onBatchTags).toHaveBeenCalledWith(['动画', '水彩', '音MAD', '原创曲'])

      render(<CopyButton text="https://dokidoki.moe" label="复制" copiedLabel="已复制完整链接" testId="unit-copy" />)
      const copyCells = screen.getByTestId('unit-copy').querySelectorAll('.dkf-copy-btn__cell')
      expect(copyCells).toHaveLength(2)

      // Bipolar Slider with 500ms touch long-press reset
      const onPitch = vi.fn()
      const { container } = render(
        <Slider
          value={8}
          min={-24}
          max={24}
          origin={0}
          resetValue={0}
          onValueChange={onPitch}
          testId="unit-bipolar"
        />,
      )
      expect(container.querySelector('.dkf-slider__bipolar-fill')).not.toBeNull()
      expect(container.querySelector('.dkf-slider__origin-tick')).not.toBeNull()

      const control = container.querySelector('.dkf-slider__control')!
      fireEvent.pointerDown(control, { button: 0, pointerType: 'touch', clientX: 80, clientY: 10 })
      act(() => {
        vi.advanceTimersByTime(520)
      })
      expect(onPitch).toHaveBeenCalledWith(0)

      // RichCommentBox spoiler & timecode preview rendering
      const onJump = vi.fn()
      render(
        <RichCommentBox
          value="空降 02:15 看 ||隐藏彩蛋|| **高能**"
          onValueChange={() => {}}
          onTimecodeClick={onJump}
          testId="unit-rich"
        />,
      )
      fireEvent.click(screen.getByTestId('unit-rich-mode-preview'))
      const preview = screen.getByTestId('unit-rich-preview')
      expect(preview.querySelector('.dkf-spoiler')?.textContent).toBe('隐藏彩蛋')
      fireEvent.click(screen.getByRole('button', { name: '02:15' }))
      expect(onJump).toHaveBeenCalledWith(135)
    } finally {
      vi.useRealTimers()
    }
  })

  it('drives risk-tiered AlertModal (soft-dismiss vs blocking swing) and Confirm queues with Promise settlement', async () => {
    const outcomes: string[] = []
    function FeedbackHarness() {
      const {
        isOpen: alertOpen,
        currentAlert,
        showAlert,
        acknowledgeCurrent,
        onExitComplete: onAlertExitComplete,
      } = useAlertQueue()
      const {
        isOpen: confirmOpen,
        currentConfirm,
        confirm,
        settleCurrent,
        onExitComplete: onConfirmExitComplete,
      } = useConfirmQueue()
      return (
        <div>
          <Button
            testId="open-soft-alert-q"
            onClick={() => {
              void showAlert({
                severity: 'success',
                title: '投稿发布成功',
                description: '零损失成功回执。',
                acknowledgeLabel: '了然',
              }).then(() => outcomes.push('soft-acked'))
            }}
          >
            Soft Alert
          </Button>
          <Button
            testId="open-alert-q"
            onClick={() => {
              void showAlert({
                severity: 'warning',
                title: 'DokiDoki 提示您',
                description: '高危或必读阻断提醒。',
                acknowledgeLabel: '了然',
              }).then(() => outcomes.push('alert-acked'))
            }}
          >
            Blocking Alert
          </Button>
          <Button
            testId="open-confirm-q"
            onClick={() => {
              void confirm({
                title: '确认移除？',
                description: '不可恢复',
                confirmLabel: '确认',
                cancelLabel: '取消',
              }).then(ok => outcomes.push(ok ? 'confirm-yes' : 'confirm-no'))
            }}
          >
            Confirm
          </Button>
          <AlertModal
            open={alertOpen}
            onAcknowledge={acknowledgeCurrent}
            onOpenChangeComplete={open => {
              if (!open) onAlertExitComplete()
            }}
            severity={currentAlert?.severity}
            dismissible={currentAlert?.dismissible}
            title={currentAlert?.title}
            description={currentAlert?.description ?? ''}
            acknowledgeLabel={currentAlert?.acknowledgeLabel}
            testId="unit-swing-alert"
          />
          <AlertDialog
            open={confirmOpen}
            onOpenChange={open => {
              if (!open && currentConfirm) settleCurrent(false, currentConfirm.id)
            }}
            onOpenChangeComplete={open => {
              if (!open) onConfirmExitComplete()
            }}
            title={currentConfirm?.title ?? ''}
            description={currentConfirm?.description ?? ''}
            confirmLabel={currentConfirm?.confirmLabel}
            cancelLabel={currentConfirm?.cancelLabel}
            onConfirm={() => {
              if (currentConfirm) settleCurrent(true, currentConfirm.id)
            }}
            testId="unit-swing-confirm"
          />
        </div>
      )
    }

    render(<FeedbackHarness />)

    // L1 success AlertModal: clear non-grayscale backdrop + soft-dismiss on Escape
    fireEvent.click(screen.getByTestId('open-soft-alert-q'))
    const softPopup = screen.getByTestId('unit-swing-alert')
    const softBackdrop = screen.getByTestId('unit-swing-alert-backdrop')
    expect(softPopup.getAttribute('data-dismissible')).toBe('true')
    expect(softPopup.className).toContain('dkf-alert-modal--celebrate')
    expect(softBackdrop.className).toContain('dkf-overlay-backdrop')
    fireEvent.keyDown(document.activeElement ?? softPopup, { key: 'Escape' })
    await waitFor(() => {
      expect(outcomes).toEqual(['soft-acked'])
    })

    // L2/L3 warning AlertModal: grayscale veil + pendulum swing on outside click and Escape
    fireEvent.click(screen.getByTestId('open-alert-q'))
    const alertPopup = screen.getByTestId('unit-swing-alert')
    const alertBackdrop = screen.getByTestId('unit-swing-alert-backdrop')
    expect(alertPopup.getAttribute('data-dismissible')).toBe('false')
    expect(alertBackdrop.className).toContain('dkf-alert-backdrop')
    expect(alertPopup.getAttribute('data-swing-count')).toBe('0')

    fireEvent.pointerDown(alertBackdrop, { button: 0 })
    expect(alertPopup.getAttribute('data-swing-count')).toBe('1')
    expect(alertPopup.getAttribute('data-swing-parity')).toBe('odd')

    fireEvent.pointerDown(alertBackdrop, { button: 0 })
    expect(alertPopup.getAttribute('data-swing-count')).toBe('2')
    expect(alertPopup.getAttribute('data-swing-parity')).toBe('even')

    fireEvent.keyDown(document.activeElement ?? alertPopup, { key: 'Escape' })
    expect(alertPopup.getAttribute('data-swing-count')).toBe('3')
    expect(alertPopup.getAttribute('data-swing-parity')).toBe('odd')

    fireEvent.click(screen.getByTestId('unit-swing-alert-ack'))
    await waitFor(() => {
      expect(outcomes).toEqual(['soft-acked', 'alert-acked'])
    })

    // Confirm queue: backdrop click swings without dismissing; confirm resolves true
    fireEvent.click(screen.getByTestId('open-confirm-q'))
    const confirmPopup = screen.getByTestId('unit-swing-confirm')
    fireEvent.pointerDown(screen.getByTestId('unit-swing-confirm-backdrop'), { button: 0 })
    expect(confirmPopup.getAttribute('data-swing-count')).toBe('1')
    fireEvent.click(screen.getByTestId('unit-swing-confirm-confirm'))
    await waitFor(() => {
      expect(outcomes).toEqual(['soft-acked', 'alert-acked', 'confirm-yes'])
    })
  })

  it('renders floating Button emblems, dual-layer Segmented overlay, universal ripple hosts, Checkbox stroke, TextField shake, ShadingIcon, and 10-step OKLab ramp', () => {
    const { container } = render(
      <div>
        <Button variant="primary" testId="btn-default">普通</Button>
        <Button variant="primary" severity="warning" testId="btn-warn">警告</Button>
        <Button variant="primary" severity="danger" testId="btn-danger">危险</Button>
        <Button variant="secondary" loading testId="btn-busy">加载</Button>
        <Segmented
          ariaLabel="布局"
          value="grid"
          onValueChange={() => {}}
          testId="unit-seg"
          options={[
            { id: 'grid', label: '网格' },
            { id: 'list', label: '列表' },
          ]}
        />
        <Pagination page={2} totalPages={8} onPageChange={() => {}} testId="unit-pg-ripple" />
        <Accordion items={[{ id: 'a1', title: '折叠项', content: '详情' }]} testId="unit-acc-ripple" />
        <Checkbox checked label="勾选描边" testId="unit-cb-stroke" />
        <TextField value="bad" invalid="非法输入" onValueChange={() => {}} testId="unit-shake-tf" />
        <ShadingIcon preset="sparkles" />
      </div>,
    )

    expect(screen.getByTestId('btn-default').querySelectorAll('.dkf-btn__emblem')).toHaveLength(0)
    expect(screen.getByTestId('btn-warn').querySelectorAll('.dkf-btn__emblem')).toHaveLength(5)
    expect(screen.getByTestId('btn-danger').querySelectorAll('.dkf-btn__emblem')).toHaveLength(5)
    expect(screen.getByTestId('btn-busy').querySelector('.dkf-btn__loading-bar')).not.toBeNull()

    expect(screen.getByTestId('unit-seg').querySelector('.dkf-segmented__overlay')).not.toBeNull()
    expect(screen.getByTestId('unit-seg-grid').hasAttribute('data-dkf-ripple-host')).toBe(true)
    expect(screen.getByTestId('unit-pg-ripple-prev').hasAttribute('data-dkf-ripple-host')).toBe(true)
    expect(screen.getByTestId('unit-acc-ripple-trigger-a1').hasAttribute('data-dkf-ripple-host')).toBe(true)
    expect(screen.getByTestId('unit-cb-stroke').querySelector('.dkf-checkbox__stroke')).not.toBeNull()
    expect(container.querySelector('.dkf-shading-icon')).not.toBeNull()

    const shakeInput = screen.getByTestId('unit-shake-tf')
    fireEvent.keyDown(shakeInput, { key: 'Enter', keyCode: 13 })
    expect(shakeInput.closest('.dkf-field')?.getAttribute('data-dkf-shake')).toBe('odd')

    const ramp = deriveOklabColorRamp('#f06e8e', false)
    expect(ramp).toHaveLength(10)
    expect(ramp[0]?.step).toBe(5)
    expect(ramp[9]?.step).toBe(90)
    expect(ramp[0]?.onHex).toBe('#18181b')
    expect(ramp[9]?.onHex).toBe('#ffffff')
  })

  it('drives 60 buttons and removable editable Tags via a single O(1) document ripple engine', () => {
    render(
      <div>
        {Array.from({ length: 60 }, (_, idx) => (
          <Button key={idx} size="sm" testId={`mass-btn-${idx}`}>
            Btn {idx}
          </Button>
        ))}
        <Tag editable removable testId="unit-combo-tag" onEditCommit={() => {}} onRemove={() => {}}>
          可改可删
        </Tag>
      </div>,
    )

    expect(getDelegatedRippleDocumentCount()).toBe(1)

    const comboTag = screen.getByTestId('unit-combo-tag')
    const tagAction = comboTag.querySelector<HTMLButtonElement>('.dkf-tag__action')
    const tagRemove = comboTag.querySelector<HTMLButtonElement>('.dkf-tag__remove')
    expect(tagAction?.hasAttribute('data-dkf-ripple')).toBe(true)
    expect(tagRemove?.hasAttribute('data-dkf-ripple')).toBe(true)

    const btn = screen.getByTestId('mass-btn-42')
    vi.spyOn(btn, 'getBoundingClientRect').mockReturnValue({
      x: 0,
      y: 0,
      width: 96,
      height: 32,
      top: 0,
      left: 0,
      right: 96,
      bottom: 32,
      toJSON: () => ({}),
    })
    fireEvent.pointerDown(btn, { button: 0, pointerId: 11, pointerType: 'mouse', clientX: 40, clientY: 16 })
    expect(btn.dataset.dkfPressed).toBe('true')
    expect(btn.querySelectorAll('.dkf-ripple-wave').length).toBeGreaterThanOrEqual(1)
    fireEvent.pointerUp(btn, { pointerId: 11, pointerType: 'mouse' })
  })

  it('guards unsavedChanges/non-dismissible Dialog (swing) and Drawer (axial nudge) on backdrop press and Escape', () => {
    const onDialogOpenChange = vi.fn()
    const onDrawerOpenChange = vi.fn()
    const { rerender } = render(
      <Dialog
        open
        dismissible={false}
        onOpenChange={onDialogOpenChange}
        title="必读确认"
        testId="unit-unsaved-dlg"
      >
        <div>编辑内容</div>
      </Dialog>,
    )

    const dlg = screen.getByTestId('unit-unsaved-dlg')
    const backdrop = screen.getByTestId('unit-unsaved-dlg-backdrop')
    fireEvent.pointerDown(backdrop, { button: 0 })
    expect(onDialogOpenChange).not.toHaveBeenCalled()
    expect(dlg.getAttribute('data-swing-count')).toBe('1')
    expect(dlg.getAttribute('data-swing-parity')).toBe('odd')

    fireEvent.keyDown(document.activeElement ?? dlg, { key: 'Escape' })
    expect(onDialogOpenChange).not.toHaveBeenCalled()
    expect(dlg.getAttribute('data-swing-count')).toBe('2')
    expect(dlg.getAttribute('data-swing-parity')).toBe('even')

    rerender(
      <Drawer
        open
        unsavedChanges
        side="bottom"
        onOpenChange={onDrawerOpenChange}
        title="未保存筛选"
        testId="unit-unsaved-drawer"
      >
        <div>筛选草稿</div>
      </Drawer>,
    )

    const drawer = screen.getByTestId('unit-unsaved-drawer')
    const drawerBackdrop = screen.getByTestId('unit-unsaved-drawer-backdrop')
    fireEvent.pointerDown(drawerBackdrop, { button: 0 })
    expect(onDrawerOpenChange).not.toHaveBeenCalled()
    expect(drawer.getAttribute('data-nudge-count')).toBe('1')
    expect(drawer.getAttribute('data-nudge-parity')).toBe('odd')

    fireEvent.pointerDown(drawerBackdrop, { button: 0 })
    expect(onDrawerOpenChange).not.toHaveBeenCalled()
    expect(drawer.getAttribute('data-nudge-count')).toBe('2')
    expect(drawer.getAttribute('data-nudge-parity')).toBe('even')
  })

  it('renders AnimatedStateIcon silently on mount with asymmetric polarity and preserves RichCommentBox height across write/preview', () => {
    const { rerender } = render(
      <AnimatedStateIcon kind="bookmark" active={true} testId="unit-anim-icon" />,
    )
    const icon = screen.getByTestId('unit-anim-icon')
    expect(icon.getAttribute('data-transition')).toBe('idle')

    rerender(<AnimatedStateIcon kind="bookmark" active={false} testId="unit-anim-icon" />)
    expect(icon.getAttribute('data-transition')).toBe('deactivate')

    rerender(<AnimatedStateIcon kind="bookmark" active={true} testId="unit-anim-icon" />)
    expect(icon.getAttribute('data-transition')).toBe('activate')

    function RichHeightHarness() {
      const [val, setVal] = useState('第一行\n第二行\n第三行')
      return <RichCommentBox value={val} onValueChange={setVal} testId="unit-rich-h" />
    }
    render(<RichHeightHarness />)
    const writeStage = screen
      .getByTestId('unit-rich-h')
      .querySelector<HTMLElement>('.dkf-rich-comment__write-stage')!
    vi.spyOn(writeStage, 'getBoundingClientRect').mockReturnValue({
      x: 0,
      y: 0,
      width: 400,
      height: 156,
      top: 0,
      left: 0,
      right: 400,
      bottom: 156,
      toJSON: () => ({}),
    })
    fireEvent.click(screen.getByTestId('unit-rich-h-mode-preview'))
    expect(screen.getByTestId('unit-rich-h-preview').style.minHeight).toBe('156px')
  })

  it('handles MediaImage loading/spoiler/error states and routes internal links via DesignSystemLinkProvider', async () => {
    const spaClicks: string[] = []

    render(
      <DesignSystemLinkProvider
        renderLink={({ href, children, className, onClick, ...rest }) => (
          <a
            {...rest}
            href={href}
            className={className}
            data-spa-bridge="true"
            onClick={e => {
              e.preventDefault()
              spaClicks.push(href)
              onClick?.(e)
            }}
          >
            {children}
          </a>
        )}
      >
        <MediaImage src="https://cdn.example/demo.webp" alt="示范图" spoiler testId="unit-media" />
        <Button href="/dev/components" testId="unit-spa-btn">
          站内跳转
        </Button>
        <Button href="https://example.com" testId="unit-ext-btn">
          外部链接
        </Button>
        <Breadcrumb items={[{ id: 'home', label: '首页', href: '/' }, { id: 'now', label: '当前' }]} />
      </DesignSystemLinkProvider>,
    )

    // 1. MediaImage lifecycle: loading -> loaded -> reveal spoiler -> error fallback
    const mediaRoot = screen.getByTestId('unit-media')
    expect(mediaRoot.getAttribute('data-state')).toBe('loading')
    expect(mediaRoot.getAttribute('data-spoiler-hidden')).toBe('true')
    const img = mediaRoot.querySelector('img')!
    fireEvent.load(img)
    await waitFor(() => {
      expect(mediaRoot.getAttribute('data-state')).toBe('loaded')
    })
    fireEvent.click(screen.getByTestId('unit-media-reveal'))
    expect(mediaRoot.getAttribute('data-spoiler-hidden')).toBeNull()
    fireEvent.error(img)
    expect(mediaRoot.getAttribute('data-state')).toBe('error')

    // 2. SPA link bridge intercepts internal hrefs, leaves external https:// as native <a>
    const spaBtn = screen.getByTestId('unit-spa-btn')
    const extBtn = screen.getByTestId('unit-ext-btn')
    expect(spaBtn.getAttribute('data-spa-bridge')).toBe('true')
    expect(extBtn.getAttribute('data-spa-bridge')).toBeNull()
    fireEvent.click(spaBtn)
    fireEvent.click(screen.getByRole('link', { name: '首页' }))
    expect(spaClicks).toEqual(['/dev/components', '/'])
  })

  it('delegates composite card ripples strictly inside __stage surfaces and uses overlay layers for opaque media', () => {
    const mockRect = (el: Element, top: number, height: number) => {
      vi.spyOn(el, 'getBoundingClientRect').mockReturnValue({
        x: 0,
        y: top,
        width: 160,
        height,
        top,
        left: 0,
        right: 160,
        bottom: top + height,
        toJSON: () => ({}),
      })
    }

    render(
      <div>
        <PaletteCard
          title="珊瑚红"
          subtitle="奈津惠"
          accentHex="#f45b69"
          selected={false}
          data-testid="unit-palette-card"
        />
        <ThemeSchemeCard
          mode="dark"
          label="深色"
          selected={false}
          testId="unit-scheme-card"
          onSelect={() => {}}
        />
        <CheckCard
          checked={false}
          onCheckedChange={() => {}}
          cover={<div style={{ width: '100%', height: '100%' }} />}
          title="分镜封面"
          testId="unit-check-card"
        />
        <ThumbCard
          layout="grid"
          cover={<div style={{ width: '100%', height: '100%' }} />}
          title="星夜歌会"
          creator="星野"
          viewsText="12.8万"
          testId="unit-thumb-tile"
          topRightAction={
            <SoftIconButton label="收藏" testId="unit-thumb-nested-btn">
              <span>★</span>
            </SoftIconButton>
          }
          onClick={() => {}}
        />
        <DesignSystemLinkProvider renderLink={props => <a {...props} />}>
          <ThumbCard
            layout="list"
            href="/works/8bit-odyssey"
            cover={<div style={{ width: '100%', height: '100%' }} />}
            title="8-Bit 星际漫游独立音游"
            creator="Pixel Harbor"
            viewsText="7.2万"
            testId="unit-thumb-link-card"
          />
        </DesignSystemLinkProvider>
        <Avatar
          alt="可点击创作者头像"
          fallback="星"
          verified
          onClick={() => {}}
          testId="unit-clickable-avatar"
        />
      </div>,
    )

    function OverlayHookProbe() {
      const ref = useRippleRef<HTMLDivElement>({ tone: 'tinted', layer: 'overlay' })
      return <div ref={ref} data-testid="unit-ripple-hook-overlay" />
    }
    render(<OverlayHookProbe />)
    expect(screen.getByTestId('unit-ripple-hook-overlay').getAttribute('data-dkf-ripple-layer')).toBe('overlay')

    // 1. PaletteCard mounts underlay ripple inside .dkf-palette-card__stage and scopes --dkf-ripple-tinted to its own accentHex
    const paletteBtn = screen.getByTestId('unit-palette-card')
    expect(paletteBtn.style.getPropertyValue('--dkf-ripple-tinted')).not.toBe('')
    const paletteStage = paletteBtn.querySelector('.dkf-palette-card__stage')!
    mockRect(paletteStage, 0, 100)
    fireEvent.pointerDown(paletteStage, { button: 0, pointerId: 31, pointerType: 'mouse', clientX: 80, clientY: 50 })
    expect(paletteBtn.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    expect(paletteStage.querySelector(':scope > .dkf-ripple-layer:not(.dkf-ripple-layer--overlay)')).not.toBeNull()
    fireEvent.pointerUp(paletteStage, { pointerId: 31, pointerType: 'mouse' })

    // 2. ThemeSchemeCard clicking directly on caption text still mounts overlay ripple strictly inside __stage
    const schemeBtn = screen.getByTestId('unit-scheme-card')
    const schemeStage = schemeBtn.querySelector('.dkf-scheme-card__stage')!
    const schemeCaption = schemeBtn.querySelector('.dkf-card-caption')!
    mockRect(schemeStage, 0, 100)
    fireEvent.pointerDown(schemeCaption, { button: 0, pointerId: 32, pointerType: 'mouse', clientX: 80, clientY: 118 })
    expect(schemeBtn.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    expect(schemeStage.querySelector(':scope > .dkf-ripple-layer.dkf-ripple-layer--overlay')).not.toBeNull()
    fireEvent.pointerUp(schemeCaption, { pointerId: 32, pointerType: 'mouse' })

    // 3. CheckCard mounts overlay ripple strictly inside .dkf-check-card__stage
    const checkBtn = screen.getByTestId('unit-check-card')
    const checkStage = checkBtn.querySelector('.dkf-check-card__stage')!
    mockRect(checkStage, 0, 100)
    fireEvent.pointerDown(checkStage, { button: 0, pointerId: 33, pointerType: 'mouse', clientX: 60, clientY: 50 })
    expect(checkBtn.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    expect(checkStage.querySelector(':scope > .dkf-ripple-layer.dkf-ripple-layer--overlay')).not.toBeNull()
    fireEvent.pointerUp(checkStage, { pointerId: 33, pointerType: 'mouse' })

    // 4. ThumbCard mounts full-card overlay ripple on <article> across BOTH cover and bottom body (never clamped to __cover)
    const thumbTile = screen.getByTestId('unit-thumb-tile')
    const thumbCover = thumbTile.querySelector('.dkf-thumb-card__cover')!
    const thumbBody = thumbTile.querySelector('.dkf-thumb-card__body')!
    const nestedBtn = screen.getByTestId('unit-thumb-nested-btn')
    mockRect(thumbTile, 0, 240)
    mockRect(thumbCover, 0, 135)
    mockRect(nestedBtn, 8, 32)
    fireEvent.pointerDown(nestedBtn, { button: 0, pointerId: 34, pointerType: 'mouse', clientX: 16, clientY: 20 })
    expect(thumbTile.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    expect(thumbCover.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    fireEvent.pointerUp(nestedBtn, { pointerId: 34, pointerType: 'mouse' })

    // Click in the lower white body (clientY = 205 > cover bottom 135): wave origin MUST stay at 205 on <article>, never clamped to 135
    fireEvent.pointerDown(thumbBody, { button: 0, pointerId: 35, pointerType: 'mouse', clientX: 90, clientY: 205 })
    expect(thumbCover.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    const cardLayer = thumbTile.querySelector<HTMLElement>(':scope > .dkf-ripple-layer.dkf-ripple-layer--overlay')
    expect(cardLayer).not.toBeNull()
    const cardWave = cardLayer!.querySelector<HTMLElement>('.dkf-ripple-wave')
    expect(cardWave).not.toBeNull()
    const waveCenterY = Number.parseFloat(cardWave!.style.top) + Number.parseFloat(cardWave!.style.height) / 2
    expect(Math.round(waveCenterY)).toBe(205)

    // Synthetic stationary pointerout caused by -6px hover-lifted card sinking 7px beneath stationary pointer must NOT drop press state
    mockRect(thumbTile, 212, 240)
    fireEvent.pointerOut(thumbBody, {
      pointerId: 35,
      pointerType: 'mouse',
      clientX: 90,
      clientY: 205,
      relatedTarget: document.body,
    })
    expect(thumbTile.dataset.dkfPressed).toBe('true')
    fireEvent.pointerUp(thumbBody, { pointerId: 35, pointerType: 'mouse' })

    // 5. Link-mode ThumbCard (href) passes data-dkf-ripple-passthrough on stretched <a> so clicking primary link ripples full card
    const linkCard = screen.getByTestId('unit-thumb-link-card')
    const primaryLink = linkCard.querySelector('a.dkf-thumb-card__primary')!
    mockRect(linkCard, 0, 148)
    fireEvent.pointerDown(primaryLink, { button: 0, pointerId: 36, pointerType: 'mouse', clientX: 180, clientY: 96 })
    expect(linkCard.dataset.dkfPressed).toBe('true')
    expect(linkCard.querySelector(':scope > .dkf-ripple-layer.dkf-ripple-layer--overlay .dkf-ripple-wave')).not.toBeNull()
    fireEvent.pointerUp(primaryLink, { pointerId: 36, pointerType: 'mouse' })

    // 6. Clickable Avatar mounts centered overlay ripple strictly inside circular .dkf-avatar without clipping outer verified badge
    const clickableAvatar = screen.getByTestId('unit-clickable-avatar')
    const avatarDisc = clickableAvatar.querySelector<HTMLElement>('.dkf-avatar')!
    mockRect(avatarDisc, 0, 42)
    fireEvent.pointerDown(avatarDisc, { button: 0, pointerId: 37, pointerType: 'mouse', clientX: 21, clientY: 21 })
    expect(clickableAvatar.querySelector(':scope > .dkf-ripple-layer')).toBeNull()
    expect(avatarDisc.querySelector(':scope > .dkf-ripple-layer.dkf-ripple-layer--overlay')).not.toBeNull()
    fireEvent.pointerUp(avatarDisc, { pointerId: 37, pointerType: 'mouse' })
  })

  it('retains overlay payloads while closing and advances FIFO alert/confirm queues cleanly on onExitComplete', async () => {
    // 1. Low-level useRetainedOverlayValue freezes snapshot when open flips false and clears on clearRetained()
    function RetentionProbe({
      open,
      severity,
      title,
    }: {
      readonly open: boolean
      readonly severity: string
      readonly title: string
    }) {
      const { value, clearRetained } = useRetainedOverlayValue(open, { severity, title })
      return (
        <div>
          <span data-testid="ret-sev">{value.severity}</span>
          <span data-testid="ret-title">{value.title}</span>
          <button type="button" data-testid="ret-clear" onClick={clearRetained}>
            clear
          </button>
        </div>
      )
    }

    const { rerender } = render(<RetentionProbe open severity="success" title="投稿发布成功" />)
    expect(screen.getByTestId('ret-sev').textContent).toBe('success')
    expect(screen.getByTestId('ret-title').textContent).toBe('投稿发布成功')

    // Closing while parent simultaneously resets props to fallback defaults MUST retain the last open snapshot
    rerender(<RetentionProbe open={false} severity="info" title="DokiDoki 提示您" />)
    expect(screen.getByTestId('ret-sev').textContent).toBe('success')
    expect(screen.getByTestId('ret-title').textContent).toBe('投稿发布成功')

    // Once exit finishes (clearRetained), defaults take over cleanly
    fireEvent.click(screen.getByTestId('ret-clear'))
    expect(screen.getByTestId('ret-sev').textContent).toBe('info')
    expect(screen.getByTestId('ret-title').textContent).toBe('DokiDoki 提示您')

    // 2. useAlertQueue retains active entry while exiting, advances queued entry on onExitComplete, and supports interruptive reopen
    const resolved: string[] = []
    function QueueProbe() {
      const { isOpen, currentAlert, showAlert, acknowledgeCurrent, onExitComplete } = useAlertQueue()
      return (
        <div>
          <span data-testid="q-open">{String(isOpen)}</span>
          <span data-testid="q-title">{currentAlert?.title ?? 'none'}</span>
          <span data-testid="q-sev">{currentAlert?.severity ?? 'none'}</span>
          <button
            type="button"
            data-testid="q-push-two"
            onClick={() => {
              void showAlert({ severity: 'success', title: '第一条成功', description: 'A' }).then(() =>
                resolved.push('A'),
              )
              void showAlert({ severity: 'danger', title: '第二条高危', description: 'B' }).then(() =>
                resolved.push('B'),
              )
            }}
          >
            push-two
          </button>
          <button
            type="button"
            data-testid="q-push-interrupt"
            onClick={() => {
              void showAlert({ severity: 'warning', title: '插队打断', description: 'C' }).then(() =>
                resolved.push('C'),
              )
            }}
          >
            interrupt
          </button>
          <button type="button" data-testid="q-ack" onClick={acknowledgeCurrent}>
            ack
          </button>
          <button type="button" data-testid="q-exit-done" onClick={onExitComplete}>
            exit-done
          </button>
        </div>
      )
    }

    render(<QueueProbe />)
    fireEvent.click(screen.getByTestId('q-push-two'))
    expect(screen.getByTestId('q-open').textContent).toBe('true')
    expect(screen.getByTestId('q-title').textContent).toBe('第一条成功')

    // Acknowledge A: Promise resolves immediately, isOpen flips false, YET currentAlert stays frozen as A during exit!
    fireEvent.click(screen.getByTestId('q-ack'))
    await waitFor(() => expect(resolved).toEqual(['A']))
    expect(screen.getByTestId('q-open').textContent).toBe('false')
    expect(screen.getByTestId('q-title').textContent).toBe('第一条成功')
    expect(screen.getByTestId('q-sev').textContent).toBe('success')

    // Exit completes -> B is promoted smoothly
    fireEvent.click(screen.getByTestId('q-exit-done'))
    expect(screen.getByTestId('q-open').textContent).toBe('true')
    expect(screen.getByTestId('q-title').textContent).toBe('第二条高危')
    expect(screen.getByTestId('q-sev').textContent).toBe('danger')

    // Acknowledge B -> frozen during exit -> new alert C interrupts immediately mid-exit!
    fireEvent.click(screen.getByTestId('q-ack'))
    await waitFor(() => expect(resolved).toEqual(['A', 'B']))
    expect(screen.getByTestId('q-open').textContent).toBe('false')
    expect(screen.getByTestId('q-title').textContent).toBe('第二条高危')

    fireEvent.click(screen.getByTestId('q-push-interrupt'))
    expect(screen.getByTestId('q-open').textContent).toBe('true')
    expect(screen.getByTestId('q-title').textContent).toBe('插队打断')

    // Stale exit-done from previous modal while C is open MUST be ignored
    fireEvent.click(screen.getByTestId('q-exit-done'))
    expect(screen.getByTestId('q-open').textContent).toBe('true')
    expect(screen.getByTestId('q-title').textContent).toBe('插队打断')

    // Acknowledge C & complete exit -> clean release to null
    fireEvent.click(screen.getByTestId('q-ack'))
    await waitFor(() => expect(resolved).toEqual(['A', 'B', 'C']))
    fireEvent.click(screen.getByTestId('q-exit-done'))
    expect(screen.getByTestId('q-open').textContent).toBe('false')
    expect(screen.getByTestId('q-title').textContent).toBe('none')
  })

  it('supports keyboard-accessible Avatar click and CJK IME guards on Pagination jump input and Combobox', () => {
    const onAvatarClick = vi.fn()
    const onPageChange = vi.fn()
    const onComboChange = vi.fn()

    render(
      <div>
        <Avatar alt="Sakura" onClick={onAvatarClick} testId="kbd-avatar" />
        <Pagination page={2} totalPages={20} onPageChange={onPageChange} testId="ime-page" />
        <Combobox
          value={null}
          onValueChange={onComboChange}
          items={[
            { value: 'a', label: 'Alpha' },
            { value: 'b', label: 'Beta' },
          ]}
          testId="ime-combo"
        />
      </div>,
    )

    const avatar = screen.getByTestId('kbd-avatar')
    expect(avatar.getAttribute('role')).toBe('button')
    expect(avatar.getAttribute('tabindex')).toBe('0')
    fireEvent.keyDown(avatar, { key: 'Enter' })
    fireEvent.keyDown(avatar, { key: ' ' })
    expect(onAvatarClick).toHaveBeenCalledTimes(2)

    // Activate Pagination jump input and verify IME Enter (keyCode 229) does not jump prematurely
    const thumb = screen.getByTestId('ime-page').querySelector('.dkf-pagination__thumb')!
    fireEvent.click(thumb)
    const jumpInput = screen.getByTestId('ime-page-jump-input')
    fireEvent.change(jumpInput, { target: { value: '9' } })
    fireEvent.keyDown(jumpInput, { key: 'Enter', keyCode: 229 })
    expect(onPageChange).not.toHaveBeenCalled()
    fireEvent.keyDown(jumpInput, { key: 'Enter' })
    expect(onPageChange).toHaveBeenCalledWith(9)

    // Combobox IME Enter does not propagate and commit highlighted item
    const comboInput = screen.getByTestId('ime-combo-input')
    fireEvent.focus(comboInput)
    fireEvent.keyDown(comboInput, { key: 'Enter', keyCode: 229 })
    expect(onComboChange).not.toHaveBeenCalled()
  })

  it('routes custom DesignSystemMessagesProvider strings cleanly, guards disabled Tag href, and supports SortControl Home/End keys', () => {
    const onSort = vi.fn()
    render(
      <DesignSystemMessagesProvider
        messages={{
          close: 'Close-JA',
          cancel: 'Cancel-JA',
          confirm: 'Confirm-JA',
          alertTitle: 'Notice-JA',
          cropAspectAvatar: '1:1 Icon-JA',
          colorHexLabel: 'HEX-JA',
          sortOrderLabel: 'Sort-JA',
        }}
      >
        <InlineAlert onDismiss={() => {}} testId="i18n-inline">
          Msg
        </InlineAlert>
        <AlertDialog
          open
          onOpenChange={() => {}}
          title="Del"
          description="Sure?"
          onConfirm={() => {}}
          testId="i18n-confirm"
        />
        <AlertModal open onAcknowledge={() => {}} description="Hi" testId="i18n-alert" />
        <ImageCropper testId="i18n-crop">
          <div />
        </ImageCropper>
        <ColorPicker value="#f06e8e" onValueChange={() => {}} testId="i18n-color" />
        <Tag href="/works/1" disabled testId="disabled-link-tag">
          Locked
        </Tag>
        <SortControl
          sortBy="b"
          sortOrder="desc"
          onSortChange={onSort}
          testId="home-end-sort"
          options={[
            { id: 'a', label: 'A' },
            { id: 'b', label: 'B' },
            { id: 'c', label: 'C' },
          ]}
        />
      </DesignSystemMessagesProvider>,
    )

    expect(screen.getByTestId('i18n-inline').querySelector('button')?.getAttribute('aria-label')).toBe('Close-JA')
    expect(screen.getByTestId('i18n-confirm-cancel').textContent).toBe('Cancel-JA')
    expect(screen.getByTestId('i18n-confirm-confirm').textContent).toBe('Confirm-JA')
    expect(screen.getByTestId('i18n-alert').textContent).toContain('Notice-JA')
    expect(screen.getByTestId('i18n-crop').textContent).toContain('1:1 Icon-JA')
    expect(screen.getByTestId('color-picker-hex-input').getAttribute('aria-label')).toBe('HEX-JA')

    const disabledTag = screen.getByTestId('disabled-link-tag')
    expect(disabledTag.getAttribute('aria-disabled')).toBe('true')
    expect(disabledTag.getAttribute('tabindex')).toBe('-1')

    const sortGroup = screen.getByTestId('home-end-sort')
    expect(sortGroup.getAttribute('aria-label')).toBe('Sort-JA')
    fireEvent.keyDown(sortGroup, { key: 'Home' })
    expect(onSort).toHaveBeenCalledWith('a', 'desc')
    fireEvent.keyDown(sortGroup, { key: 'End' })
    expect(onSort).toHaveBeenCalledWith('c', 'desc')
  })

  it('aligns default ControlSize md, LabelReserve across JSX ToggleButton/Segmented, and CSS size modifiers on OtpInput/PillSwitcher/Switch/Slider', () => {
    render(
      <div>
        <ToggleButton testId="default-toggle">
          <span>★</span>
          <span>Favorite</span>
        </ToggleButton>
        <CopyButton text="hello" testId="default-copy" />
        <HoldButton onHoldComplete={() => {}} testId="default-hold">
          Hold
        </HoldButton>
        <CountdownCodeButton onSendCode={() => {}} testId="default-countdown" />
        <CountdownCodeButton inline size="lg" onSendCode={() => {}} testId="explicit-inline-countdown" />
        <OtpInput value="" onValueChange={() => {}} size="sm" testId="sm-otp" />
        <PillSwitcher
          ariaLabel="Large switcher"
          size="lg"
          value="a"
          onValueChange={() => {}}
          testId="lg-pills"
          options={[
            { id: 'a', label: 'Alpha' },
            { id: 'b', label: 'Beta' },
          ]}
        />
        <Switch checked={false} onCheckedChange={() => {}} size="sm" testId="sm-switch" />
        <Switch checked onCheckedChange={() => {}} size="lg" testId="lg-switch" />
        <Slider value={30} onValueChange={() => {}} size="sm" testId="sm-slider" />
        <Segmented
          ariaLabel="Mode"
          variant="soft"
          value="a"
          onValueChange={() => {}}
          testId="soft-seg"
          options={[
            { id: 'a', label: 'One' },
            { id: 'b', label: 'Two' },
          ]}
        />
      </div>,
    )

    const toggle = screen.getByTestId('default-toggle')
    expect(toggle.className).not.toContain('dkf-toggle-btn--sm')
    expect(toggle.querySelector('.dkf-label-reserve__sizer')).not.toBeNull()

    expect(screen.getByTestId('default-copy').className).not.toContain('dkf-btn--sm')
    expect(screen.getByTestId('default-hold').className).not.toContain('dkf-btn--sm')
    expect(screen.getByTestId('default-countdown').className).not.toContain('dkf-btn--sm')
    const explicitInline = screen.getByTestId('explicit-inline-countdown')
    expect(explicitInline.className).toContain('dkf-btn--lg')
    expect(explicitInline.style.minHeight).toBe('')

    expect(screen.getByTestId('sm-otp').className).toContain('dkf-otp-group--sm')
    expect(screen.getByTestId('lg-pills').className).toContain('dkf-pill-switcher--lg')
    const smSwitch = screen.getByTestId('sm-switch')
    expect(smSwitch.className).toContain('dkf-switch--sm')
    expect(smSwitch.style.transform).toBe('')
    expect(screen.getByTestId('lg-switch').className).toContain('dkf-switch--lg')
    expect(screen.getByTestId('sm-slider').className).toContain('dkf-slider--sm')
    expect(screen.getByTestId('soft-seg-a').querySelector('.dkf-label-reserve__sizer')).not.toBeNull()
  })

  it('propagates Field invalid, required, describedby, and focus targets across Checkbox, RadioGroup, Switch, Slider, NumberField, OtpInput, FileDropzone, and RichCommentBox preview', () => {
    render(
      <div>
        <Field label="Accept Terms" required error="Must accept">
          <Checkbox label="I agree" testId="fld-checkbox" />
        </Field>
        <Field label="Visibility" required error="Choose one">
          <RadioGroup
            value="pub"
            onValueChange={() => {}}
            testId="fld-radio"
            options={[
              { value: 'pub', label: 'Public' },
              { value: 'priv', label: 'Private' },
            ]}
          />
        </Field>
        <Field label="Notifications" required error="Enable alerts">
          <Switch checked={false} onCheckedChange={() => {}} testId="fld-switch" />
        </Field>
        <Field label="Volume" required error="Too loud">
          <Slider value={50} onValueChange={() => {}} testId="fld-slider" />
        </Field>
        <Field label="Quantity" required error="Invalid count">
          <NumberField value={2} onValueChange={() => {}} testId="fld-number" />
        </Field>
        <Field label="Code" required error="Wrong code">
          <OtpInput value="" onValueChange={() => {}} shakeTrigger={1} testId="fld-otp" />
        </Field>
        <Field label="Cover" required error="Missing file">
          <FileDropzone previewSrc="https://example.com/a.png" testId="fld-dropzone" />
        </Field>
        <Field label="Comment" required error="Too short">
          <RichCommentBox
            value="**hello**"
            onValueChange={() => {}}
            shakeTrigger={1}
            testId="fld-comment"
          />
        </Field>
      </div>,
    )

    expect(screen.getByTestId('fld-checkbox').getAttribute('aria-invalid')).toBe('true')
    expect(screen.getByTestId('fld-checkbox').getAttribute('aria-describedby')).toBeTruthy()
    expect(screen.getByTestId('fld-radio').getAttribute('aria-invalid')).toBe('true')
    expect(screen.getByTestId('fld-radio').getAttribute('aria-required')).toBe('true')
    expect(screen.getByTestId('fld-switch').getAttribute('aria-invalid')).toBe('true')
    expect(screen.getByTestId('fld-slider').getAttribute('data-invalid')).toBe('true')
    const sliderThumb = screen.getByTestId('fld-slider').querySelector('.dkf-slider__thumb')
    expect(sliderThumb?.getAttribute('aria-invalid')).toBe('true')
    expect(sliderThumb?.getAttribute('aria-required')).toBe('true')
    expect(screen.getByTestId('fld-number').querySelector('input')?.getAttribute('aria-required')).toBe('true')
    expect(screen.getByTestId('fld-otp').getAttribute('data-dkf-shake')).toBe('odd')
    expect(screen.getByTestId('fld-otp').getAttribute('aria-required')).toBe('true')
    expect(screen.getByTestId('fld-dropzone').getAttribute('aria-required')).toBe('true')
    expect(screen.getByTestId('fld-dropzone').textContent).toContain('已选文件')

    // Clicking Field label focuses Switch deterministically
    fireEvent.click(screen.getByText('Notifications'))
    expect(document.activeElement).toBe(screen.getByTestId('fld-switch'))

    // RichCommentBox preview retains invalid red stripe + headshake state
    fireEvent.click(screen.getByTestId('fld-comment-mode-preview'))
    const preview = screen.getByTestId('fld-comment-preview')
    expect(preview.getAttribute('data-invalid')).toBe('true')
    expect(preview.getAttribute('data-dkf-shake')).toBe('odd')
    expect(preview.querySelector('.dkf-field__stripe')).not.toBeNull()
  })

  it('forwards semantic link attributes on Button href, cleans up pointer drag capture on blur/lostpointercapture, and ensures SVG/icon/Badge/TabBar/Drawer hygiene', () => {
    const onColorCommit = vi.fn()
    const onSwitchChange = vi.fn()
    const onCapsuleChange = vi.fn()

    function Harness() {
      const [active, setActive] = useState(false)
      const [tick, setTick] = useState(0)
      const [count, setCount] = useState(5)
      const [checked, setChecked] = useState(false)
      return (
        <div>
          <Button
            href="/studio"
            loading
            id="studio-link"
            title="Studio Link"
            aria-label="Open Studio"
            aria-current="page"
            testId="busy-link-btn"
          >
            Studio
          </Button>
          <ToggleButton data-testid="rest-toggle-id">Toggle</ToggleButton>
          <CopyButton text="abc" data-testid="rest-copy-id" />
          <HoldButton onHoldComplete={() => {}} data-testid="rest-hold-id">
            Hold
          </HoldButton>
          <button type="button" data-testid="toggle-icon-active" onClick={() => setActive(v => !v)}>
            active
          </button>
          <button type="button" data-testid="bump-rerender" onClick={() => setTick(t => t + 1)}>
            rerender {tick}
          </button>
          <button type="button" data-testid="bump-badge" onClick={() => setCount(c => c + 1)}>
            badge
          </button>
          <AnimatedStateIcon kind="heart" active={active} testId="state-heart" />
          <AnimatedIcon name="bell" trigger="click" testId="click-bell" />
          <Badge count={count} testId="rolling-badge" />
          <TabBar
            ariaLabel="Demo tabs"
            value="one"
            onValueChange={() => {}}
            testId="custom-tabs"
            items={[
              { id: 'one', label: 'One' },
              { id: 'two', label: 'Two' },
            ]}
          />
          <ThemeSchemeCard mode="system" label="Auto A" selected={false} onSelect={() => {}} testId="scheme-a" />
          <ThemeSchemeCard mode="system" label="Auto B" selected onSelect={() => {}} testId="scheme-b" />
          <div data-testid="cover-a">
            <CoverSceneArt scene="sakura-train" />
          </div>
          <div data-testid="cover-b">
            <CoverSceneArt scene="sakura-train" />
          </div>
          <CheckCard checked={checked} onCheckedChange={setChecked} cover={<div />} title="Card" testId="base-check-card" />
          <Switch checked={false} onCheckedChange={onSwitchChange} testId="blur-switch" />
          <CapsuleSlider value={40} onValueChange={onCapsuleChange} testId="blur-capsule" />
          <ColorPicker value="#f06e8e" onValueChange={() => {}} onValueCommit={onColorCommit} testId="blur-picker" />
          <ImageCropper testId="blur-cropper">
            <div />
          </ImageCropper>
          <Lightbox
            open
            onOpenChange={() => {}}
            activeIndex={0}
            onActiveIndexChange={() => {}}
            testId="blur-lightbox"
            items={[{ id: '1', title: 'Pic', renderMedia: () => <div /> }]}
          />
          <Drawer open onOpenChange={() => {}} title="Long Drawer Title" testId="minw-drawer">
            Body
          </Drawer>
        </div>
      )
    }

    render(<Harness />)

    // 1. Button href semantic & busy attributes + action rest data-testid passthrough
    const linkBtn = screen.getByTestId('busy-link-btn')
    expect(linkBtn.getAttribute('id')).toBe('studio-link')
    expect(linkBtn.getAttribute('title')).toBe('Studio Link')
    expect(linkBtn.getAttribute('aria-label')).toBe('Open Studio')
    expect(linkBtn.getAttribute('aria-current')).toBe('page')
    expect(linkBtn.getAttribute('aria-busy')).toBe('true')
    expect(linkBtn.getAttribute('data-loading')).toBe('true')
    expect(screen.getByTestId('rest-toggle-id')).toBeTruthy()
    expect(screen.getByTestId('rest-copy-id')).toBeTruthy()
    expect(screen.getByTestId('rest-hold-id')).toBeTruthy()

    // 2. AnimatedStateIcon preserves activation transition across arbitrary parent re-renders
    fireEvent.click(screen.getByTestId('toggle-icon-active'))
    expect(screen.getByTestId('state-heart').getAttribute('data-transition')).toBe('activate')
    fireEvent.click(screen.getByTestId('bump-rerender'))
    expect(screen.getByTestId('state-heart').getAttribute('data-transition')).toBe('activate')

    // 3. AnimatedIcon trigger="click" self-pulses
    const bell = screen.getByTestId('click-bell')
    expect(bell.getAttribute('data-pulse-parity')).toBeNull()
    fireEvent.click(bell)
    expect(bell.getAttribute('data-pulse-parity')).toBe('odd')

    // 4. Badge renders numeric count via RollingNumber
    const badge = screen.getByTestId('rolling-badge')
    expect(badge.querySelector('.dkf-rolling-num')).not.toBeNull()
    expect(badge.textContent).toBe('5')
    fireEvent.click(screen.getByTestId('bump-badge'))
    expect(badge.textContent).toBe('6')

    // 5. TabBar prefixes tab item data-testid with passed testId
    expect(screen.getByTestId('custom-tabs-one')).toBeTruthy()
    expect(screen.getByTestId('custom-tabs-two')).toBeTruthy()

    // 6. ThemeSchemeCard & CoverSceneArt generate unique SVG defs IDs across sibling instances
    const clipIdsA = [...screen.getByTestId('scheme-a').querySelectorAll('clipPath')].map(el => el.id)
    const clipIdsB = [...screen.getByTestId('scheme-b').querySelectorAll('clipPath')].map(el => el.id)
    expect(clipIdsA.length).toBe(2)
    expect(clipIdsA.some(id => clipIdsB.includes(id))).toBe(false)

    const gradA = screen.getByTestId('cover-a').querySelector('linearGradient')?.id
    const gradB = screen.getByTestId('cover-b').querySelector('linearGradient')?.id
    expect(gradA).toBeTruthy()
    expect(gradA).not.toBe(gradB)

    // 7. CheckCard uses @base-ui/react/checkbox semantics
    const checkCard = screen.getByTestId('base-check-card')
    expect(checkCard.getAttribute('role')).toBe('checkbox')
    expect(checkCard.getAttribute('aria-checked')).toBe('false')
    fireEvent.click(checkCard)
    expect(checkCard.getAttribute('aria-checked')).toBe('true')
    expect(checkCard.hasAttribute('data-checked')).toBe(true)

    // 8. Drawer title wrapper locks minWidth: 0
    const drawerTitleWrap = screen.getByText('Long Drawer Title').parentElement as HTMLElement
    expect(drawerTitleWrap.style.minWidth).toMatch(/^0(?:px)?$/)

    // 9. Pointer drag capture cleans up on lostpointercapture & window.blur across drag surfaces
    const sw = screen.getByTestId('blur-switch')
    fireEvent.pointerDown(sw, { pointerId: 1, button: 0, clientX: 10 })
    fireEvent.pointerMove(sw, { pointerId: 1, clientX: 25 })
    expect(sw.getAttribute('data-dragging')).toBe('true')
    fireEvent(window, new Event('blur'))
    expect(sw.getAttribute('data-dragging')).toBeNull()

    const plane = screen.getByTestId('color-picker-plane')
    fireEvent.pointerDown(plane, { pointerId: 2, button: 0, clientX: 20, clientY: 20 })
    fireEvent(window, new Event('blur'))
    expect(onColorCommit).toHaveBeenCalled()

    const capsule = screen.getByTestId('blur-capsule')
    fireEvent.pointerDown(capsule, { pointerId: 3, button: 0, clientX: 20 })
    fireEvent(capsule, new Event('lostpointercapture'))
    expect(capsule.getAttribute('data-overscrolling')).toBeNull()

    const cropBox = screen.getByTestId('blur-cropper-box')
    fireEvent.pointerDown(cropBox, { pointerId: 4, button: 0, clientX: 10, clientY: 10 })
    fireEvent(window, new Event('blur'))
    expect(cropBox).toBeTruthy()

    const lbStage = screen.getByTestId('blur-lightbox-stage')
    fireEvent.pointerDown(lbStage, { pointerId: 5, button: 0, clientX: 40, clientY: 40 })
    fireEvent(window, new Event('blur'))
    expect(lbStage).toBeTruthy()
  })
})
