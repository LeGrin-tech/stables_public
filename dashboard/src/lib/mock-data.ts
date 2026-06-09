import type {
  MetricsOverview,
  MetricsHealth,
  ProvidersStatus,
  RequestsResponse,
  RequestDetail,
  Profile,
} from './types'

export const mockOverview: MetricsOverview = {
  period: '24h',
  request_count: 3645,
  fallback_count: 159,
  fallback_rate: 0.0436,
  top_fallback_routes: [
    { route: 'copilot -> codex', count: 89 },
    { route: 'claude-max -> copilot', count: 42 },
    { route: 'codex -> openai', count: 28 },
  ],
  error_count: 192,
  error_types: [
    { error_type: 'authentication_failed', error_count: 142 },
    { error_type: 'rate_limit_exceeded', error_count: 35 },
    { error_type: 'timeout', error_count: 15 },
  ],
  total_cost_usd: 12.45,
  total_savings_usd: 847.32,
  avg_latency_ms: 2340,
  total_tokens_in: 1245000,
  total_tokens_out: 423000,
}

export const mockHealth: MetricsHealth = {
  providers: {
    'claude-max': {
      name: 'claude-max',
      type: 'subscription',
      is_paid: false,
      health: { status: 'healthy', last_checked: new Date().toISOString() },
      enabled: true,
      quota_exhausted: false,
    },
    'copilot': {
      name: 'copilot',
      type: 'subscription',
      is_paid: false,
      health: { status: 'healthy', last_checked: new Date().toISOString() },
      enabled: true,
      quota_exhausted: false,
    },
    'openai-pro-1': {
      name: 'openai-pro-1',
      type: 'subscription',
      is_paid: false,
      health: { status: 'degraded', last_checked: new Date().toISOString() },
      enabled: true,
      quota_exhausted: true,
    },
    'opencode': {
      name: 'opencode',
      type: 'subscription',
      is_paid: false,
      health: { status: 'healthy', last_checked: new Date().toISOString() },
      enabled: true,
      quota_exhausted: false,
    },
    'anthropic': {
      name: 'anthropic',
      type: 'api',
      is_paid: true,
      health: { status: 'healthy' },
      enabled: true,
      quota_exhausted: false,
    },
    'openai': {
      name: 'openai',
      type: 'api',
      is_paid: true,
      health: { status: 'healthy' },
      enabled: true,
      quota_exhausted: false,
    },
  },
}

