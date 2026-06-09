import type {
  MetricsOverview,
  RequestsResponse,
  RequestDetail,
  Profile,
  CreateClientResponse,
  RotateKeyResponse,
  MetricsByProvider,
  MetricsByProfile,
  ProfileUsageAnalytics,
  CacheMetrics,
  SmartConfig,
  SmartAnalytics,
  ObservabilityProviders,
  ObservabilitySummary,
  Request,
  ProviderInfo,
  FallbackAttempt,
  BedrockMetricsResponse,
} from './types'
import {
  mockOverview,
  mockHealth,
  mockProvidersStatus,
  mockRequests,
  generateMockRequestDetail,
  mockProfiles,
} from './mock-data'

// v2: admin endpoints live under /admin on the gateway
const API_BASE = import.meta.env.VITE_API_BASE || '/admin'

const USE_MOCK_DATA = import.meta.env.VITE_USE_MOCK_DATA === 'true'

// v2: admin key for Bearer auth — session-scoped via localStorage only.
// Build-time env var intentionally NOT read here: anything in VITE_* leaks into the
// bundled JS and becomes a static artifact. Users must enter the key in the settings
// panel; it persists in localStorage until they explicitly clear it.
function getAdminKey(): string {
  return localStorage.getItem('stables_admin_key') || ''
}

export function setAdminKey(key: string) {
  localStorage.setItem('stables_admin_key', key)
}

export function clearAdminKey() {
  localStorage.removeItem('stables_admin_key')
}

async function delay(ms: number) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

// SECTION: Live API → frontend type normalization

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

function asNumber(value: unknown, fallback = 0): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback
}

function asString(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback
}

function asBoolean(value: unknown, fallback = false): boolean {
  return typeof value === 'boolean' ? value : fallback
}

function asArray<T>(value: unknown, mapItem: (item: unknown) => T): T[] {
  return Array.isArray(value) ? value.map(mapItem) : []
}

function pickNonEmptyString(...values: unknown[]): string | null {
  for (const value of values) {
    if (typeof value === 'string') {
      const trimmed = value.trim()
      if (trimmed) return trimmed
    }
  }
  return null
}

function normalizeProviderHealthStatus(status: unknown): ProviderInfo['health']['status'] {
  switch (String(status ?? '').toLowerCase()) {
    case 'ok':
    case 'healthy':
      return 'healthy'
    case 'degraded':
    case 'stale':
    case 'unchecked':
    case 'unconfigured':
    case 'auth_expired':
    case 'quota_exhausted':
      return 'degraded'
    case 'down':
    case 'disabled':
    case 'error':
    case 'unreachable':
      return 'down'
    default:
      return 'unknown'
  }
}

function normalizeProviderInfo(raw: unknown, fallbackName?: string): ProviderInfo {
  if (isRecord(raw)) {
    const provider = raw
    const health = provider.health
    const healthRecord = health && typeof health === 'object' && !Array.isArray(health)
      ? (health as Record<string, unknown>)
      : null

    return {
      name: pickNonEmptyString(provider.name, fallbackName) ?? fallbackName ?? 'unknown',
      health: {
        status: normalizeProviderHealthStatus(healthRecord?.status ?? health),
        last_checked: pickNonEmptyString(healthRecord?.last_checked, provider.last_checked) ?? undefined,
      },
      disabled: typeof provider.disabled === 'boolean' ? provider.disabled : undefined,
      has_quota: typeof provider.has_quota === 'boolean' ? provider.has_quota : undefined,
      quota_exhausted:
        typeof provider.quota_exhausted === 'boolean'
          ? provider.quota_exhausted
          : typeof provider.has_quota === 'boolean'
            ? !provider.has_quota
            : undefined,
      type: typeof provider.type === 'string' ? provider.type : undefined,
      is_paid: typeof provider.is_paid === 'boolean' ? provider.is_paid : undefined,
      enabled:
        typeof provider.enabled === 'boolean'
          ? provider.enabled
          : typeof provider.disabled === 'boolean'
            ? !provider.disabled
            : undefined,
    }
  }

  return {
    name: fallbackName ?? 'unknown',
    health: { status: 'unknown' },
  }
}

function isProviderLikeValue(value: unknown): value is Record<string, unknown> {
  if (!isRecord(value)) return false
  return (
    typeof value.name === 'string' ||
    typeof value.health === 'string' ||
    isRecord(value.health) ||
    typeof value.disabled === 'boolean' ||
    typeof value.has_quota === 'boolean'
  )
}

