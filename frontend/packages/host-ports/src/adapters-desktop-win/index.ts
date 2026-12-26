import {
  createWebHostPorts,
  generateClientUUIDv7,
  type CreateWebAuthPortOptions,
} from '../adapters-web/index.ts'
import type {
  DeepLinkEvent,
  HostPorts,
  LocalFirstVaultPort,
  OfflineNodeDraft,
  WindowChromePort,
} from '../ports/index.ts'

interface KanriWailsBridge {
  readonly minimize?: () => Promise<void>
  readonly toggleMaximize?: () => Promise<void>
  readonly closeToTray?: () => Promise<void>
  readonly openWorkspaceWindow?: (target?: DeepLinkEvent) => Promise<void>
  readonly revealInExplorer?: (spaceId: string, nodeId?: string) => Promise<void>
  readonly onDeepLink?: (cb: (ev: DeepLinkEvent) => void) => () => void
  readonly enqueueOfflineNode?: (draft: OfflineNodeDraft) => Promise<void>
  readonly listPendingOfflineNodes?: (spaceId?: string) => Promise<OfflineNodeDraft[]>
  readonly markOfflineNodesReconciled?: (ids: string[]) => Promise<void>
  readonly readDocWAL?: (roomKey: string) => Promise<string | null>
  readonly writeDocWAL?: (roomKey: string, state: string) => Promise<void>
  readonly wipeAllLocalVaultData?: () => Promise<void>
}

function getWailsBridge(): KanriWailsBridge | null {
  if (typeof window === 'undefined') return null
  const g = window as unknown as { readonly __KANRI_WAILS__?: KanriWailsBridge }
  return g.__KANRI_WAILS__ ?? null
}

export interface CreateDesktopWinHostPortsOptions extends CreateWebAuthPortOptions {
  readonly windowRole?: 'workspace' | 'tray'
}

export function createDesktopWinHostPorts(options: CreateDesktopWinHostPortsOptions = {}): HostPorts {
  const base = createWebHostPorts({
    ...options,
    tokenDelivery: options.tokenDelivery ?? 'bearer',
  })
  const windowRole = options.windowRole ?? 'workspace'
  const disabledSpaces = new Set<string>()

  const windowChrome: WindowChromePort = {
    isDesktopHost: true,
    windowRole,
    async minimize() {
      await getWailsBridge()?.minimize?.()
    },
    async toggleMaximize() {
      await getWailsBridge()?.toggleMaximize?.()
    },
    async closeToTray() {
      await getWailsBridge()?.closeToTray?.()
    },
    async openWorkspaceWindow(target?: DeepLinkEvent) {
      await getWailsBridge()?.openWorkspaceWindow?.(target)
    },
    async revealInExplorer(spaceId: string, nodeId?: string) {
      await getWailsBridge()?.revealInExplorer?.(spaceId, nodeId)
    },
    subscribeDeepLinks(listener: (event: DeepLinkEvent) => void) {
      const unsub = getWailsBridge()?.onDeepLink?.(listener)
      return unsub ?? (() => {})
    },
  }

  const localVault: LocalFirstVaultPort = {
    supportsOfflineCreate: true,
    async isSpaceOfflineAllowed(spaceId: string) {
      return !disabledSpaces.has(spaceId)
    },
    async setSpaceOfflinePolicy(spaceId: string, disableOfflineCache: boolean) {
      if (disableOfflineCache) {
        disabledSpaces.add(spaceId)
      } else {
        disabledSpaces.delete(spaceId)
      }
    },
    generateUUIDv7: generateClientUUIDv7,
    async enqueueOfflineNode(draft: OfflineNodeDraft) {
      if (disabledSpaces.has(draft.spaceId)) return
      const bridge = getWailsBridge()
      if (bridge?.enqueueOfflineNode) {
        await bridge.enqueueOfflineNode(draft)
        return
      }
      await base.localVault.enqueueOfflineNode(draft)
    },
    async listPendingOfflineNodes(spaceId?: string) {
      const bridge = getWailsBridge()
      if (bridge?.listPendingOfflineNodes) {
        return bridge.listPendingOfflineNodes(spaceId)
      }
      return base.localVault.listPendingOfflineNodes(spaceId)
    },
    async markOfflineNodesReconciled(ids: string[]) {
      const bridge = getWailsBridge()
      if (bridge?.markOfflineNodesReconciled) {
        await bridge.markOfflineNodesReconciled(ids)
        return
      }
      await base.localVault.markOfflineNodesReconciled(ids)
    },
    async readDocWAL(roomKey: string) {
      const bridge = getWailsBridge()
      if (bridge?.readDocWAL) {
        return bridge.readDocWAL(roomKey)
      }
      return base.localVault.readDocWAL(roomKey)
    },
    async writeDocWAL(roomKey: string, state: string) {
      const bridge = getWailsBridge()
      if (bridge?.writeDocWAL) {
        await bridge.writeDocWAL(roomKey, state)
        return
      }
      await base.localVault.writeDocWAL(roomKey, state)
    },
    async wipeAllLocalVaultData() {
      disabledSpaces.clear()
      await getWailsBridge()?.wipeAllLocalVaultData?.()
      await base.localVault.wipeAllLocalVaultData()
    },
  }

  return {
    ...base,
    auth: {
      ...base.auth,
      platform: 'desktop',
      getPlatformHeader() {
        return 'desktop-win'
      },
    },
    viewport: {
      ...base.viewport,
      getWindowChromeMetrics() {
        return {
          isFrameless: true,
          titleBarHeight: windowRole === 'workspace' ? 40 : 36,
          leadingControlsInset: 0,
          trailingControlsInset: windowRole === 'workspace' ? 138 : 44,
        }
      },
    },
    windowChrome,
    localVault,
  }
}
