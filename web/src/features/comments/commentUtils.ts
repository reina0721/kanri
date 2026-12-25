import type { NodeComment } from '@kanri/contracts-sdk'

export interface ActiveMentionMatch {
  query: string
  start: number
  end: number
}

const ACTIVE_MENTION_RE = /(?:^|[\s(（[【,;，；])@([A-Za-z0-9._-]{0,32})$/

export function detectActiveMention(text: string, caretPos: number): ActiveMentionMatch | null {
  if (caretPos < 0 || caretPos > text.length) return null
  const before = text.slice(0, caretPos)
  const match = ACTIVE_MENTION_RE.exec(before)
  if (!match) return null
  const query = match[1] ?? ''
  const atIndex = caretPos - query.length - 1
  if (atIndex < 0 || text[atIndex] !== '@') return null
  return {
    query,
    start: atIndex,
    end: caretPos,
  }
}

export interface CommentThread {
  root: NodeComment
  replies: NodeComment[]
}

export function assembleCommentThreads(items: NodeComment[]): CommentThread[] {
  const byId = new Map<string, NodeComment>()
  for (const item of items) {
    byId.set(item.commentId, item)
  }

  const resolveRootId = (comment: NodeComment): string => {
    const visited = new Set<string>([comment.commentId])
    let cur = comment
    while (
      cur.parentCommentId &&
      byId.has(cur.parentCommentId) &&
      !visited.has(cur.parentCommentId)
    ) {
      visited.add(cur.parentCommentId)
      cur = byId.get(cur.parentCommentId)!
    }
    return cur.commentId
  }

  const roots: NodeComment[] = []
  const repliesByRoot = new Map<string, NodeComment[]>()

  for (const item of items) {
    const rootId = resolveRootId(item)
    if (rootId === item.commentId) {
      roots.push(item)
    } else {
      const bucket = repliesByRoot.get(rootId) ?? []
      bucket.push(item)
      repliesByRoot.set(rootId, bucket)
    }
  }

  return roots.map((root) => ({
    root,
    replies: repliesByRoot.get(root.commentId) ?? [],
  }))
}