function normalizeProvidersResponse(raw: unknown): ProviderInfo[] {
  if (Array.isArray(raw)) {
    return raw.filter(isProviderLikeValue).map(provider => normalizeProviderInfo(provider))
  }

  if (isRecord(raw)) {
    const record = raw
    if (Array.isArray(record.providers)) {
      return normalizeProvidersResponse(record.providers)
    }

    const providerEntries = Object.entries(record).filter(([, value]) => isProviderLikeValue(value))
    return providerEntries.map(([name, provider]) => normalizeProviderInfo(provider, name))
  }

  return []
}

function normalizeTokenStatusResponse(raw: unknown) {
  if (!isRecord(raw)) {
    return null
  }

  const record = raw
  if (isRecord(record.providers)) {
    return record.providers as Record<string, { status: string; latency_ms?: number; last_checked?: string; auth_state?: string; quota_state?: string }>
  }

  return record as Record<string, { status: string; latency_ms?: number; last_checked?: string; auth_state?: string; quota_state?: string }>
}

function normalizeMetricsOverview(raw: unknown, period: string): MetricsOverview {
  const record = isRecord(raw) ? raw : {}
  return {
    period: asString(record.period, period),
    request_count: asNumber(record.request_count),
    fallback_count: asNumber(record.fallback_count),
    fallback_rate: asNumber(record.fallback_rate),
    top_fallback_routes: asArray(record.top_fallback_routes, item => {
      const entry = isRecord(item) ? item : {}
      return {
        route: asString(entry.route),
        count: asNumber(entry.count),
      }
    }),
    error_count: asNumber(record.error_count),
    error_types: asArray(record.error_types, item => {
      const entry = isRecord(item) ? item : {}
      return {
        error_type: asString(entry.error_type, 'unknown'),
        error_count: asNumber(entry.error_count),
      }
    }),
    total_cost_usd: asNumber(record.total_cost_usd),
    total_savings_usd: asNumber(record.total_savings_usd),
    avg_latency_ms: asNumber(record.avg_latency_ms),
    total_tokens_in: asNumber(record.total_tokens_in),
    total_tokens_out: asNumber(record.total_tokens_out),
    cache_hit_count: asNumber(record.cache_hit_count),
    cacheable_count: asNumber(record.cacheable_count),
    cache_hit_rate: asNumber(record.cache_hit_rate),
    media_request_count: asNumber(record.media_request_count),
    media_breakdown: isRecord(record.media_breakdown)
      ? {
          transcription: asNumber(record.media_breakdown.transcription),
          speech: asNumber(record.media_breakdown.speech),
          image_generation: asNumber(record.media_breakdown.image_generation),
        }
      : undefined,
    media_provider_breakdown: asArray(record.media_provider_breakdown, item => {
      const entry = isRecord(item) ? item : {}
      return {
        provider: asString(entry.provider),
        count: asNumber(entry.count),
      }
    }),
  }
}

function normalizeCacheMetrics(raw: unknown): CacheMetrics {
  const record = isRecord(raw) ? raw : {}
  return {
    enabled: asBoolean(record.enabled),
    hits: asNumber(record.hits),
    misses: asNumber(record.misses),
    sets: asNumber(record.sets),
    ttl: asString(record.ttl, '—'),
  }
}

function normalizeMetricsByProviderItem(raw: unknown): MetricsByProvider {
  const record = isRecord(raw) ? raw : {}
  return {
    provider: asString(record.provider, 'unknown'),
    request_count: asNumber(record.request_count),
    error_count: asNumber(record.error_count),
    avg_latency_ms: asNumber(record.avg_latency_ms),
    total_cost_usd: asNumber(record.total_cost_usd),
    total_tokens_in: asNumber(record.total_tokens_in),
    total_tokens_out: asNumber(record.total_tokens_out),
  }
}

function normalizeMetricsByProfileItem(raw: unknown): MetricsByProfile {
  const record = isRecord(raw) ? raw : {}
  return {
    client_id: asString(record.client_id),
    client_name: asString(record.client_name),
    request_count: asNumber(record.request_count),
    error_count: asNumber(record.error_count),
    fallback_count: asNumber(record.fallback_count),
    total_tokens_in: asNumber(record.total_tokens_in),
    total_tokens_out: asNumber(record.total_tokens_out),
    total_cost_usd: asNumber(record.total_cost_usd),
  }
}

