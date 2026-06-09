import { useState, useEffect } from 'react'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api } from '@/lib/api'
import type { Request, RequestsResponse } from '@/lib/types'
import { MagnifyingGlass, X, CaretLeft, CaretRight, Info } from '@phosphor-icons/react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { WarningCircle } from '@phosphor-icons/react'
import { toast } from 'sonner'
import type { RequestDetail } from '@/lib/types'
import { RequestTable } from '@/components/requests/RequestTable'
import { RequestDetailDialog } from '@/components/requests/RequestDetailDialog'

const ITEMS_PER_PAGE = 50
const DEFAULT_SORT_BY = 'created_at'
const DEFAULT_SORT_DIR = 'desc'
const VALID_SORT_FIELDS = new Set(['created_at', 'cost_usd', 'latency_ms'])
const VALID_SORT_DIRECTIONS = new Set(['asc', 'desc'])

interface Filters {
  period: string
  provider: string
  requested_provider: string
  model: string
  client_id: string
  client_name: string
  status: string
  query: string
  router_mode: string
  modality: string
  used_fallback: string
  has_tool_use: string
  sort_by: string
  sort_dir: string
}

interface RequestsPageProps { refreshKey?: number }

const DEFAULT_FILTERS: Filters = {
  period: '24h',
  provider: '',
  requested_provider: '',
  model: '',
  client_id: '',
  client_name: '',
  status: '',
  query: '',
  router_mode: '',
  modality: '',
  used_fallback: '',
  has_tool_use: '',
  sort_by: DEFAULT_SORT_BY,
  sort_dir: DEFAULT_SORT_DIR,
}

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

function normalizePersistedClientId(value: unknown): string {
  if (typeof value !== 'string') return ''
  const trimmed = value.trim()
  return ['all', 'default'].includes(trimmed.toLowerCase()) ? '' : trimmed
}

function normalizeFilters(filters: Partial<Filters>): Filters {
  const hasValidSortBy = typeof filters.sort_by === 'string' && VALID_SORT_FIELDS.has(filters.sort_by)
  const sortBy = hasValidSortBy ? filters.sort_by : DEFAULT_SORT_BY
  const sortDir = hasValidSortBy && typeof filters.sort_dir === 'string' && VALID_SORT_DIRECTIONS.has(filters.sort_dir)
    ? filters.sort_dir
    : DEFAULT_SORT_DIR

  return {
    ...DEFAULT_FILTERS,
    ...filters,
    client_id: normalizePersistedClientId(filters.client_id),
    sort_by: sortBy,
    sort_dir: sortDir,
  }
}

function getInitialFilters(): Filters {
  const saved = localStorage.getItem('stables-request-filters')
  if (!saved) return { ...DEFAULT_FILTERS }

  try {
    const parsed = JSON.parse(saved) as Partial<Filters>
    return normalizeFilters(parsed)
  } catch {
    return { ...DEFAULT_FILTERS }
  }
}

function getClientIdValidationError(clientId: string): string | null {
  const trimmed = clientId.trim()
  if (!trimmed || UUID_PATTERN.test(trimmed)) return null
  return 'Client ID must be a valid UUID.'
}

