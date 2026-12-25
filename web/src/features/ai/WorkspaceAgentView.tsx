import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { aiAskRag, type AiCitation } from '@/lib/api/ai'
import { apiRequest, resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { useSpacesStore } from '@/stores/spaces'
import {
  Bot,
  Check,
  Copy,
  FileText,
  KeyRound,
  Loader2,
  Plug,
  Send,
  Sparkles,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

interface ChatTurn {
  id: string
  role: 'user' | 'assistant'
  content: string
  citations?: AiCitation[]
  model?: string
}

interface McpCallLog {
  logId: string
  toolName: string
  spaceId?: string
  nodeId?: string
  status: string
  durationMs: number
  summary?: string
  createdAt: string
}

export function WorkspaceAgentView() {
  const { t } = useTranslation('kanri')
  const spaces = useSpacesStore((s) => s.spaces)
  const [tab, setTab] = useState<'chat' | 'mcp'>('chat')

  // Workspace Agent chat state
  const [selectedSpaceId, setSelectedSpaceId] = useState('')
  const [question, setQuestion] = useState('')
  const [asking, setAsking] = useState(false)
  const [turns, setTurns] = useState<ChatTurn[]>([])

  // Connected Agents (MCP) state
  const [tokenName, setTokenName] = useState('Claude / Cursor MCP Agent')
  const [allowedSpaceIds, setAllowedSpaceIds] = useState<string[]>([])
  const [minting, setMinting] = useState(false)
  const [mintedToken, setMintedToken] = useState('')
  const [copied, setCopied] = useState(false)
  const [logs, setLogs] = useState<McpCallLog[]>([])
  const [loadingLogs, setLoadingLogs] = useState(false)

  const mcpEndpointUrl = useMemo(() => {
    const resolved = resolveApiUrl('/api/v1/mcp')
    if (/^https?:\/\//i.test(resolved)) return resolved
    return `${window.location.origin}${resolved.startsWith('/') ? '' : '/'}${resolved}`
  }, [])

  const mcpConfigJson = useMemo(
    () =>
      JSON.stringify(
        {
          mcpServers: {
            kanri: {
              url: mcpEndpointUrl,
              headers: {
                Authorization: `Bearer ${mintedToken || '<YOUR_KANRI_MCP_PAT>'}`,
              },
            },
          },
        },
        null,
        2,
      ),
    [mcpEndpointUrl, mintedToken],
  )

  const loadLogs = useCallback(async () => {
    setLoadingLogs(true)
    try {
      const res = await apiRequest<{ items?: McpCallLog[] }>('/api/v1/mcp/logs?limit=30')
      setLogs(Array.isArray(res?.items) ? res.items : [])
    } catch {
      setLogs([])
    } finally {
      setLoadingLogs(false)
    }
  }, [])

  useEffect(() => {
    if (tab === 'mcp') void loadLogs()
  }, [tab, loadLogs])

  const handleAsk = async (e: React.FormEvent) => {
    e.preventDefault()
    const q = question.trim()
    if (!q || asking) return
    setQuestion('')
    setTurns((prev) => [...prev, { id: `u-${Date.now()}`, role: 'user', content: q }])
    setAsking(true)
    try {
      const res = await aiAskRag({
        question: q,
        spaceId: selectedSpaceId || undefined,
      })
      setTurns((prev) => [
        ...prev,
        {
          id: `a-${Date.now()}`,
          role: 'assistant',
          content: res.answer,
          citations: res.citations,
          model: res.model,
        },
      ])
    } catch (err) {
      const msg = mapApiError(err, t('common.unknownError')).message
      setTurns((prev) => [...prev, { id: `e-${Date.now()}`, role: 'assistant', content: msg }])
      toast.error(msg)
    } finally {
      setAsking(false)
    }
  }

  const handleMintMcpToken = async () => {
    setMinting(true)
    try {
      const created = await apiRequest<{ token?: string; rawToken?: string }>('/api/v1/me/tokens', {
        method: 'POST',
        body: {
          name: tokenName.trim() || 'MCP Agent Token',
          scopes: ['mcp:tools', 'files:preview', 'ai:query'],
          allowedSpaceIds,
          expiresInDays: 90,
        },
      })
      const raw = created.token || created.rawToken || ''
      if (raw) {
        setMintedToken(raw)
        toast.success('MCP Agent token generated! Copy your mcp.json config now.')
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setMinting(false)
    }
  }

  const handleCopyConfig = async () => {
    await navigator.clipboard.writeText(mcpConfigJson)
    setCopied(true)
    setTimeout(() => setCopied(false), 1800)
  }

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-5 px-4 py-6 sm:px-8" data-testid="workspace-agent-view">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="flex items-center gap-2.5">
          <span className="flex size-9 items-center justify-center rounded-xl bg-primary/12 text-primary">
            <Sparkles className="size-5" />
          </span>
          <div>
            <h1 className="text-xl font-semibold tracking-tight">Workspace AI & Connected Agents</h1>
            <p className="text-xs text-muted-foreground">
              ACL-scoped RAG assistant & native MCP Streamable HTTP gateway for Claude, Cursor, and Codex
            </p>
          </div>
        </div>
        <div className="inline-flex rounded-lg border bg-muted/40 p-0.5">
          <button
            type="button"
            onClick={() => setTab('chat')}
            data-testid="ai-tab-chat"
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium ${
              tab === 'chat' ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground'
            }`}
          >
            <Bot className="size-3.5" />
            Workspace Agent
          </button>
          <button
            type="button"
            onClick={() => setTab('mcp')}
            data-testid="ai-tab-mcp"
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium ${
              tab === 'mcp' ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground'
            }`}
          >
            <Plug className="size-3.5" />
            Connect Agent (MCP)
          </button>
        </div>
      </div>

      {tab === 'chat' ? (
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-medium text-muted-foreground">Scope:</span>
            <select
              value={selectedSpaceId}
              onChange={(e) => setSelectedSpaceId(e.target.value)}
              className="h-8 rounded-md border bg-background px-2.5 text-xs"
            >
              <option value="">All Accessible Spaces (3-Plane ACL enforced)</option>
              {spaces.map((sp) => (
                <option key={sp.spaceId} value={sp.spaceId}>
                  {sp.name}
                </option>
              ))}
            </select>
          </div>

          <div className="min-h-[340px] space-y-3 rounded-2xl border bg-card p-4">
            {turns.length === 0 ? (
              <div className="flex h-64 flex-col items-center justify-center gap-2 text-center text-muted-foreground">
                <Bot className="size-8 text-primary/40" />
                <p className="text-sm font-medium text-foreground">Ask anything across your authorized Kanri docs</p>
                <p className="max-w-md text-xs">
                  Retrieval is pre-filtered by your live Space ACL and DLP policy. Citations link directly to source pages.
                </p>
              </div>
            ) : (
              turns.map((turn) => (
                <div
                  key={turn.id}
                  className={`rounded-xl p-3 text-sm ${
                    turn.role === 'user'
                      ? 'ml-auto max-w-[82%] bg-primary text-primary-foreground'
                      : 'mr-auto max-w-[90%] border bg-muted/35 text-foreground'
                  }`}
                >
                  <p className="whitespace-pre-wrap">{turn.content}</p>
                  {turn.citations && turn.citations.length > 0 && (
                    <div className="mt-2.5 flex flex-wrap gap-1.5 border-t pt-2">
                      {turn.citations.map((c) => (
                        <Link
                          key={`${c.spaceId}-${c.nodeId}-${c.index}`}
                          to={`/s/${c.spaceId}/node/${c.nodeId}`}
                          className="inline-flex items-center gap-1 rounded-md border bg-background px-2 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/10"
                        >
                          <FileText className="size-3" />[{c.index}] {c.title}
                        </Link>
                      ))}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>

          <form onSubmit={(e) => void handleAsk(e)} className="flex gap-2">
            <Textarea
              value={question}
              onChange={(e) => setQuestion(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  void handleAsk(e)
                }
              }}
              rows={2}
              placeholder="Ask a question about specs, policies, or projects..."
              className="flex-1 text-sm"
            />
            <Button type="submit" disabled={asking || !question.trim()} className="h-auto gap-1.5 px-4">
              {asking ? <Loader2 className="size-4 animate-spin" /> : <Send className="size-4" />}
              Ask
            </Button>
          </form>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-5 lg:grid-cols-2" data-testid="mcp-connect-panel">
          <div className="space-y-4 rounded-2xl border bg-card p-5">
            <div className="flex items-center gap-2">
              <KeyRound className="size-4 text-primary" />
              <h2 className="text-sm font-semibold">Generate Scoped MCP Token</h2>
            </div>
            <Input
              value={tokenName}
              onChange={(e) => setTokenName(e.target.value)}
              placeholder="Agent label (e.g. Claude Desktop)"
              className="h-9 text-xs"
            />
            <div className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">
                Restrict to specific spaces (leave empty for all your accessible spaces):
              </p>
              <div className="max-h-40 space-y-1.5 overflow-y-auto rounded-lg border bg-muted/20 p-2.5">
                {spaces.map((sp) => {
                  const checked = allowedSpaceIds.includes(sp.spaceId)
                  return (
                    <label key={sp.spaceId} className="flex cursor-pointer items-center gap-2 text-xs">
                      <Checkbox
                        checked={checked}
                        onCheckedChange={(v) =>
                          setAllowedSpaceIds((prev) =>
                            v ? [...prev, sp.spaceId] : prev.filter((id) => id !== sp.spaceId),
                          )
                        }
                      />
                      <span className="truncate">{sp.name}</span>
                    </label>
                  )
                })}
              </div>
            </div>
            <Button
              type="button"
              size="sm"
              disabled={minting}
              onClick={() => void handleMintMcpToken()}
              className="gap-1.5"
              data-testid="mcp-generate-token-btn"
            >
              {minting ? <Loader2 className="size-3.5 animate-spin" /> : <KeyRound className="size-3.5" />}
              Generate mcp:tools Token
            </Button>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-muted-foreground">mcp.json Configuration</span>
                <Button type="button" size="sm" variant="ghost" className="h-7 gap-1 text-xs" onClick={() => void handleCopyConfig()}>
                  {copied ? <Check className="size-3.5 text-emerald-600" /> : <Copy className="size-3.5" />}
                  {copied ? 'Copied' : 'Copy'}
                </Button>
              </div>
              <pre className="overflow-x-auto rounded-xl border bg-muted/40 p-3 font-mono text-[11px] leading-relaxed">
                {mcpConfigJson}
              </pre>
            </div>
          </div>

          <div className="space-y-3 rounded-2xl border bg-card p-5">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold">Recent MCP Tool Calls</h2>
              <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => void loadLogs()}>
                Refresh
              </Button>
            </div>
            {loadingLogs ? (
              <div className="flex justify-center py-10 text-muted-foreground">
                <Loader2 className="size-5 animate-spin" />
              </div>
            ) : logs.length === 0 ? (
              <p className="py-10 text-center text-xs text-muted-foreground">
                No MCP tool invocations recorded yet. Connect Claude Desktop, Cursor, or Codex to{' '}
                <code>/api/v1/mcp</code>.
              </p>
            ) : (
              <div className="max-h-96 divide-y overflow-y-auto rounded-lg border">
                {logs.map((l) => (
                  <div key={l.logId} className="flex items-center justify-between gap-2 px-3 py-2 text-xs">
                    <div className="min-w-0">
                      <p className="font-mono font-medium">{l.toolName}</p>
                      <p className="truncate text-[11px] text-muted-foreground">
                        {l.summary || l.spaceId || '—'} · {l.durationMs}ms
                      </p>
                    </div>
                    <span
                      className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase ${
                        l.status === 'ok'
                          ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                          : 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                      }`}
                    >
                      {l.status}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