function buildTimeRangeQuery(period: string): string {
  const now = new Date()
  const match = period.match(/^(\d+)([hd])$/)
  if (!match) {
    return ''
  }
  const amount = Number(match[1])
  const unit = match[2]
  const from = new Date(now)
  if (unit === 'h') {
    from.setHours(from.getHours() - amount)
  } else {
    from.setDate(from.getDate() - amount)
  }
  const params = new URLSearchParams()
  params.set('from', from.toISOString())
  params.set('to', now.toISOString())
  return params.toString()
}

function normalizeProfile(raw: unknown): Profile {
  const record = isRecord(raw) ? raw : {}
  return {
    id: asString(record.id),
    name: asString(record.name),
    api_key_prefix: asString(record.api_key_prefix),
    allowed_providers: asArray(record.allowed_providers, item => asString(item)).filter(Boolean),
    allowed_models: asArray(record.allowed_models, item => asString(item)).filter(Boolean),
    preferred_provider: asString(record.preferred_provider),
    default_model: asString(record.default_model),
    fallback_chain: asArray(record.fallback_chain, item => {
      const entry = isRecord(item) ? item : {}
      return {
        provider: asString(entry.provider),
        models: asArray(entry.models, model => asString(model)).filter(Boolean),
      }
    }),
    strategies_enabled: asArray(record.strategies_enabled, item => asString(item)).filter(Boolean),
    cost_limit_monthly_usd: asNumber(record.cost_limit_monthly_usd),
    rate_limit_rpm: asNumber(record.rate_limit_rpm),
    copilot_initiator: pickNonEmptyString(record.copilot_initiator) ?? undefined,
    observer_enabled: typeof record.observer_enabled === 'boolean' ? record.observer_enabled : undefined,
    is_active: asBoolean(record.is_active),
    created_at: asString(record.created_at),
    updated_at: asString(record.updated_at),
  }
}

function normalizeFallbackAttempt(raw: unknown, index = 0): FallbackAttempt {
  const record = isRecord(raw) ? raw : {}
  // Backend sends trigger_error_type and decision_reason; also accept legacy error field names
  const displayError = pickNonEmptyString(
    record.error_message,
    record.trigger_error_type,
    record.decision_reason,
    record.trigger_error,
    record.reason,
    record.trigger_reason,
    record.outcome,
  )

  return {
    id: typeof record.id === 'number' ? record.id : undefined,
    request_id: pickNonEmptyString(record.request_id) ?? undefined,
    attempt_seq: asNumber(record.hop_seq, asNumber(record.attempt_seq, index + 1)),
    provider: pickNonEmptyString(record.target_provider, record.provider, record.routed_provider, record.provider_used) ?? '',
    model: pickNonEmptyString(record.target_model, record.model, record.model_routed, record.model_requested) ?? '',
    status_code: asNumber(record.trigger_status, asNumber(record.status_code)),
    error_message: displayError ?? '',
    latency_ms: asNumber(record.latency_ms),
    created_at: pickNonEmptyString(record.created_at) ?? undefined,
  }
}

/**
 * Transform live API request item to frontend Request shape.
 * Live API uses: routed_provider, created_at, operation, modality, etc.
 * Frontend uses: provider_used, timestamp, served_provider aliases, etc.
 */
