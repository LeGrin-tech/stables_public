// Types aligned to Stables admin API response shapes.
// Updated for v2 parity (P8.5).

export interface MetricsOverview {
  period: string
  request_count: number
  fallback_count: number
  fallback_rate: number
  top_fallback_routes: Array<{ route: string; count: number }>
  error_count: number
  error_types: Array<{ error_type: string; error_count: number }>
  total_cost_usd: number
  total_savings_usd: number
  avg_latency_ms: number
  total_tokens_in: number
  total_tokens_out: number
  // v1 fields kept optional for SPA backward compat (not served by v2 yet)
  cache_hit_count?: number
  cacheable_count?: number
  cache_hit_rate?: number
  media_request_count?: number
  media_breakdown?: {
    transcription: number
    speech: number
    image_generation: number
  }
  media_provider_breakdown?: Array<{ provider: string; count: number }>
}

// v2: provider from GET /admin/providers — matches live API shape after transformation
// The API transformation normalizes raw { health: string } into { health: { status: string } }
export interface ProviderInfo {
  name: string
  health: {
    status: string // "healthy" | "degraded" | "unhealthy" | "unknown"
    last_checked?: string
  }
  // Only set when from /admin/providers; absent from /admin/metrics/health
  disabled?: boolean
  has_quota?: boolean
  // Deprecated/unavailable fields mapped from the live shape:
  /** @deprecated live API does not serve type — derive from health string */
  type?: string
  /** @deprecated live API does not serve is_paid flag */
  is_paid?: boolean
  /** @deprecated use !disabled instead */
  enabled?: boolean
  /** @deprecated use has_quota instead */
  quota_exhausted?: boolean
}

// v2: GET /admin/observability/summary — live API returns { overall, providers[] }
// Kept for backward compat with /admin/metrics/health which returns a map of ProviderInfo
export interface MetricsHealth {
  providers: Record<string, ProviderInfo>
  // v1 compat — may not be served by v2
  circuits?: Record<string, CircuitState>
}

export interface CircuitState {
  state: 'CLOSED' | 'OPEN' | 'HALF_OPEN'
  failures: number
  successes: number
  lastFailure: number | null
  lastStateChange: number
}

// v2: GET /admin/providers returns array of ProviderInfo
export type ProvidersStatus = ProviderInfo[]

// v2: usage_logs row — maps to GET /admin/requests items
// Updated to match live API response shape from the local gateway API
export interface Request {
  id: number
  request_id: string
  root_request_id: string
  chain_id: string
  client_id: string
  client_name?: string | null
  requested_provider?: string | null
  // Live API uses routed_provider; provider_used may also be present
  routed_provider?: string
  provider_used?: string
  model_requested: string | null
  model_routed: string
  model_actual: string | null
  is_paid: boolean
  tokens_input: number
  tokens_output: number
  cost_usd: number
  latency_ms: number
  status_code: number | null
  error_message: string | null
  router_mode: string
  smart_strategy?: string
  has_tool_use: boolean
  tool_call_count: number
  tool_choice?: string
  created_at: string
  // Additional fields from live API:
  operation?: string
  modality?: string
  integration_path?: string
  auth_source?: string
  upstream_host?: string
  billing_mode?: string
  cost_truth_source?: string
  observability_confidence?: string
  projected_savings_usd?: number
  strategy_confidence?: string
  provider_observability_json?: string
  had_thinking?: boolean
  attempt_seq?: number
  // v1 compat alias — mapped from created_at
  timestamp?: string
  // v1 compat field — served provider alias
  served_provider?: string | null
  // v1 compat field — served model alias
  served_model?: string | null
  // v1 compat
  cache_status?: string | null
  // v1 compat — derived from fallback_chain length > 1
  used_fallback?: number
  // v1 compat — error_message used as error_type when present
  error_type?: string | null
  // v1 compat
  tier?: string | null
  prompt_preview?: string | null
  status?: string
}

export interface RequestsResponse {
  items: Request[]
  total: number
  period?: string
  limit: number
  offset: number
}

export interface RequestDetail extends Request {
  fallback_chain?: string[]
  fallback_attempts?: FallbackAttempt[]
}

export interface FallbackAttempt {
  id?: number
  request_id?: string
  attempt_seq: number
  provider: string
  model: string
  status_code: number
  error_message: string
  latency_ms: number
  created_at?: string
}

export interface FallbackChainItem {
  provider: string
  models: string[]
}

// v2: Client (was Profile in v1)
// Matches live API response from GET /admin/clients
export interface Profile {
  id: string // v2 uses UUID
  name: string
  api_key_prefix: string
  allowed_providers: string[]
  allowed_models: string[] // v2 live API field
  preferred_provider: string // empty string when not set
  default_model: string
  fallback_chain: FallbackChainItem[]
  strategies_enabled: string[]
  cost_limit_monthly_usd: number
  rate_limit_rpm: number
  // v2 live API extra fields:
  copilot_initiator?: string
  observer_enabled?: boolean
  is_active: boolean
  created_at: string
  updated_at: string
}

// v2: response from POST /admin/clients — includes the API key (shown only once)
export interface CreateClientResponse extends Profile {
  api_key: string
}

// v2: response from POST /admin/clients/{id}/rotate-key
export interface RotateKeyResponse {
  api_key: string
}

