import { Fragment } from 'react'

/**
 * Safely renders backend search snippets as React elements without innerHTML.
 * Supports `<mark>...</mark>` tags emitted by Bleve/FTS highlighters as well as
 * fallback case-insensitive token highlighting from the user's query.
 */
export function SearchSnippet({ snippet, query }: { snippet?: string; query: string }) {
  if (!snippet) return null

  const clean = snippet.trim()
  if (!clean) return null

  // If backend emitted <mark>...</mark> markers, parse only those segments safely.
  if (clean.includes('<mark>')) {
    const parts = clean.split(/(<mark>[\s\S]*?<\/mark>)/gi)
    return (
      <p className="mt-0.5 line-clamp-2 text-[11px] text-muted-foreground">
        {parts.map((part, idx) => {
          const match = /^<mark>([\s\S]*?)<\/mark>$/i.exec(part)
          if (match) {
            return (
              <mark
                key={idx}
                className="rounded bg-amber-300/40 px-0.5 text-foreground dark:bg-amber-500/30"
              >
                {match[1]}
              </mark>
            )
          }
          return <Fragment key={idx}>{part}</Fragment>
        })}
      </p>
    )
  }

  const tokens = query
    .trim()
    .split(/\s+/)
    .filter((tok) => tok.length >= 2)
    .slice(0, 5)
  if (tokens.length === 0) {
    return <p className="mt-0.5 line-clamp-2 text-[11px] text-muted-foreground">{clean}</p>
  }

  const escaped = tokens.map((tok) => tok.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const pattern = new RegExp(`(${escaped.join('|')})`, 'gi')
  const segments = clean.split(pattern)

  return (
    <p className="mt-0.5 line-clamp-2 text-[11px] text-muted-foreground">
      {segments.map((seg, idx) =>
        idx % 2 === 1 ? (
          <mark
            key={idx}
            className="rounded bg-amber-300/40 px-0.5 text-foreground dark:bg-amber-500/30"
          >
            {seg}
          </mark>
        ) : (
          <Fragment key={idx}>{seg}</Fragment>
        ),
      )}
    </p>
  )
}