function normalizeRequest(raw: Record<string, unknown>): Request {
  const servedProvider = pickNonEmptyString(raw.provider_used, raw.routed_provider, raw.requested_provider)
  const explicitUsedFallback = typeof raw.used_fallback === 'number' ? raw.used_fallback : undefined
  const fallbackChain = Array.isArray(raw.fallback_chain) ? raw.fallback_chain : []

  return {
    ...(raw as unknown as Request),
    id: asNumber(raw.id),
    request_id: asString(raw.request_id),
    root_request_id: asString(raw.root_request_id),
    chain_id: asString(raw.chain_id),
    client_id: asString(raw.client_id),
    client_name: pickNonEmptyString(raw.client_name),
    requested_provider: pickNonEmptyString(raw.requested_provider),
    // v1 alias: routed_provider is the authoritative provider field
    provider_used: servedProvider ?? '',
    model_requested: pickNonEmptyString(raw.model_requested),
    model_routed: asString(raw.model_routed),
    model_actual: pickNonEmptyString(raw.model_actual),
    is_paid: asBoolean(raw.is_paid),
    tokens_input: asNumber(raw.tokens_input),
    tokens_output: asNumber(raw.tokens_output),
    cost_usd: asNumber(raw.cost_usd),
    latency_ms: asNumber(raw.latency_ms),
    status_code: raw.status_code === null ? null : asNumber(raw.status_code),
    error_message: typeof raw.error_message === 'string' ? raw.error_message : null,
    router_mode: asString(raw.router_mode),
    has_tool_use: asBoolean(raw.has_tool_use),
    tool_call_count: asNumber(raw.tool_call_count),
    created_at: asString(raw.created_at),
    // v1 alias: created_at → timestamp
    timestamp: pickNonEmptyString(raw.created_at, raw.timestamp) ?? '',
    // v1 compat: served_provider alias (routed_provider = what was used)
    served_provider: servedProvider,
    // v1 compat: served_model — prefer actual model, then routed model, then requested model
    served_model: pickNonEmptyString(raw.model_actual, raw.model_routed, raw.model_requested),
    // v1 compat: prefer explicit flag, otherwise infer from a populated fallback chain
    used_fallback: explicitUsedFallback ?? (fallbackChain.length > 0 ? 1 : 0),
    // v1 compat: error_type derived from first segment of error_message
    error_type: (raw.error_type as string | null | undefined) ?? (raw.error_message ? String(raw.error_message).split(':')[0] : null) ?? null,
    // v1 compat: status derived from status_code
    status: (raw.status as string | undefined) ?? (raw.status_code !== undefined && raw.status_code !== null ? (Number(raw.status_code) < 400 ? 'success' : 'error') : 'unknown'),
  }
}

async function fetchAPI<T>(endpoint: string, init?: RequestInit): Promise<T> {
  const key = getAdminKey()
  const headers: Record<string, string> = {
    ...(init?.headers as Record<string, string>),
  }
  if (key) {
    headers['Authorization'] = `Bearer ${key}`
  }

  try {
    const response = await fetch(`${API_BASE}${endpoint}`, {
      ...init,
      headers,
    })
    if (!response.ok) {
      // Read body before throwing so callers can inspect JSON error content
      const body = await response.text().catch(() => '')
      if (response.status === 401) {
        throw new Error('Unauthorized — check your admin API key')
      }
      // Try to extract JSON error message from body
      try {
        const json = JSON.parse(body)
        const msg = (json && typeof json === 'object' && 'error' in json) ? String((json as Record<string, unknown>).error) : body
        throw new Error(`API error ${response.status}: ${msg}`)
      } catch (e) {
        if (e instanceof SyntaxError) {
          throw new Error(`API error ${response.status}: ${response.statusText}`)
        }
        throw e
      }
    }
    const contentType = response.headers.get('content-type')
    if (!contentType || !contentType.includes('application/json')) {
      const text = await response.text().catch(() => '')
      throw new Error(`Expected JSON but got ${contentType || 'no content-type'}: ${text.slice(0, 100)}`)
    }
    return response.json()
  } catch (error) {
    if (error instanceof Error && error.message.includes('Failed to fetch')) {
      throw new Error('Backend API not available - please ensure the Stables gateway is running')
    }
    throw error
  }
}

