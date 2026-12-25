import { Button } from '@kanri/design-system/office'
import dagre from '@dagrejs/dagre'
import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  type Edge,
  type Node,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { Maximize2, Network, Workflow } from 'lucide-react'
import { Transformer } from 'markmap-lib'
import { Markmap } from 'markmap-view'
import { useTranslation } from 'react-i18next'
import { useEffect, useMemo, useRef, useState } from 'react'

const transformer = new Transformer()

interface MindNotesViewProps {
  markdown: string
  title: string
}

function buildDagreFlowGraph(
  markdown: string,
  fallbackTitle: string,
): { nodes: Node[]; edges: Edge[] } {
  const g = new dagre.graphlib.Graph()
  g.setGraph({ rankdir: 'LR', nodesep: 28, ranksep: 64 })
  g.setDefaultEdgeLabel(() => ({}))

  const rawNodes: Array<{ id: string; label: string; level: number }> = [
    { id: 'root', label: fallbackTitle || 'Document', level: 0 },
  ]
  const rawEdges: Array<{ id: string; source: string; target: string }> = []
  const stack: Array<{ id: string; level: number }> = [{ id: 'root', level: 0 }]

  let inCode = false
  let idx = 0
  for (const raw of markdown.replace(/\r\n/g, '\n').split('\n')) {
    if (raw.trim().startsWith('```')) {
      inCode = !inCode
      continue
    }
    if (inCode) continue
    const m = /^(#{1,4})\s+(.+)$/.exec(raw.trim())
    if (!m) continue
    const level = m[1]!.length
    const label = m[2]!.replace(/[*_`~]/g, '').trim()
    if (!label) continue
    const id = `h-${idx++}`
    rawNodes.push({ id, label, level })
    while (stack.length > 1 && stack[stack.length - 1]!.level >= level) {
      stack.pop()
    }
    const parent = stack[stack.length - 1]!
    rawEdges.push({ id: `e-${parent.id}-${id}`, source: parent.id, target: id })
    stack.push({ id, level })
  }

  for (const n of rawNodes) {
    g.setNode(n.id, { width: 196, height: 40 })
  }
  for (const e of rawEdges) {
    g.setEdge(e.source, e.target)
  }
  dagre.layout(g)

  const nodes: Node[] = rawNodes.map((n) => {
    const pos = g.node(n.id)
    return {
      id: n.id,
      position: { x: (pos?.x ?? 0) - 98, y: (pos?.y ?? 0) - 20 },
      data: { label: n.label },
      style: {
        width: 196,
        borderRadius: 10,
        padding: '8px 12px',
        fontSize: 12,
        fontWeight: n.level === 0 ? 600 : 500,
        background: n.level === 0 ? 'var(--primary)' : 'var(--background)',
        color: n.level === 0 ? 'var(--primary-foreground)' : 'var(--foreground)',
        border: '1px solid var(--border)',
      },
    }
  })

  const edges: Edge[] = rawEdges.map((e) => ({
    id: e.id,
    source: e.source,
    target: e.target,
    type: 'smoothstep',
    animated: false,
  }))

  return { nodes, edges }
}

export function MindNotesView({ markdown, title }: MindNotesViewProps) {
  const { t } = useTranslation('kanri')
  const [engine, setEngine] = useState<'markmap' | 'flow'>('markmap')
  const svgRef = useRef<SVGSVGElement | null>(null)
  const mmRef = useRef<Markmap | null>(null)

  const normalizedMarkdown = useMemo(() => {
    const trimmed = markdown.trim()
    if (!trimmed) return `# ${title || 'Untitled'}`
    if (/^#\s+/m.test(trimmed)) return trimmed
    return `# ${title || 'Untitled'}\n\n${trimmed}`
  }, [markdown, title])

  useEffect(() => {
    if (engine !== 'markmap' || !svgRef.current) return
    const { root } = transformer.transform(normalizedMarkdown)
    if (!mmRef.current) {
      mmRef.current = Markmap.create(svgRef.current, { duration: 220 })
    }
    mmRef.current.setData(root)
    void mmRef.current.fit()
  }, [engine, normalizedMarkdown])

  useEffect(() => {
    return () => {
      mmRef.current?.destroy()
      mmRef.current = null
    }
  }, [engine])

  const flowGraph = useMemo(
    () => (engine === 'flow' ? buildDagreFlowGraph(normalizedMarkdown, title) : null),
    [engine, normalizedMarkdown, title],
  )

  return (
    <div className="space-y-2 rounded-2xl border bg-card p-3" data-testid="mind-notes-view">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex rounded-lg border bg-muted/40 p-0.5">
          <button
            type="button"
            onClick={() => setEngine('markmap')}
            className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
              engine === 'markmap'
                ? 'bg-background text-foreground shadow-xs'
                : 'text-muted-foreground hover:text-foreground'
            }`}
          >
            <Network className="size-3.5" />
            {t('suites.mindMap')}
          </button>
          <button
            type="button"
            onClick={() => setEngine('flow')}
            className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
              engine === 'flow'
                ? 'bg-background text-foreground shadow-xs'
                : 'text-muted-foreground hover:text-foreground'
            }`}
          >
            <Workflow className="size-3.5" />
            {t('suites.mindOutline')}
          </button>
        </div>

        {engine === 'markmap' && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 gap-1 text-xs"
            onClick={() => void mmRef.current?.fit()}
          >
            <Maximize2 className="size-3.5" />
            Fit
          </Button>
        )}
      </div>

      {engine === 'markmap' ? (
        <div className="h-[62vh] w-full overflow-hidden rounded-xl border bg-background">
          <svg ref={svgRef} className="h-full w-full" />
        </div>
      ) : (
        <div className="h-[62vh] w-full overflow-hidden rounded-xl border bg-background">
          <ReactFlow nodes={flowGraph?.nodes ?? []} edges={flowGraph?.edges ?? []} fitView>
            <Background gap={16} size={1} />
            <Controls />
            <MiniMap pannable zoomable />
          </ReactFlow>
        </div>
      )}
    </div>
  )
}
