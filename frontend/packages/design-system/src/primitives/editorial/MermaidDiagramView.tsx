import { useId, useMemo, useState } from 'react'
import { CopyButton } from '../actions/CopyButton.tsx'
import { PillSwitcher } from '../navigation/PillSwitcher.tsx'

export const MAX_MERMAID_SOURCE_BYTES = 32 * 1024

interface FlowNode {
  readonly id: string
  readonly label: string
  readonly shape: 'rect' | 'round' | 'diamond' | 'circle'
  readonly col: number
  readonly row: number
  readonly x: number
  readonly y: number
  readonly w: number
  readonly h: number
}

interface FlowEdge {
  readonly from: string
  readonly to: string
  readonly label?: string
  readonly dashed: boolean
  readonly thick: boolean
}

interface SequenceActor {
  readonly id: string
  readonly label: string
  readonly x: number
}

interface SequenceMsg {
  readonly fromIdx: number
  readonly toIdx: number
  readonly label: string
  readonly dashed: boolean
  readonly y: number
}

type ParsedDiagram =
  | {
      readonly kind: 'flowchart'
      readonly direction: 'LR' | 'TD'
      readonly width: number
      readonly height: number
      readonly nodes: readonly FlowNode[]
      readonly edges: readonly FlowEdge[]
    }
  | {
      readonly kind: 'sequence'
      readonly width: number
      readonly height: number
      readonly actors: readonly SequenceActor[]
      readonly messages: readonly SequenceMsg[]
    }
  | {
      readonly kind: 'fallback'
      readonly reason: string
    }

function parseNodeToken(raw: string): {
  readonly id: string
  readonly label?: string
  readonly shape?: FlowNode['shape']
} {
  const trimmed = raw.trim()
  const circleMatch = /^([A-Za-z0-9_.-]+)\(\((.+)\)\)$/.exec(trimmed)
  if (circleMatch?.[1]) {
    return { id: circleMatch[1], label: circleMatch[2]?.replace(/^"|"$/g, ''), shape: 'circle' }
  }
  const diamondMatch = /^([A-Za-z0-9_.-]+)\{(.+)\}$/.exec(trimmed)
  if (diamondMatch?.[1]) {
    return { id: diamondMatch[1], label: diamondMatch[2]?.replace(/^"|"$/g, ''), shape: 'diamond' }
  }
  const roundMatch = /^([A-Za-z0-9_.-]+)\((.+)\)$/.exec(trimmed)
  if (roundMatch?.[1]) {
    return { id: roundMatch[1], label: roundMatch[2]?.replace(/^"|"$/g, ''), shape: 'round' }
  }
  const rectMatch = /^([A-Za-z0-9_.-]+)\[(.+)\]$/.exec(trimmed)
  if (rectMatch?.[1]) {
    return { id: rectMatch[1], label: rectMatch[2]?.replace(/^"|"$/g, ''), shape: 'rect' }
  }
  return { id: trimmed.replace(/[^A-Za-z0-9_.-]/g, '') || 'node' }
}

