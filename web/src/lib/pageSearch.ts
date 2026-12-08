export interface FlatPageSearchItem {
  id: string
  title: string
  path: string
  breadcrumb: string
}

export interface FlatPageSearchOptions {
  pathStartsWithScore?: number
}

export function searchFlatPageSearchItems(
  items: FlatPageSearchItem[],
  query: string,
  limit = 20,
  options?: FlatPageSearchOptions,
): FlatPageSearchItem[] {
  const q = query.trim().toLowerCase()
  const pathBoost = options?.pathStartsWithScore ?? 500
  const scored: { item: FlatPageSearchItem; score: number }[] = []

  for (const item of items) {
    const titleLower = item.title.toLowerCase()
    const pathLower = item.path.toLowerCase()
    if (!q) {
      scored.push({ item, score: 1 })
      continue
    }
    let score = 0
    if (titleLower === q) score = 1000
    else if (titleLower.startsWith(q)) score = 900
    else if (pathLower.startsWith(q)) score = pathBoost
    else if (titleLower.includes(q)) score = 400
    else if (pathLower.includes(q)) score = 200
    if (score > 0) {
      scored.push({ item, score })
    }
  }

  scored.sort((a, b) => b.score - a.score)
  return scored.slice(0, limit).map((s) => s.item)
}