export interface MetricsByProvider {
  provider: string
  request_count: number
  error_count: number
  avg_latency_ms: number
  total_cost_usd: number
  total_tokens_in: number
  total_tokens_out: number
}

// v2: by-client (was by-profile in v1)
export interface MetricsByProfile {
  client_id: string
  client_name: string
  request_count: number
  error_count: number
  fallback_count: number
  total_tokens_in: number
  total_tokens_out: number
  total_cost_usd: number
}

export interface ProfileUsageBreakdownRow {
  provider: string
  model: string
  request_count: number
  error_count: number
  total_tokens_in: number
  total_tokens_out: number
  total_cost_usd: number
  avg_latency_ms: number
}

export interface ProfileUsageAnalytics {
  summary: UsageSummary | null
  breakdown: ProfileUsageBreakdownRow[]
}

export interface CacheMetrics {
  enabled: boolean
  hits?: number
  misses?: number
  sets?: number
  ttl?: string
}

// v2: Smart config from GET /admin/smart/config
export interface SmartConfig {
  enabled: boolean
  default_strategy: string
  strategies: StrategyConfig[]
}

export interface StrategyConfig {
  name: string
  enabled: boolean
  description: string
  paid_fallback: boolean
  /** Dispatcher stage: "pre" picks the provider before the call; "post" rewrites the response after. */
  stage?: 'pre' | 'post' | string
  /** Implementation state: "ga" | "beta" | "alpha" | "planned". */
  status?: 'ga' | 'beta' | 'alpha' | 'planned' | string
}

// v2: Smart analytics from GET /admin/smart/analytics
export interface SmartAnalytics {
  overall: UsageSummary | null
  strategies: StrategyStats[]
  /** Top (provider, model) pairs per strategy — "routes under each strategy" view. */
  routes?: StrategyRouteStats[]
  config: SmartConfig
}

export interface StrategyStats {
  strategy: string
  request_count: number
  error_count: number
  fallback_count: number
  total_cost_usd: number
  avg_latency_ms: number
  projected_savings_usd: number
}

export interface StrategyRouteStats {
  strategy: string
  provider: string
  model: string
  request_count: number
  error_count: number
  total_cost_usd: number
  avg_latency_ms: number
}

export interface UsageSummary {
  request_count: number
  error_count: number
  fallback_count: number
  total_cost_usd: number
  error_cost_usd?: number // live API field
  total_savings_usd: number
  avg_latency_ms: number
  total_tokens_in: number
  total_tokens_out: number
}

// Per-model capability entry for providers with per-model variance (e.g. Bedrock)
export interface ModelCapabilityEntry {
  tool_calls: boolean
  streaming: boolean
  vision: boolean
  thinking: boolean
}

// v2: GET /admin/observability/providers
export interface ProviderCapability {
  name: string
  transport: string
  billing_mode: string
  cost_truth_source: string
  observability_confidence: string
  tool_calls: boolean
  streaming: boolean
  vision: boolean
  thinking: boolean
  /** Only present for providers with per-model capability variance (currently Bedrock) */
  model_capabilities?: Record<string, ModelCapabilityEntry>
}

export interface ObservabilityProviders {
  providers: ProviderCapability[]
}

// v2: GET /admin/observability/summary
export interface ProviderUsageStats {
  provider: string
  request_count: number
  error_count: number
  avg_latency_ms: number
  total_cost_usd: number
  total_tokens_in: number
  total_tokens_out: number
}

export interface ObservabilitySummary {
  overall: UsageSummary | null
  providers: ProviderUsageStats[]
}

// Hermes Analytics types
export interface LatencyPercentileRow {
  provider: string
  p50_ms: number
  p75_ms: number
  p95_ms: number
  p99_ms: number
  sample_count: number
}

export interface LatencySparklineBucket {
  bucket_time: string
  avg_lat_ms: number
  count: number
}

export interface ErrorTaxonomyRow {
  bucket_time: string
  category: string
  error_count: number
}

export interface FallbackCascadeRow {
  depth: number
  fallback_count: number
  failed_count: number
}

export interface CostPerTokenCell {
  provider: string
  model: string
  cost_per_1k_tokens: number
  request_count: number
  avg_latency_ms: number
}

export interface AnalyticsLatencyResponse {
  percentiles: LatencyPercentileRow[]
  sparkline: LatencySparklineBucket[]
}

export interface AnalyticsErrorTaxonomyResponse {
  buckets: ErrorTaxonomyRow[]
}

export interface AnalyticsFallbackCascadeResponse {
  depths: FallbackCascadeRow[]
}

export interface AnalyticsCostPerTokenResponse {
  cells: CostPerTokenCell[]
}

export interface BedrockModelRow {
  model: string
  request_count: number
  error_count: number
  total_tokens_in: number
  total_tokens_out: number
  total_cost_usd: number
  avg_latency_ms: number
}

export interface BedrockMetricsResponse {
  models: BedrockModelRow[]
}

export interface SmartTestResponse {
  advisory: {
    complexity: string
    score: number
    token_hint: number
    reason: string
  }
  cheap: {
    eligible: boolean
    reasons: string[]
    message_count: number
    total_chars: number
    approx_tokens: number
  }
  tiny_model?: {
    complexity: string
    reason: string
    model_hint?: string
  }
  judge?: {
    winner_index: number
    reason: string
    better_response: string
  }
}
