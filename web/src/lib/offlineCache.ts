/**
 * Policy-Compliant IndexedDB Read-Only Offline Document Cache.
 *
 * Security invariant: Documents protected by watermarks, preview-only restrictions,
 * disabled downloads, or when siteConfig.features.mobileOfflineCacheEnabled is false
 * are STRICTLY refused from offline persistence.
 */

export interface OfflineCachePolicy {
  mobileOfflineCacheEnabled: boolean
  watermarkEnabled?: boolean
  forceWatermark?: boolean
  disableDownload?: boolean
  previewOnly?: boolean
  canDownload?: boolean
}

export interface OfflineDocumentRecord {
  key: string // `${spaceId}:${nodeId}`
  spaceId: string
  nodeId: string
  name: string
  content: string
  mimeType: string
  versionNo?: number
  cachedAt: number
}

const DB_NAME = 'kanri_offline_readonly_v1'
const STORE_NAME = 'documents'
const MAX_CACHED_DOCS = 50

export function canCacheDocumentForOffline(policy: OfflineCachePolicy): boolean {
  if (!policy.mobileOfflineCacheEnabled) return false
  if (policy.watermarkEnabled) return false
  if (policy.forceWatermark) return false
  if (policy.disableDownload) return false
  if (policy.previewOnly) return false
  if (policy.canDownload === false) return false
  return true
}

function docKey(spaceId: string, nodeId: string): string {
  return `${spaceId}:${nodeId}`
}

function openDb(): Promise<IDBDatabase | null> {
  if (typeof indexedDB === 'undefined') return Promise.resolve(null)
  return new Promise((resolve) => {
    try {
      const req = indexedDB.open(DB_NAME, 1)
      req.onupgradeneeded = () => {
        const db = req.result
        if (!db.objectStoreNames.contains(STORE_NAME)) {
          const store = db.createObjectStore(STORE_NAME, { keyPath: 'key' })
          store.createIndex('cachedAt', 'cachedAt', { unique: false })
        }
      }
      req.onsuccess = () => resolve(req.result)
      req.onerror = () => resolve(null)
    } catch {
      resolve(null)
    }
  })
}

export async function saveOfflineDocument(
  record: Omit<OfflineDocumentRecord, 'key' | 'cachedAt'>,
  policy: OfflineCachePolicy,
): Promise<boolean> {
  if (!canCacheDocumentForOffline(policy)) {
    await removeOfflineDocument(record.spaceId, record.nodeId).catch(() => {})
    return false
  }
  const db = await openDb()
  if (!db) return false

  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      const store = tx.objectStore(STORE_NAME)
      const entry: OfflineDocumentRecord = {
        ...record,
        key: docKey(record.spaceId, record.nodeId),
        cachedAt: Date.now(),
      }
      store.put(entry)
      tx.oncomplete = () => {
        void pruneOldEntries(db)
        resolve(true)
      }
      tx.onerror = () => resolve(false)
    } catch {
      resolve(false)
    }
  })
}

async function pruneOldEntries(db: IDBDatabase): Promise<void> {
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      const store = tx.objectStore(STORE_NAME)
      const req = store.getAll()
      req.onsuccess = () => {
        const all = (req.result as OfflineDocumentRecord[]) ?? []
        if (all.length <= MAX_CACHED_DOCS) {
          resolve()
          return
        }
        all.sort((a, b) => b.cachedAt - a.cachedAt)
        for (const stale of all.slice(MAX_CACHED_DOCS)) {
          store.delete(stale.key)
        }
        resolve()
      }
      req.onerror = () => resolve()
    } catch {
      resolve()
    }
  })
}

export async function getOfflineDocument(
  spaceId: string,
  nodeId: string,
): Promise<OfflineDocumentRecord | null> {
  const db = await openDb()
  if (!db) return null
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readonly')
      const req = tx.objectStore(STORE_NAME).get(docKey(spaceId, nodeId))
      req.onsuccess = () => resolve((req.result as OfflineDocumentRecord | undefined) ?? null)
      req.onerror = () => resolve(null)
    } catch {
      resolve(null)
    }
  })
}

export async function listOfflineDocuments(): Promise<OfflineDocumentRecord[]> {
  const db = await openDb()
  if (!db) return []
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readonly')
      const req = tx.objectStore(STORE_NAME).getAll()
      req.onsuccess = () => {
        const rows = (req.result as OfflineDocumentRecord[]) ?? []
        rows.sort((a, b) => b.cachedAt - a.cachedAt)
        resolve(rows)
      }
      req.onerror = () => resolve([])
    } catch {
      resolve([])
    }
  })
}

export async function removeOfflineDocument(spaceId: string, nodeId: string): Promise<void> {
  const db = await openDb()
  if (!db) return
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      tx.objectStore(STORE_NAME).delete(docKey(spaceId, nodeId))
      tx.oncomplete = () => resolve()
      tx.onerror = () => resolve()
    } catch {
      resolve()
    }
  })
}

export async function clearOfflineCache(): Promise<void> {
  const db = await openDb()
  if (!db) return
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      tx.objectStore(STORE_NAME).clear()
      tx.oncomplete = () => resolve()
      tx.onerror = () => resolve()
    } catch {
      resolve()
    }
  })
}