function parseMermaidDiagram(source: string): ParsedDiagram {
  const byteLen = new TextEncoder().encode(source).byteLength
  if (byteLen > MAX_MERMAID_SOURCE_BYTES) {
    return { kind: 'fallback', reason: '图表源码超出 32 KiB 安全渲染上限，已切换至纯文本源码视图' }
  }
  const lines = source
    .replace(/\r\n/g, '\n')
    .split('\n')
    .map(l => l.trim())
    .filter(l => l.length > 0 && !l.startsWith('%%'))

  if (lines.length === 0) {
    return { kind: 'fallback', reason: '空白图表定义' }
  }

  const header = lines[0] ?? ''

  // 1. Sequence Diagram
  if (/^sequenceDiagram\b/i.test(header)) {
    const actorMap = new Map<string, string>()
    const rawMsgs: Array<{ from: string; to: string; label: string; dashed: boolean }> = []

    for (const line of lines.slice(1)) {
      const partMatch = /^(?:participant|actor)\s+([A-Za-z0-9_.-]+)(?:\s+as\s+(.+))?$/i.exec(line)
      if (partMatch?.[1]) {
        actorMap.set(partMatch[1], (partMatch[2] ?? partMatch[1]).trim().replace(/^"|"$/g, ''))
        continue
      }
      const msgMatch = /^([A-Za-z0-9_.-]+)\s*(-->>|->>|-->|->)\s*([A-Za-z0-9_.-]+)\s*:\s*(.+)$/.exec(line)
      if (msgMatch?.[1] && msgMatch[3]) {
        if (!actorMap.has(msgMatch[1])) actorMap.set(msgMatch[1], msgMatch[1])
        if (!actorMap.has(msgMatch[3])) actorMap.set(msgMatch[3], msgMatch[3])
        rawMsgs.push({
          from: msgMatch[1],
          to: msgMatch[3],
          dashed: (msgMatch[2] ?? '').startsWith('--'),
          label: (msgMatch[4] ?? '').trim(),
        })
      }
    }

    if (actorMap.size === 0) {
      return { kind: 'fallback', reason: '未识别到时序图参与者' }
    }

    const actorGap = 176
    const actors: SequenceActor[] = [...actorMap.entries()].map(([id, label], idx) => ({
      id,
      label,
      x: 96 + idx * actorGap,
    }))
    const idxById = new Map(actors.map((a, idx) => [a.id, idx]))
    const messages: SequenceMsg[] = rawMsgs.map((m, mIdx) => ({
      fromIdx: idxById.get(m.from) ?? 0,
      toIdx: idxById.get(m.to) ?? 0,
      label: m.label,
      dashed: m.dashed,
      y: 94 + mIdx * 54,
    }))

    return {
      kind: 'sequence',
      width: Math.max(360, (actors.length - 1) * actorGap + 192),
      height: Math.max(180, 124 + messages.length * 54),
      actors,
      messages,
    }
  }

  // 2. Flowchart / Graph / State Diagram
  const flowHeader = /^(?:flowchart|graph|stateDiagram(?:-v2)?)\s*(TD|TB|LR|RL|BT)?/i.exec(header)
  if (!flowHeader) {
    return { kind: 'fallback', reason: '当前语法以源码模式安全展示' }
  }

  const rawDir = (flowHeader[1] ?? 'TD').toUpperCase()
  const direction: 'LR' | 'TD' = rawDir === 'LR' || rawDir === 'RL' ? 'LR' : 'TD'
  const nodeMeta = new Map<string, { label: string; shape: FlowNode['shape'] }>()
  const edges: FlowEdge[] = []

  const registerToken = (tok: ReturnType<typeof parseNodeToken>) => {
    const prev = nodeMeta.get(tok.id)
    nodeMeta.set(tok.id, {
      label: tok.label ?? prev?.label ?? tok.id,
      shape: tok.shape ?? prev?.shape ?? 'rect',
    })
  }

  for (const line of lines.slice(1)) {
    if (/^(?:subgraph|end|direction|classDef|class|style)\b/i.test(line)) continue
    const edgeMatch =
      /^(.+?)\s*(-\.->|==>|--\s*[^->]+\s*-->|-->(?:\|[^|]+\|)?|---)\s*(.+)$/.exec(line)
    if (edgeMatch?.[1] && edgeMatch[3]) {
      const left = parseNodeToken(edgeMatch[1])
      const arrowRaw = edgeMatch[2] ?? '-->'
      let rightRaw = edgeMatch[3].trim()
      let label: string | undefined

      const pipeLabel = /^\|([^|]+)\|\s*(.+)$/.exec(rightRaw)
      if (pipeLabel?.[1] && pipeLabel[2]) {
        label = pipeLabel[1].trim()
        rightRaw = pipeLabel[2].trim()
      } else {
        const inlinePipe = /\|([^|]+)\|$/.exec(arrowRaw)
        if (inlinePipe?.[1]) {
          label = inlinePipe[1].trim()
        } else {
          const midText = /^--\s*(.+?)\s*-->$/.exec(arrowRaw)
          if (midText?.[1]) label = midText[1].trim()
        }
      }

      const right = parseNodeToken(rightRaw)
      registerToken(left)
      registerToken(right)
      edges.push({
        from: left.id,
        to: right.id,
        label,
        dashed: arrowRaw.includes('-.'),
        thick: arrowRaw.startsWith('=='),
      })
    } else {
      const single = parseNodeToken(line)
      if (single.id) registerToken(single)
    }
  }

  if (nodeMeta.size === 0) {
    return { kind: 'fallback', reason: '未识别到流程图节点' }
  }

  // Compute DAG rank layers for clean deterministic layout
  const inDegree = new Map<string, number>()
  const adj = new Map<string, string[]>()
  for (const id of nodeMeta.keys()) {
    inDegree.set(id, 0)
    adj.set(id, [])
  }
  for (const e of edges) {
    if (e.from !== e.to) {
      adj.get(e.from)?.push(e.to)
      inDegree.set(e.to, (inDegree.get(e.to) ?? 0) + 1)
    }
  }

  const rankOf = new Map<string, number>()
  const queue: string[] = []
  for (const [id, deg] of inDegree.entries()) {
    if (deg === 0) {
      rankOf.set(id, 0)
      queue.push(id)
    }
  }
  while (queue.length > 0) {
    const cur = queue.shift()!
    const curRank = rankOf.get(cur) ?? 0
    for (const nxt of adj.get(cur) ?? []) {
      const candidate = curRank + 1
      if ((rankOf.get(nxt) ?? -1) < candidate && candidate < nodeMeta.size) {
        rankOf.set(nxt, candidate)
      }
      const nextDeg = (inDegree.get(nxt) ?? 1) - 1
      inDegree.set(nxt, nextDeg)
      if (nextDeg === 0) queue.push(nxt)
    }
  }
  for (const id of nodeMeta.keys()) {
    if (!rankOf.has(id)) rankOf.set(id, 0)
  }

  const layers = new Map<number, string[]>()
  for (const [id, r] of rankOf.entries()) {
    const arr = layers.get(r) ?? []
    arr.push(id)
    layers.set(r, arr)
  }

  const maxPerLayer = Math.max(1, ...[...layers.values()].map(arr => arr.length))
  const totalLayers = Math.max(1, ...layers.keys()) + 1
  const nodeW = 148
  const nodeH = 44
  const gapPrimary = 104
  const gapCross = 74

  const nodes: FlowNode[] = []
  for (const [layerIdx, ids] of layers.entries()) {
    ids.forEach((id, slotIdx) => {
      const meta = nodeMeta.get(id)!
      const crossOffset =
        (maxPerLayer - ids.length) * ((direction === 'LR' ? nodeH : nodeW) + gapCross) * 0.5
      const x =
        direction === 'LR'
          ? 36 + layerIdx * (nodeW + gapPrimary)
          : 36 + crossOffset + slotIdx * (nodeW + gapCross)
      const y =
        direction === 'LR'
          ? 32 + crossOffset + slotIdx * (nodeH + gapCross)
          : 32 + layerIdx * (nodeH + gapPrimary)
      nodes.push({
        id,
        label: meta.label,
        shape: meta.shape,
        col: direction === 'LR' ? layerIdx : slotIdx,
        row: direction === 'LR' ? slotIdx : layerIdx,
        x,
        y,
        w: nodeW,
        h: nodeH,
      })
    })
  }

  const width =
    direction === 'LR'
      ? 72 + totalLayers * nodeW + Math.max(0, totalLayers - 1) * gapPrimary
      : 72 + maxPerLayer * nodeW + Math.max(0, maxPerLayer - 1) * gapCross
  const height =
    direction === 'LR'
      ? 64 + maxPerLayer * nodeH + Math.max(0, maxPerLayer - 1) * gapCross
      : 64 + totalLayers * nodeH + Math.max(0, totalLayers - 1) * gapPrimary

  return {
    kind: 'flowchart',
    direction,
    width: Math.max(320, width),
    height: Math.max(120, height),
    nodes,
    edges,
  }
}

