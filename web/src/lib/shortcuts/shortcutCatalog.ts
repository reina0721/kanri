import type { HotKeyDefinition } from '@/stores/hotkeys'

const KEY_MAP: Record<string, { keyCombo: string; mode: string[] }> = {
  'dialog.close': { keyCombo: 'Escape', mode: ['dialog'] },
  'editor.save': { keyCombo: 'Mod+s', mode: ['edit'] },
}

export function createHotkeyDefinition(
  id: string,
  action: () => void,
  opts?: { enabled?: boolean; shouldHandle?: () => boolean },
): HotKeyDefinition {
  const entry = KEY_MAP[id] ?? { keyCombo: 'Escape', mode: ['dialog', 'view', 'edit'] }
  return {
    keyCombo: entry.keyCombo,
    mode: entry.mode,
    enabled: opts?.enabled ?? true,
    shouldHandle: opts?.shouldHandle,
    action,
  }
}
