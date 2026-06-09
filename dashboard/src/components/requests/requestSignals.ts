import type { Request } from '@/lib/types'

export type RequestSignal = 'timeout' | 'provider_error' | 'invalid_api_key' | 'fallback' | 'tool_use' | 'slow'

const SLOW_REQUEST_MS = 5000

export function getRequestSignals(request: Request): RequestSignal[] {
  const message = `${request.error_type ?? ''} ${request.error_message ?? ''}`.toLowerCase()
  const signals: RequestSignal[] = []

  if (request.latency_ms > SLOW_REQUEST_MS) signals.push('slow')
  if (message.includes('timeout') || message.includes('deadline')) signals.push('timeout')
  if (message.includes('api key') || message.includes('unauthorized') || message.includes('auth')) signals.push('invalid_api_key')
  if (request.status === 'error' || (request.status_code ?? 0) >= 500 || message.includes('provider')) signals.push('provider_error')
  if (request.used_fallback === 1) signals.push('fallback')
  if (request.has_tool_use || request.tool_call_count > 0) signals.push('tool_use')

  return Array.from(new Set(signals))
}

export function requestSignalLabel(signal: RequestSignal): string {
  switch (signal) {
    case 'invalid_api_key': return 'Invalid API key'
    case 'provider_error': return 'Provider error'
    case 'tool_use': return 'Tool use'
    default: return signal.charAt(0).toUpperCase() + signal.slice(1)
  }
}
