export interface LocalDraftRecord {
  key: string
  spaceId: string
  nodeId: string
  baseVersionNo: number
  content: string
  updatedAt: number
}

const DB_NAME = 'kanri-cloud-doc-drafts'
const STORE_NAME = 'drafts'
const LS_PREFIX = 'kanri-cloud-draft:'

function draftKey(spaceId: string, nodeId: string): string {
  return `${spaceId}:${nodeId}`
}

function openDraftDB(): Promise<IDBDatabase | null> {
  if (typeof indexedDB === 'undefined') return Promise.resolve(null)
  return new Promise((resolve) => {
    try {
      const req = indexedDB.open(DB_NAME, 1)
      req.onupgradeneeded = () => {
        const db = req.result
        if (!db.objectStoreNames.contains(STORE_NAME)) {
          db.createObjectStore(STORE_NAME, { keyPath: 'key' })
        }
      }
      req.onsuccess = () => resolve(req.result)
      req.onerror = () => resolve(null)
    } catch {
      resolve(null)
    }
  })
}

export async function saveLocalDraft(
  spaceId: string,
  nodeId: string,
  baseVersionNo: number,
  content: string,
): Promise<void> {
  const key = draftKey(spaceId, nodeId)
  const record: LocalDraftRecord = {
    key,
    spaceId,
    nodeId,
    baseVersionNo,
    content,
    updatedAt: Date.now(),
  }
  const db = await openDraftDB()
  if (db) {
    try {
      await new Promise<void>((resolve, reject) => {
        const tx = db.transaction(STORE_NAME, 'readwrite')
        tx.objectStore(STORE_NAME).put(record)
        tx.oncomplete = () => resolve()
        tx.onerror = () => reject(tx.error)
      })
      db.close()
      return
    } catch {
      db.close()
    }
  }
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(LS_PREFIX + key, JSON.stringify(record))
    } catch {
      // Ignore quota errors
    }
  }
}

export async function loadLocalDraft(
  spaceId: string,
  nodeId: string,
): Promise<LocalDraftRecord | null> {
  const key = draftKey(spaceId, nodeId)
  const db = await openDraftDB()
  if (db) {
    try {
      const rec = await new Promise<LocalDraftRecord | null>((resolve) => {
        const tx = db.transaction(STORE_NAME, 'readonly')
        const req = tx.objectStore(STORE_NAME).get(key)
        req.onsuccess = () => resolve((req.result as LocalDraftRecord | undefined) ?? null)
        req.onerror = () => resolve(null)
      })
      db.close()
      if (rec) return rec
    } catch {
      db.close()
    }
  }
  if (typeof window !== 'undefined') {
    try {
      const raw = window.localStorage.getItem(LS_PREFIX + key)
      if (!raw) return null
      return JSON.parse(raw) as LocalDraftRecord
    } catch {
      return null
    }
  }
  return null
}

export async function clearLocalDraft(spaceId: string, nodeId: string): Promise<void> {
  const key = draftKey(spaceId, nodeId)
  const db = await openDraftDB()
  if (db) {
    try {
      await new Promise<void>((resolve) => {
        const tx = db.transaction(STORE_NAME, 'readwrite')
        tx.objectStore(STORE_NAME).delete(key)
        tx.oncomplete = () => resolve()
        tx.onerror = () => resolve()
      })
      db.close()
    } catch {
      db.close()
    }
  }
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.removeItem(LS_PREFIX + key)
    } catch {
      // Ignore storage errors
    }
  }
}
