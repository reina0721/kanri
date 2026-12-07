export interface FlatPageSearchItem {
  id: string
  title: string
  path: string
  breadcrumb: string
}

export function searchFlatPageSearchItems(
  items: FlatPageSearchItem[],
  query: string,
  limit = 20,
  _options?: Record<string, unknown>,
): FlatPageSearchItem[] {
  const q = query.trim().toLowerCase()
  const out: FlatPageSearchItem[] = []
  for (const item of items) {
    if (!q || item.title.toLowerCase().includes(q) || item.path.toLowerCase().includes(q)) {
      out.push(item)
      if (out.length >= limit) break
    }
  }
  return out
}
