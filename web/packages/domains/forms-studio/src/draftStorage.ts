import { createWebStoragePort } from '@kanri/host-ports'

const storage = createWebStoragePort('kanri:web:')

export interface FormDraftSnapshot {
  answers: Record<string, unknown>
  pageIndex: number
  updatedAt: number
}

/**
 * Persists respondent progress per shareToken via @kanri/host-ports so
 * browser refreshes or auth redirects never lose filled answers.
 */
export function loadFormDraft(shareToken: string): FormDraftSnapshot | null {
  return storage.peekJSON?.<FormDraftSnapshot>(`form:draft:${shareToken}`) ?? null
}

export function saveFormDraft(shareToken: string, answers: Record<string, unknown>, pageIndex: number): void {
  void storage
    .setJSON(`form:draft:${shareToken}`, {
      answers,
      pageIndex,
      updatedAt: Date.now(),
    })
    .catch(() => {})
}

export function clearFormDraft(shareToken: string): void {
  void storage.remove(`form:draft:${shareToken}`).catch(() => {})
}