export const mockProvidersStatus: ProvidersStatus = [
  { name: 'claude-max', type: 'subscription', is_paid: false, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
  { name: 'copilot', type: 'subscription', is_paid: false, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
  { name: 'openai-pro-1', type: 'subscription', is_paid: false, health: { status: 'degraded' }, enabled: true, quota_exhausted: true },
  { name: 'opencode', type: 'subscription', is_paid: false, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
  { name: 'anthropic', type: 'api', is_paid: true, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
  { name: 'openai', type: 'api', is_paid: true, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
  { name: 'gemini', type: 'api', is_paid: true, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
  { name: 'openrouter', type: 'api', is_paid: true, health: { status: 'healthy' }, enabled: true, quota_exhausted: false },
]

const generateMockRequest = (id: number) => ({
  id,
  request_id: `req_${id}`,
  root_request_id: `root_${id}`,
  chain_id: `chain_${id}`,
  client_id: ['client-1', 'client-2', 'client-3'][Math.floor(Math.random() * 3)],
  provider_used: ['claude-max', 'copilot', 'openai-pro-1', 'opencode', 'anthropic'][Math.floor(Math.random() * 5)],
  model_requested: ['claude-sonnet-4', 'gpt-4o', 'router/auto', 'gemini-2.5-flash'][Math.floor(Math.random() * 4)],
  model_routed: ['claude-sonnet-4', 'gpt-4o', 'claude-sonnet-4.6', 'gemini-2.5-flash'][Math.floor(Math.random() * 4)],
  model_actual: ['claude-sonnet-4', 'gpt-4o', 'claude-sonnet-4.6', 'gemini-2.5-flash'][Math.floor(Math.random() * 4)],
  is_paid: Math.random() > 0.85,
  tokens_input: Math.floor(Math.random() * 2000) + 100,
  tokens_output: Math.floor(Math.random() * 1000) + 50,
  cost_usd: Math.random() * 0.05,
  latency_ms: Math.floor(Math.random() * 5000) + 100,
  status_code: Math.random() > 0.15 ? 200 : [401, 429, 500][Math.floor(Math.random() * 3)],
  error_message: Math.random() > 0.85 ? ['auth_expired', 'rate_limit', 'timeout'][Math.floor(Math.random() * 3)] : null,
  router_mode: ['direct', 'auto', 'mini', 'smart'][Math.floor(Math.random() * 4)],
  smart_strategy: Math.random() > 0.7 ? 'cheap-first' : '',
  has_tool_use: Math.random() > 0.7,
  tool_call_count: Math.random() > 0.7 ? Math.floor(Math.random() * 5) + 1 : 0,
  tool_choice: '',
  created_at: new Date(Date.now() - Math.random() * 86400000).toISOString(),
})

export const mockRequests: RequestsResponse = {
  items: Array.from({ length: 50 }, (_, i) => generateMockRequest(15958 - i)),
  total: 2192,
  period: '24h',
  limit: 50,
  offset: 0,
}

export const generateMockRequestDetail = (id: number): RequestDetail => ({
  ...generateMockRequest(id),
  fallback_chain: Math.random() > 0.8 ? ['claude-max', 'copilot'] : undefined,
  fallback_attempts: Math.random() > 0.8 ? [
    {
      id: 1,
      request_id: `req_${id}`,
      attempt_seq: 0,
      provider: 'claude-max',
      model: 'claude-sonnet-4',
      status_code: 429,
      error_message: 'rate_limit',
      latency_ms: 150,
      created_at: new Date().toISOString(),
    },
  ] : undefined,
})

export const mockProfiles: Profile[] = [
  {
    id: 'a1b2c3d4-1111-2222-3333-444455556666',
    name: 'production-app',
    api_key_prefix: 'llmr_abc',
    allowed_providers: ['claude-max', 'copilot', 'codex', 'opencode'],
    allowed_models: ['router/auto', 'claude-sonnet-4.6', 'gpt-5.4', 'minimax-m2.5'],
    preferred_provider: 'auto',
    default_model: 'router/auto',
    fallback_chain: [
      { provider: 'copilot', models: ['claude-sonnet-4.6'] },
      { provider: 'codex', models: ['gpt-5.4'] },
      { provider: 'opencode', models: ['minimax-m2.5'] },
    ],
    strategies_enabled: ['advisory', 'cheap-first'],
    cost_limit_monthly_usd: 0,
    rate_limit_rpm: 60,
    is_active: true,
    created_at: '2026-04-01T00:00:00Z',
    updated_at: '2026-04-13T00:00:00Z',
  },
  {
    id: 'b2c3d4e5-2222-3333-4444-555566667777',
    name: 'test-client',
    api_key_prefix: 'llmr_xyz',
    allowed_providers: ['claude-max', 'copilot', 'openai'],
    allowed_models: ['claude-sonnet-4'],
    preferred_provider: 'auto',
    default_model: 'claude-sonnet-4',
    fallback_chain: [
      { provider: 'claude-max', models: ['claude-sonnet-4'] },
      { provider: 'copilot', models: ['claude-sonnet-4'] },
    ],
    strategies_enabled: [],
    cost_limit_monthly_usd: 0,
    rate_limit_rpm: 30,
    is_active: true,
    created_at: '2026-04-05T00:00:00Z',
    updated_at: '2026-04-12T00:00:00Z',
  },
]