export interface MermaidDiagramViewProps {
  readonly code: string
  readonly diagramLabel?: string
  readonly sourceLabel?: string
  readonly testId?: string
}

/**
 * Sandboxed Scriptless SVG Diagram Renderer (`<= 32 KiB`):
 * - Renders `flowchart / graph / stateDiagram` and `sequenceDiagram` directly into pure React `<svg>`
 *   primitives styled with `--dkf-*` tokens (zero `<script>`, zero `<foreignObject>`, zero XSS vectors).
 * - Includes a zero-CLS `Diagram ⇄ Source` switcher and raw Mermaid copy button.
 */
export function MermaidDiagramView({
  code,
  diagramLabel = '图表',
  sourceLabel = '源码',
  testId = 'mermaid-diagram-view',
}: MermaidDiagramViewProps) {
  const markerId = useId().replace(/:/g, '')
  const parsed = useMemo(() => parseMermaidDiagram(code), [code])
  const [tab, setTab] = useState<'diagram' | 'source'>('diagram')

  const effectiveTab = parsed.kind === 'fallback' ? 'source' : tab
  const nodeById = useMemo(() => {
    if (parsed.kind !== 'flowchart') return new Map<string, FlowNode>()
    return new Map(parsed.nodes.map(n => [n.id, n]))
  }, [parsed])

  return (
    <div className="dkf-mermaid-card" data-testid={testId}>
      <div className="dkf-mermaid-card__head">
        <div className="dkf-mermaid-card__title">
          <span className="dkf-mermaid-card__badge">Mermaid</span>
          {parsed.kind === 'fallback' ? (
            <span className="dkf-mermaid-card__hint">{parsed.reason}</span>
          ) : null}
        </div>
        <div className="dkf-mermaid-card__controls">
          {parsed.kind !== 'fallback' ? (
            <PillSwitcher<'diagram' | 'source'>
              size="sm"
              tone="soft"
              ariaLabel="Mermaid view mode"
              value={effectiveTab}
              onValueChange={setTab}
              options={[
                { id: 'diagram', label: diagramLabel },
                { id: 'source', label: sourceLabel },
              ]}
            />
          ) : null}
          <CopyButton size="sm" value={code} label={sourceLabel} />
        </div>
      </div>

      {effectiveTab === 'diagram' && parsed.kind === 'flowchart' ? (
        <div className="dkf-mermaid-card__canvas">
          <svg
            className="dkf-mermaid-svg"
            viewBox={`0 0 ${parsed.width} ${parsed.height}`}
            role="img"
            aria-label="Mermaid flowchart diagram"
          >
            <defs>
              <marker
                id={`arrow-${markerId}`}
                viewBox="0 0 10 10"
                refX="9"
                refY="5"
                markerWidth="6.5"
                markerHeight="6.5"
                orient="auto-start-reverse"
              >
                <path d="M 0 1.5 L 10 5 L 0 8.5 z" fill="var(--dkf-accent)" />
              </marker>
            </defs>

            {parsed.edges.map((edge, idx) => {
              const from = nodeById.get(edge.from)
              const to = nodeById.get(edge.to)
              if (!from || !to) return null
              const x1 = parsed.direction === 'LR' ? from.x + from.w : from.x + from.w / 2
              const y1 = parsed.direction === 'LR' ? from.y + from.h / 2 : from.y + from.h
              const x2 = parsed.direction === 'LR' ? to.x : to.x + to.w / 2
              const y2 = parsed.direction === 'LR' ? to.y + to.h / 2 : to.y
              const mx = (x1 + x2) / 2
              const my = (y1 + y2) / 2
              const d =
                parsed.direction === 'LR'
                  ? `M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`
                  : `M ${x1} ${y1} C ${x1} ${my}, ${x2} ${my}, ${x2} ${y2}`
              return (
                <g key={`edge-${idx}`}>
                  <path
                    d={d}
                    fill="none"
                    stroke="var(--dkf-accent)"
                    strokeWidth={edge.thick ? 2.4 : 1.75}
                    strokeDasharray={edge.dashed ? '5 4' : undefined}
                    markerEnd={`url(#arrow-${markerId})`}
                  />
                  {edge.label ? (
                    <g transform={`translate(${mx}, ${my})`}>
                      <rect
                        x={-Math.max(24, edge.label.length * 5.5)}
                        y={-11}
                        width={Math.max(48, edge.label.length * 11)}
                        height={22}
                        rx={11}
                        fill="var(--dkf-surface-elevated)"
                      />
                      <text
                        textAnchor="middle"
                        dominantBaseline="central"
                        fill="var(--dkf-text-2)"
                        fontSize="11.5"
                        fontWeight="650"
                      >
                        {edge.label}
                      </text>
                    </g>
                  ) : null}
                </g>
              )
            })}

            {parsed.nodes.map(node => {
              const cx = node.x + node.w / 2
              const cy = node.y + node.h / 2
              return (
                <g key={node.id}>
                  {node.shape === 'diamond' ? (
                    <polygon
                      points={`${cx},${node.y - 4} ${node.x + node.w + 6},${cy} ${cx},${node.y + node.h + 4} ${node.x - 6},${cy}`}
                      fill="var(--dkf-accent-soft)"
                      stroke="var(--dkf-accent)"
                      strokeWidth="1.5"
                    />
                  ) : node.shape === 'circle' ? (
                    <ellipse
                      cx={cx}
                      cy={cy}
                      rx={node.w / 2}
                      ry={node.h / 2 + 2}
                      fill="var(--dkf-accent-soft)"
                      stroke="var(--dkf-accent)"
                      strokeWidth="1.5"
                    />
                  ) : (
                    <rect
                      x={node.x}
                      y={node.y}
                      width={node.w}
                      height={node.h}
                      rx={node.shape === 'round' ? 22 : 12}
                      fill="var(--dkf-surface-elevated)"
                      stroke="var(--dkf-accent)"
                      strokeWidth="1.5"
                    />
                  )}
                  <text
                    x={cx}
                    y={cy}
                    textAnchor="middle"
                    dominantBaseline="central"
                    fill="var(--dkf-text-1)"
                    fontSize="12.5"
                    fontWeight="700"
                  >
                    {node.label.length > 16 ? `${node.label.slice(0, 15)}…` : node.label}
                  </text>
                </g>
              )
            })}
          </svg>
        </div>
      ) : effectiveTab === 'diagram' && parsed.kind === 'sequence' ? (
        <div className="dkf-mermaid-card__canvas">
          <svg
            className="dkf-mermaid-svg"
            viewBox={`0 0 ${parsed.width} ${parsed.height}`}
            role="img"
            aria-label="Mermaid sequence diagram"
          >
            <defs>
              <marker
                id={`seq-arrow-${markerId}`}
                viewBox="0 0 10 10"
                refX="9"
                refY="5"
                markerWidth="6.5"
                markerHeight="6.5"
                orient="auto-start-reverse"
              >
                <path d="M 0 1.5 L 10 5 L 0 8.5 z" fill="var(--dkf-accent)" />
              </marker>
            </defs>

            {parsed.actors.map(actor => (
              <g key={actor.id}>
                <line
                  x1={actor.x}
                  y1={56}
                  x2={actor.x}
                  y2={parsed.height - 22}
                  stroke="var(--dkf-divider)"
                  strokeWidth="2"
                  strokeDasharray="4 4"
                />
                <rect
                  x={actor.x - 64}
                  y={16}
                  width={128}
                  height={36}
                  rx={12}
                  fill="var(--dkf-accent-soft)"
                />
                <text
                  x={actor.x}
                  y={34}
                  textAnchor="middle"
                  dominantBaseline="central"
                  fill="var(--dkf-accent-text)"
                  fontSize="12.5"
                  fontWeight="750"
                >
                  {actor.label.length > 14 ? `${actor.label.slice(0, 13)}…` : actor.label}
                </text>
              </g>
            ))}

            {parsed.messages.map((msg, idx) => {
              const x1 = parsed.actors[msg.fromIdx]?.x ?? 96
              const x2 = parsed.actors[msg.toIdx]?.x ?? 272
              const mx = (x1 + x2) / 2
              return (
                <g key={`msg-${idx}`}>
                  <line
                    x1={x1}
                    y1={msg.y}
                    x2={x2}
                    y2={msg.y}
                    stroke="var(--dkf-accent)"
                    strokeWidth="1.75"
                    strokeDasharray={msg.dashed ? '5 4' : undefined}
                    markerEnd={`url(#seq-arrow-${markerId})`}
                  />
                  <text
                    x={mx}
                    y={msg.y - 10}
                    textAnchor="middle"
                    fill="var(--dkf-text-1)"
                    fontSize="11.5"
                    fontWeight="650"
                  >
                    {msg.label}
                  </text>
                </g>
              )
            })}
          </svg>
        </div>
      ) : (
        <pre className="dkf-mermaid-card__source">{code}</pre>
      )}
    </div>
  )
}
