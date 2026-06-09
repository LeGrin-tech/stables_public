import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RequestsPage } from './RequestsPage'
import { ObservabilityPage } from './ObservabilityPage'
import type { Request, RequestDetail } from '@/lib/types'

const requestRow: Request = {
  id: 101,
  request_id: 'req_ui_1',
  root_request_id: 'req_ui_1',
  chain_id: 'chain_ui_1',
  client_id: 'client-a',
  requested_provider: 'auto',
  model_requested: 'gpt-4o-mini',
  model_routed: 'gpt-4o-mini',
  model_actual: 'gpt-4o-mini',
  is_paid: true,
  tokens_input: 100,
  tokens_output: 25,
  cost_usd: 0.01,
  latency_ms: 420,
  status_code: 200,
  error_message: null,
  router_mode: 'auto',
  has_tool_use: false,
  tool_call_count: 0,
  created_at: '2026-05-13T10:00:00Z',
  served_provider: 'openai',
  served_model: 'gpt-4o-mini',
  status: 'success',
}

const requestDetail: RequestDetail = {
  ...requestRow,
  operation: 'chat.completions',
  modality: 'chat',
  integration_path: 'openai-compatible',
  auth_source: 'admin',
  upstream_host: 'api.openai.com',
  billing_mode: 'paygo',
  cost_truth_source: 'provider',
  observability_confidence: 'high',
}

const apiMocks = vi.hoisted(() => ({
  requestsMock: vi.fn(),
  requestMock: vi.fn(),
  profilesListMock: vi.fn(),
  providersMock: vi.fn(),
  summaryMock: vi.fn(),
}))

vi.mock('@/lib/api', () => ({
  api: {
    metrics: { requests: apiMocks.requestsMock, request: apiMocks.requestMock },
    profiles: { list: apiMocks.profilesListMock },
    observability: { providers: apiMocks.providersMock, summary: apiMocks.summaryMock },
  },
}))

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
  apiMocks.profilesListMock.mockResolvedValue([{ id: 'client-a', name: 'Admin Client' }])
  apiMocks.requestsMock.mockResolvedValue({ items: [requestRow], total: 1, limit: 50, offset: 0 })
  apiMocks.requestMock.mockResolvedValue(requestDetail)
  apiMocks.providersMock.mockResolvedValue({ providers: [] })
  apiMocks.summaryMock.mockResolvedValue({
    overall: {
      request_count: 10,
      error_count: 2,
      fallback_count: 3,
      total_cost_usd: 0.42,
      total_savings_usd: 0.1,
      avg_latency_ms: 650,
      total_tokens_in: 1000,
      total_tokens_out: 500,
    },
    providers: [],
  })
})

afterEach(() => cleanup())

describe('request investigation UI flows', () => {
  it('renders the requests table with mocked admin API data', async () => {
    render(<RequestsPage />)

    expect(await screen.findByRole('button', { name: 'Open request req_ui_1' })).toBeInTheDocument()
    expect(screen.getByText('Admin Client')).toBeInTheDocument()
    expect(screen.getByText(/used: openai/)).toBeInTheDocument()
  })

  it('loads newest requests first by default', async () => {
    render(<RequestsPage />)

    await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenCalled())
    expect(apiMocks.requestsMock).toHaveBeenLastCalledWith(expect.objectContaining({
      sort_by: 'created_at',
      sort_dir: 'desc',
    }))
  })

  it('normalizes legacy persisted blank sort values to newest first', async () => {
    localStorage.setItem('stables-request-filters', JSON.stringify({ sort_by: '', sort_dir: '' }))

    render(<RequestsPage />)

    await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenCalled())
    expect(apiMocks.requestsMock).toHaveBeenLastCalledWith(expect.objectContaining({
      sort_by: 'created_at',
      sort_dir: 'desc',
    }))
  })

  it.each(['', 'unknown_sort'])(
    'normalizes invalid persisted sort_by %s with ascending direction to newest first',
    async sortBy => {
      localStorage.setItem('stables-request-filters', JSON.stringify({ sort_by: sortBy, sort_dir: 'asc' }))

      render(<RequestsPage />)

      await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenCalled())
      expect(apiMocks.requestsMock).toHaveBeenLastCalledWith(expect.objectContaining({
        sort_by: 'created_at',
        sort_dir: 'desc',
      }))
    }
  )

  it('includes query when a quick query chip filters requests', async () => {
    const user = userEvent.setup()
    render(<RequestsPage />)
    await screen.findByRole('button', { name: 'Open request req_ui_1' })

    await user.click(screen.getByRole('button', { name: 'Timeout' }))

    await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenLastCalledWith(expect.objectContaining({ query: 'timeout' })))
  })

  it('drops legacy persisted client_id sentinel values before loading requests', async () => {
    localStorage.setItem('stables-request-filters', JSON.stringify({ client_id: 'default' }))

    render(<RequestsPage />)

    await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenCalled())
    expect(apiMocks.requestsMock).toHaveBeenLastCalledWith(expect.objectContaining({ client_id: '' }))
  })

  it('blocks invalid persisted client_id values before calling the requests API', async () => {
    localStorage.setItem('stables-request-filters', JSON.stringify({ client_id: 'not-a-uuid' }))

    render(<RequestsPage />)

    expect(await screen.findByText('Client ID must be a valid UUID.')).toBeInTheDocument()
    expect(apiMocks.requestsMock).not.toHaveBeenCalled()
  })

  it('passes backend-accepted persisted client_id UUID shapes to the requests API', async () => {
    const clientId = '00000000-0000-0000-0000-000000000001'
    localStorage.setItem('stables-request-filters', JSON.stringify({ client_id: clientId }))

    render(<RequestsPage />)

    await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenCalledWith(expect.objectContaining({ client_id: clientId })))
  })

  it('passes client name and smart router mode filters to the requests API', async () => {
    localStorage.setItem('stables-request-filters', JSON.stringify({ client_name: 'demo-client', router_mode: 'smart' }))

    render(<RequestsPage />)

    await waitFor(() => expect(apiMocks.requestsMock).toHaveBeenLastCalledWith(expect.objectContaining({
      client_name: 'demo-client',
      router_mode: 'smart',
    })))
  })

  it('opens the request detail dialog from a row click', async () => {
    const user = userEvent.setup()
    render(<RequestsPage />)

    await user.click(await screen.findByRole('button', { name: 'Open request req_ui_1' }))

    expect(await screen.findByRole('dialog', { name: 'Request req_ui_1' })).toBeInTheDocument()
    expect(apiMocks.requestMock).toHaveBeenCalledWith('req_ui_1', 101)
  })

  it('sets pending request filters and emits navigation from an observability incident card', async () => {
    const user = userEvent.setup()
    const navigateHandler = vi.fn()
    window.addEventListener('stables:navigate', navigateHandler)

    render(<ObservabilityPage />)
    await user.click(await screen.findByRole('button', { name: 'Open fallback requests' }))

    expect(localStorage.getItem('stables-pending-request-filter')).toBe(JSON.stringify({ used_fallback: 'true' }))
    expect(navigateHandler).toHaveBeenCalledWith(expect.objectContaining({ detail: 'requests' }))

    window.removeEventListener('stables:navigate', navigateHandler)
  })
})