export const api = {
  metrics: {
    // v2: GET /admin/metrics/overview
    overview: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return { ...mockOverview, period }
      }
      return normalizeMetricsOverview(await fetchAPI<unknown>(`/metrics/overview?period=${period}`), period)
    },

    // v2: GET /admin/tokens/status — returns subscription token health map
    // Raw shape: { "provider-name": { status, latency_ms, last_checked, ... } }
    // Transform into MetricsHealth shape for OverviewPage compatibility
    health: async () => {
      if (USE_MOCK_DATA) {
        await delay(150 + Math.random() * 250)
        return mockHealth
      }
      const raw = normalizeTokenStatusResponse(await fetchAPI<unknown>('/tokens/status'))
      const providers: Record<string, ProviderInfo> = {}
      for (const [name, p] of Object.entries(raw ?? {})) {
          providers[name] = {
            name,
            health: {
              status: normalizeProviderHealthStatus(p.status),
              last_checked: p.last_checked,
            },
            disabled: p.status === 'disabled',
            has_quota: p.quota_state !== 'exhausted',
          }
      }
      return { providers }
    },

    // v2: GET /admin/metrics/by-provider
    byProvider: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return []
      }
      return asArray(await fetchAPI<unknown>(`/metrics/by-provider?period=${period}`), normalizeMetricsByProviderItem)
    },

    // v2: GET /admin/metrics/by-client (was by-profile in v1)
    byProfile: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return []
      }
      const query = buildTimeRangeQuery(period)
      return asArray(await fetchAPI<unknown>(`/metrics/by-client${query ? `?${query}` : ''}`), normalizeMetricsByProfileItem)
    },

    // v2: cache metrics not yet implemented (P9.1)
    cache: async () => {
      if (USE_MOCK_DATA) {
        await delay(100 + Math.random() * 200)
        return {
          enabled: true,
          hits: 0,
          misses: 0,
          sets: 0,
          ttl: '5m0s',
        }
      }
      return normalizeCacheMetrics(await fetchAPI<unknown>('/metrics/cache'))
    },

    // v2: GET /admin/requests
    // Live API returns items with routed_provider, created_at, etc.
    // Transform to frontend's expected Request shape with v1 aliases
    requests: async (params: {
      period?: string
      provider?: string
      requested_provider?: string
      model?: string
      client_id?: string
      client_name?: string
      status?: string
      query?: string
      router_mode?: string
      modality?: string
      used_fallback?: string
      has_tool_use?: string
      sort_by?: string
      sort_dir?: string
      limit?: number
      offset?: number
    }) => {
      if (USE_MOCK_DATA) {
        await delay(300 + Math.random() * 400)
        return {
          ...mockRequests,
          period: params.period || '24h',
          limit: params.limit || 50,
          offset: params.offset || 0,
        }
      }
      const query = new URLSearchParams()
      const rangeQuery = params.period ? buildTimeRangeQuery(params.period) : ''
      if (rangeQuery) {
        new URLSearchParams(rangeQuery).forEach((value, key) => query.append(key, value))
      }
      Object.entries(params).forEach(([key, value]) => {
        if (key === 'period' || value === undefined || value === '') {
          return
        }
        if (key === 'client_id' && String(value) === 'all') {
          return
        }
        query.append(key, String(value))
      })
      const raw = await fetchAPI<RequestsResponse>(`/requests?${query.toString()}`)
      return {
        ...raw,
        items: raw.items.map(item => normalizeRequest(item as unknown as Record<string, unknown>)),
      }
    },

    // v2: GET /admin/requests/{request_id}
    // Uses string request_id (e.g. "req_abc123"), NOT numeric id.
    // Live API returns { chain: { fallback_timeline, requests }, request }.
    // Extract fallback_attempts from chain.requests when fallback_timeline is null.
    request: async (requestId: number | string, selectedAttemptId?: number) => {
      if (USE_MOCK_DATA) {
        await delay(150 + Math.random() * 250)
        return generateMockRequestDetail(typeof requestId === 'number' ? requestId : parseInt(requestId))
      }
      const resp = await fetchAPI<{
        request: RequestDetail
        chain?: {
          fallback_timeline?: FallbackAttempt[] | null
          requests?: RequestDetail[]
        }
      } | RequestDetail>(`/requests/${encodeURIComponent(String(requestId))}`)

      const responseRecord: Record<string, unknown> = isRecord(resp) ? resp : {}
      const req =
        responseRecord.request && typeof responseRecord.request === 'object'
          ? (responseRecord.request as RequestDetail)
          : (resp as RequestDetail)
      const chain =
        responseRecord.chain && typeof responseRecord.chain === 'object'
          ? (responseRecord.chain as { fallback_timeline?: FallbackAttempt[] | null; requests?: RequestDetail[] })
          : undefined
      const chainRequests = Array.isArray(chain?.requests) ? chain.requests : []
      const selectedRequest =
        (selectedAttemptId !== undefined
          ? chainRequests.find(request => request.id === selectedAttemptId)
          : undefined) ?? req

      if (!selectedRequest || typeof selectedRequest !== 'object') {
        throw new Error('Request detail response did not include a request payload')
      }

      let fallback_attempts: FallbackAttempt[] = []

      if (chain) {
        if (Array.isArray(chain.fallback_timeline)) {
          fallback_attempts = chain.fallback_timeline.map((attempt, index) => normalizeFallbackAttempt(attempt, index))
        } else if (chainRequests.length > 1) {
          // fallback_timeline is null but chain.requests has all attempts — map to FallbackAttempt shape
          fallback_attempts = chainRequests.map((r, i) => normalizeFallbackAttempt(r, i))
        }
      }

      return { ...normalizeRequest(selectedRequest as unknown as Record<string, unknown>), fallback_attempts }
    },
  },

  smart: {
    // v2: GET /admin/smart/config
    config: async () => {
      if (USE_MOCK_DATA) {
        await delay(100 + Math.random() * 200)
        return { enabled: true, default_strategy: 'cheap-first', strategies: [] } as SmartConfig
      }
      return fetchAPI<SmartConfig>('/smart/config')
    },

    // v2: PUT /admin/smart/strategies/{name}
    updateStrategy: async (name: string, update: { enabled?: boolean; paid_fallback?: boolean }) => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 200)
        return { status: 'updated' }
      }
      return fetchAPI<{ status: string }>(`/smart/strategies/${encodeURIComponent(name)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(update),
      })
    },

    // v2: POST /admin/smart/test
    test: async (message: string) => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 200)
        return {
          advisory: { complexity: 'simple', score: 0.1, token_hint: 5, reason: 'mock' },
          cheap: { eligible: true, reasons: [], message_count: 1, total_chars: 20, approx_tokens: 5 }
        } as SmartTestResponse
      }
      return fetchAPI<SmartTestResponse>('/smart/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message }),
      })
    },

    // v2: GET /admin/smart/analytics
    // Live API returns { config: { enabled, default_strategy, strategies }, overall, strategies: [] }
    // Frontend SmartAnalytics type expects config at top level with strategies nested
    // Remap so data.config.strategies and data.strategies are both accessible
    analytics: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return { overall: null, strategies: [], routes: [], config: { enabled: true, default_strategy: 'cheap-first', strategies: [] } } as SmartAnalytics
      }
      const raw = await fetchAPI<{
        config: SmartConfig
        overall: SmartAnalytics['overall']
        strategies: SmartAnalytics['strategies']
        routes?: SmartAnalytics['routes']
      }>(`/smart/analytics?period=${period}`)
      return {
        ...raw,
        config: raw.config,
        overall: raw.overall,
        strategies: raw.strategies,
        routes: raw.routes ?? [],
      }
    },
  },

  observability: {
    // v2: GET /admin/observability/providers
    providers: async () => {
      if (USE_MOCK_DATA) {
        await delay(150 + Math.random() * 250)
        return { providers: [] } as ObservabilityProviders
      }
      return fetchAPI<ObservabilityProviders>('/observability/providers')
    },

    // v2: GET /admin/observability/summary
    summary: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return { overall: null, providers: [] } as ObservabilitySummary
      }
      return fetchAPI<ObservabilitySummary>(`/observability/summary?period=${period}`)
    },
  },

  analytics: {
    // v2: GET /admin/metrics/latency-percentiles — p50/p75/p95/p99 per provider + last-hour sparkline
    latencyPercentiles: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return {
          percentiles: [
            { provider: 'openai', p50_ms: 850, p75_ms: 1200, p95_ms: 2100, p99_ms: 4500, sample_count: 1420 },
            { provider: 'anthropic', p50_ms: 920, p75_ms: 1400, p95_ms: 2800, p99_ms: 6200, sample_count: 890 },
            { provider: 'gemini', p50_ms: 1100, p75_ms: 1800, p95_ms: 3500, p99_ms: 12000, sample_count: 430 },
          ],
          sparkline: Array.from({ length: 12 }, (_, i) => ({
            bucket_time: new Date(Date.now() - (11 - i) * 5 * 60000).toISOString(),
            avg_lat_ms: 900 + Math.random() * 600,
            count: 50 + Math.floor(Math.random() * 100),
          })),
        } as AnalyticsLatencyResponse
      }
      return fetchAPI<AnalyticsLatencyResponse>(`/metrics/latency-percentiles?period=${period}`)
    },

    // v2: GET /admin/metrics/error-taxonomy — 24h error taxonomy in 5-min buckets
    errorTaxonomy: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        const cats = ['rate_limit', 'auth_error', 'timeout', 'server_error', 'unknown']
        // 24h in 5-min buckets = 288 buckets; return first 24 for mock brevity
        return {
          buckets: Array.from({ length: 24 }, (_, i) => {
            const t = new Date(Date.now() - (23 - i) * 5 * 60000).toISOString()
            return cats.map(cat => ({ bucket_time: t, category: cat, error_count: Math.floor(Math.random() * 15) }))
          }).flat(),
        } as AnalyticsErrorTaxonomyResponse
      }
      return fetchAPI<AnalyticsErrorTaxonomyResponse>(`/metrics/error-taxonomy?period=${period}`)
    },

    // v2: GET /admin/metrics/fallback-cascade — fallback depth funnel
    fallbackCascade: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(150 + Math.random() * 250)
        return {
          depths: [
            { depth: 1, fallback_count: 412, failed_count: 23 },
            { depth: 2, fallback_count: 187, failed_count: 31 },
            { depth: 3, fallback_count: 64, failed_count: 18 },
            { depth: 4, fallback_count: 29, failed_count: 14 },
          ],
        } as AnalyticsFallbackCascadeResponse
      }
      return fetchAPI<AnalyticsFallbackCascadeResponse>(`/metrics/fallback-cascade?period=${period}`)
    },

    // v2: GET /admin/metrics/cost-per-token — provider x model cost-per-1k heatmap
    costPerToken: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return {
          cells: [
            { provider: 'openai', model: 'gpt-4o', cost_per_1k_tokens: 2.5, request_count: 890, avg_latency_ms: 1100 },
            { provider: 'openai', model: 'gpt-4o-mini', cost_per_1k_tokens: 0.3, request_count: 1203, avg_latency_ms: 650 },
            { provider: 'anthropic', model: 'claude-3-5-sonnet', cost_per_1k_tokens: 3.0, request_count: 567, avg_latency_ms: 1400 },
            { provider: 'anthropic', model: 'claude-3-opus', cost_per_1k_tokens: 15.0, request_count: 89, avg_latency_ms: 2200 },
            { provider: 'gemini', model: 'gemini-1.5-pro', cost_per_1k_tokens: 1.25, request_count: 340, avg_latency_ms: 1800 },
            { provider: 'gemini', model: 'gemini-2.0-flash', cost_per_1k_tokens: 0.08, request_count: 720, avg_latency_ms: 800 },
            { provider: 'meridian', model: 'meridian-3', cost_per_1k_tokens: 1.0, request_count: 234, avg_latency_ms: 950 },
            { provider: 'codex', model: 'codex模型', cost_per_1k_tokens: 2.0, request_count: 156, avg_latency_ms: 1050 },
          ],
        } as AnalyticsCostPerTokenResponse
      }
      return fetchAPI<AnalyticsCostPerTokenResponse>(`/metrics/cost-per-token?period=${period}`)
    },

    // v2: GET /admin/metrics/bedrock — per-model usage/cost/error breakdown for Bedrock
    bedrockMetrics: async (period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(150 + Math.random() * 250)
        return {
          models: [
            { model: 'anthropic.claude-3-5-sonnet-20241022-v2:0', request_count: 312, error_count: 4, total_tokens_in: 480000, total_tokens_out: 120000, total_cost_usd: 2.34, avg_latency_ms: 1420 },
            { model: 'anthropic.claude-3-haiku-20240307-v1:0', request_count: 890, error_count: 11, total_tokens_in: 1200000, total_tokens_out: 340000, total_cost_usd: 1.08, avg_latency_ms: 680 },
            { model: 'amazon.nova-pro-v1:0', request_count: 145, error_count: 2, total_tokens_in: 210000, total_tokens_out: 58000, total_cost_usd: 0.72, avg_latency_ms: 950 },
            { model: 'amazon.nova-lite-v1:0', request_count: 67, error_count: 0, total_tokens_in: 95000, total_tokens_out: 22000, total_cost_usd: 0.09, avg_latency_ms: 520 },
          ],
        } as BedrockMetricsResponse
      }
      const query = buildTimeRangeQuery(period)
      return fetchAPI<BedrockMetricsResponse>(`/metrics/bedrock${query ? `?${query}` : ''}`)
    },
  },

  providers: {
    // v2: GET /admin/providers
    // Live API returns { name, health, disabled, has_quota }[]
    // Transform to ProviderInfo shape for frontend compatibility
    status: async () => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return mockProvidersStatus
      }
      return normalizeProvidersResponse(await fetchAPI<unknown>('/providers'))
    },

    // v2: POST /admin/providers/{id}/enable
    enable: async (id: string) => {
      if (USE_MOCK_DATA) { await delay(200); return { status: 'enabled' } }
      return fetchAPI<{ status: string }>(`/providers/${encodeURIComponent(id)}/enable`, { method: 'POST' })
    },

    // v2: POST /admin/providers/{id}/disable
    disable: async (id: string) => {
      if (USE_MOCK_DATA) { await delay(200); return { status: 'disabled' } }
      return fetchAPI<{ status: string }>(`/providers/${encodeURIComponent(id)}/disable`, { method: 'POST' })
    },

    // v2: POST /admin/providers/{id}/reset-quota
    resetQuota: async (id: string) => {
      if (USE_MOCK_DATA) { await delay(200); return { status: 'reset' } }
      return fetchAPI<{ status: string }>(`/providers/${encodeURIComponent(id)}/reset-quota`, { method: 'POST' })
    },

    // v2: GET /admin/tokens/status — subscription token health (P10.2)
    // Live API returns a flat map: { "provider-name": { status, latency_ms, last_checked, ... } }
    tokensStatus: async () => {
      if (USE_MOCK_DATA) {
        await delay(150 + Math.random() * 200)
        return null
      }
      return fetchAPI<unknown>('/tokens/status')
        .then(normalizeTokenStatusResponse)
        .catch(() => null)
    },
  },

  // v2: "profiles" are "clients" in v2 terminology
  profiles: {
    // v2: GET /admin/clients
    // Live API returns Profile[] — add client_name = name for v1 compat
    list: async () => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return mockProfiles
      }
      return asArray(await fetchAPI<unknown>('/clients'), normalizeProfile)
    },

    usageAnalytics: async (id: string, period = '24h') => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return {
          summary: { request_count: 6, error_count: 1, fallback_count: 1, total_cost_usd: 0.84, total_savings_usd: 0, avg_latency_ms: 280, total_tokens_in: 3200, total_tokens_out: 1400 },
          breakdown: [
            { provider: 'claude-max', model: 'claude-sonnet-4.6', request_count: 3, error_count: 0, total_tokens_in: 1800, total_tokens_out: 900, total_cost_usd: 0, avg_latency_ms: 220 },
            { provider: 'openai', model: 'gpt-5.4', request_count: 2, error_count: 1, total_tokens_in: 900, total_tokens_out: 350, total_cost_usd: 0.84, avg_latency_ms: 410 },
            { provider: 'opencode', model: 'minimax-m2.7-highspeed', request_count: 1, error_count: 0, total_tokens_in: 500, total_tokens_out: 150, total_cost_usd: 0, avg_latency_ms: 180 },
          ],
        } as ProfileUsageAnalytics
      }
      const query = buildTimeRangeQuery(period)
      return fetchAPI<ProfileUsageAnalytics>(`/clients/${encodeURIComponent(id)}/usage/analytics${query ? `?${query}` : ''}`)
    },

    // v2: POST /admin/clients — returns api_key (shown only once)
    create: async (profile: Omit<Profile, 'id'>) => {
      if (USE_MOCK_DATA) {
        await delay(300 + Math.random() * 400)
        return { ...profile, id: String(Date.now()), api_key: 'llmr_mock_key_' + Date.now() } as CreateClientResponse
      }
      return fetchAPI<CreateClientResponse>('/clients', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(profile),
      })
    },

    // v2: PATCH /admin/clients/{id}
    update: async (id: number | string, profile: Partial<Profile>) => {
      if (USE_MOCK_DATA) {
        await delay(300 + Math.random() * 400)
        return { ...profile, id }
      }
      return fetchAPI<Profile>(`/clients/${id}`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(profile),
      })
    },

    // v2: POST /admin/clients/{id}/rotate-key
    rotateKey: async (id: string) => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 200)
        return { api_key: 'llmr_rotated_key_' + Date.now() } as RotateKeyResponse
      }
      return fetchAPI<RotateKeyResponse>(`/clients/${id}/rotate-key`, { method: 'POST' })
    },

    // v2: DELETE /admin/clients/{id} (soft deactivate)
    delete: async (id: number | string) => {
      if (USE_MOCK_DATA) {
        await delay(200 + Math.random() * 300)
        return true
      }
      const res = await fetchAPI<{ status: string }>(`/clients/${id}`, {
        method: 'DELETE',
      })
      return res.status === 'deactivated'
    },
  },
}