export function RequestsPage({ refreshKey }: RequestsPageProps) {
  const [data, setData] = useState<RequestsResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [page, setPage] = useState(0)
  const [selectedRequest, setSelectedRequest] = useState<RequestDetail | null>(null)
  const [loadingDetail, setLoadingDetail] = useState(false)
  // Client name cache — /admin/clients lookup resolved once per page load. The
  // requests list endpoint only returns client_id; joining in-backend would add
  // a query per row, so we do the lookup on the client with an in-memory map.
  const [clientNameById, setClientNameById] = useState<Record<string, string>>({})

  const [filters, setFilters] = useState<Filters>(getInitialFilters)
  const clientIdValidationError = getClientIdValidationError(filters.client_id)

  // Apply pending filter from analytics heatmap click, then clear it.
  useEffect(() => {
    const pending = localStorage.getItem('stables-pending-request-filter')
    if (pending) {
      try {
        const pendingFilters = JSON.parse(pending) as Partial<Filters>
        setFilters(prev => normalizeFilters({ ...prev, ...pendingFilters }))
        setPage(0)
      } catch {
        // ignore malformed data
      }
      localStorage.removeItem('stables-pending-request-filter')
    }
  }, []) // run once on mount

  useEffect(() => {
    localStorage.setItem('stables-request-filters', JSON.stringify(filters))
  }, [filters])

  // Resolve client_id → client_name once (refreshes when outer refreshKey ticks,
  // so newly-created clients appear without a full page reload).
  useEffect(() => {
    let cancelled = false
    api.profiles.list().then(profiles => {
      if (cancelled) return
      const map: Record<string, string> = {}
      profiles.forEach(p => {
        if (p.id && p.name) map[p.id] = p.name
      })
      setClientNameById(map)
    }).catch(() => { /* non-fatal: we fall back to raw id in the cell */ })
    return () => { cancelled = true }
  }, [refreshKey])

  useEffect(() => {
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        if (clientIdValidationError) {
          setLoading(false)
          return
        }
        const result = await api.metrics.requests({
          ...filters,
          client_id: filters.client_id.trim(),
          limit: ITEMS_PER_PAGE,
          offset: page * ITEMS_PER_PAGE,
        })
        setData(result)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load requests')
      } finally {
        setLoading(false)
      }
    }
    loadData()
  }, [filters, page, refreshKey, clientIdValidationError])

  async function handleRowClick(request: Request) {
    try {
      setLoadingDetail(true)
      const detail = await api.metrics.request(request.request_id, request.id)
      setSelectedRequest(detail)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load request details')
    } finally {
      setLoadingDetail(false)
    }
  }

  function handleQuickFilter(field: keyof Filters, value: string) {
    setFilters(prev => ({ ...prev, [field]: prev[field] === value ? '' : value }))
    setPage(0)
  }

  function handleDetailFilter(field: string, value: string) {
    setFilters(prev => ({ ...prev, [field]: value }))
    setSelectedRequest(null)
    setPage(0)
  }

  function clearFilters() {
    setFilters({ ...DEFAULT_FILTERS })
    setPage(0)
  }

  const hasActiveFilters = filters.provider || filters.requested_provider || filters.model || filters.status || filters.query || filters.client_id || filters.client_name || filters.router_mode || filters.modality || filters.used_fallback || filters.has_tool_use

  if (error) {
    return (
      <div className="p-8">
        <Alert variant="destructive">
          <WarningCircle className="h-4 w-4" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      </div>
    )
  }

  return (
    <div className="p-8 space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Requests</h1>
        <p className="text-muted-foreground mt-1">Request explorer and search</p>
        <div className="flex items-center gap-1.5 mt-2 text-xs text-muted-foreground">
          <Info className="h-3.5 w-3.5 flex-shrink-0" />
          <span>Fallbacks happen before the first byte only — partial streams are never retried.</span>
        </div>
      </div>

      <Card className="p-6 space-y-4">
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            variant={filters.status === 'error' ? 'default' : 'outline'}
            onClick={() => handleQuickFilter('status', 'error')}
          >
            Errors
          </Button>
          <Button
            size="sm"
            variant={filters.sort_by === 'latency_ms' ? 'default' : 'outline'}
            onClick={() => {
              setFilters(prev => ({ ...prev, sort_by: prev.sort_by === 'latency_ms' ? DEFAULT_SORT_BY : 'latency_ms', sort_dir: DEFAULT_SORT_DIR }))
              setPage(0)
            }}
          >
            Slow
          </Button>
          <Button size="sm" variant={filters.query === 'timeout' ? 'default' : 'outline'} onClick={() => handleQuickFilter('query', 'timeout')}>
            Timeout
          </Button>
          <Button size="sm" variant={filters.query === 'provider' ? 'default' : 'outline'} onClick={() => handleQuickFilter('query', 'provider')}>
            Provider error
          </Button>
          <Button size="sm" variant={filters.query === 'api key' ? 'default' : 'outline'} onClick={() => handleQuickFilter('query', 'api key')}>
            Invalid API key
          </Button>
          <Button
            size="sm"
            variant={filters.used_fallback === 'true' ? 'default' : 'outline'}
            onClick={() => {
              setFilters(prev => ({ ...prev, used_fallback: prev.used_fallback === 'true' ? '' : 'true' }))
              setPage(0)
            }}
          >
            Fallback
          </Button>
          <Button
            size="sm"
            variant={filters.has_tool_use === 'true' ? 'default' : 'outline'}
            onClick={() => {
              setFilters(prev => ({ ...prev, has_tool_use: prev.has_tool_use === 'true' ? '' : 'true' }))
              setPage(0)
            }}
          >
            Tool Use
          </Button>
          {hasActiveFilters && (
            <Button size="sm" variant="ghost" onClick={clearFilters}>
              <X className="w-4 h-4 mr-1" />
              Clear Filters
            </Button>
          )}
        </div>

        <div className="grid gap-4 grid-cols-1 md:grid-cols-5">
          <div className="relative">
            <MagnifyingGlass className="absolute left-3 top-1/2 transform -translate-y-1/2 text-muted-foreground" size={16} />
            <Input
              placeholder="Search requests..."
              value={filters.query}
              onChange={(e) => {
                setFilters(prev => ({ ...prev, query: e.target.value }))
                setPage(0)
              }}
              className="pl-9"
            />
          </div>

          <Select
            value={filters.period}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, period: value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="Period" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="1h">Last hour</SelectItem>
              <SelectItem value="24h">Last 24 hours</SelectItem>
              <SelectItem value="7d">Last 7 days</SelectItem>
              <SelectItem value="30d">Last 30 days</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.status || undefined}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, status: value === 'all' ? '' : value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="All statuses" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All statuses</SelectItem>
              <SelectItem value="success">Success</SelectItem>
              <SelectItem value="error">Error</SelectItem>
            </SelectContent>
          </Select>

          <div>
            <Input
              placeholder="Client ID"
              value={filters.client_id}
              aria-invalid={!!clientIdValidationError}
              onChange={(e) => {
                setFilters(prev => ({ ...prev, client_id: e.target.value }))
                setPage(0)
              }}
            />
            {clientIdValidationError && (
              <p className="mt-1 text-xs text-destructive">{clientIdValidationError}</p>
            )}
          </div>

          <Input
            placeholder="Client name"
            value={filters.client_name}
            onChange={(e) => {
              setFilters(prev => ({ ...prev, client_name: e.target.value }))
              setPage(0)
            }}
          />
        </div>

        <div className="grid gap-4 grid-cols-2 md:grid-cols-6">
          <Select
            value={filters.provider || undefined}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, provider: value === 'all' ? '' : value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="All providers" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All providers</SelectItem>
              <SelectItem value="openai">OpenAI</SelectItem>
              <SelectItem value="anthropic">Anthropic</SelectItem>
              <SelectItem value="google">Google</SelectItem>
              <SelectItem value="azure">Azure</SelectItem>
              <SelectItem value="bedrock">AWS Bedrock</SelectItem>
              <SelectItem value="openrouter">OpenRouter</SelectItem>
              <SelectItem value="ollama">Ollama</SelectItem>
              <SelectItem value="groq">Groq</SelectItem>
              <SelectItem value="mistral">Mistral</SelectItem>
              <SelectItem value="cohere">Cohere</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.requested_provider || undefined}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, requested_provider: value === 'all' ? '' : value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="Requested provider" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">Any requested provider</SelectItem>
              <SelectItem value="openai">OpenAI</SelectItem>
              <SelectItem value="anthropic">Anthropic</SelectItem>
              <SelectItem value="google">Google</SelectItem>
              <SelectItem value="azure">Azure</SelectItem>
              <SelectItem value="bedrock">AWS Bedrock</SelectItem>
              <SelectItem value="openrouter">OpenRouter</SelectItem>
              <SelectItem value="ollama">Ollama</SelectItem>
              <SelectItem value="groq">Groq</SelectItem>
              <SelectItem value="mistral">Mistral</SelectItem>
              <SelectItem value="cohere">Cohere</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.model || undefined}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, model: value === 'all' ? '' : value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="All models" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All models</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.router_mode || undefined}
            aria-label="Router mode"
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, router_mode: value === 'all' ? '' : value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="All router modes" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All router modes</SelectItem>
              <SelectItem value="direct">Direct</SelectItem>
              <SelectItem value="auto">Auto</SelectItem>
              <SelectItem value="smart">Smart</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.modality || undefined}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, modality: value === 'all' ? '' : value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="Filter by modality…" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All modalities</SelectItem>
              <SelectItem value="chat">Chat</SelectItem>
              <SelectItem value="text">Text</SelectItem>
              <SelectItem value="tts">TTS</SelectItem>
              <SelectItem value="stt">STT</SelectItem>
              <SelectItem value="embeddings">Embeddings</SelectItem>
              <SelectItem value="image_generation">Image Generation</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.sort_by}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, sort_by: value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="Sort by: newest" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="created_at">Newest first</SelectItem>
              <SelectItem value="cost_usd">Cost</SelectItem>
              <SelectItem value="latency_ms">Latency</SelectItem>
            </SelectContent>
          </Select>

          <Select
            value={filters.sort_dir}
            onValueChange={(value) => {
              setFilters(prev => ({ ...prev, sort_dir: value }))
              setPage(0)
            }}
          >
            <SelectTrigger>
              <SelectValue placeholder="Descending" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="asc">Ascending</SelectItem>
              <SelectItem value="desc">Descending</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div className="flex items-center justify-between text-sm text-muted-foreground">
          <div>
            Showing {data ? Math.min((page * ITEMS_PER_PAGE) + 1, data.total) : 0}–{data ? Math.min((page + 1) * ITEMS_PER_PAGE, data.total) : 0} of {data?.total.toLocaleString() ?? 0}
          </div>
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="outline"
              onClick={() => setPage(p => Math.max(0, p - 1))}
              disabled={page === 0 || loading}
            >
              <CaretLeft className="w-4 h-4" />
            </Button>
            <span className="font-mono">Page {page + 1}</span>
            <Button
              size="sm"
              variant="outline"
              onClick={() => setPage(p => p + 1)}
              disabled={!data || (page + 1) * ITEMS_PER_PAGE >= data.total || loading}
            >
              <CaretRight className="w-4 h-4" />
            </Button>
          </div>
        </div>
      </Card>

      <Card>
        <RequestTable
          requests={data?.items ?? []}
          loading={loading}
          clientNameById={clientNameById}
          onRequestOpen={handleRowClick}
        />
      </Card>

      <RequestDetailDialog
        request={selectedRequest}
        loading={loadingDetail}
        onOpenChange={() => setSelectedRequest(null)}
        onFilter={handleDetailFilter}
      />
    </div>
  )
}
