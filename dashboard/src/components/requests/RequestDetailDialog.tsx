import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import { LatencyBadge, StatusBadge } from '@/components/StatusBadge'
import type { RequestDetail } from '@/lib/types'
import { Copy } from '@phosphor-icons/react'
import { toast } from 'sonner'
import { getRequestSignals, requestSignalLabel } from './requestSignals'
import type { ReactNode } from 'react'

interface RequestDetailDialogProps {
  request: RequestDetail | null
  loading?: boolean
  onOpenChange: (open: boolean) => void
  onFilter?: (field: string, value: string) => void
}

function copyText(label: string, text: string) {
  navigator.clipboard.writeText(text)
  toast.success(`${label} copied to clipboard`)
}

function Field({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div>
      <div className="text-muted-foreground">{label}</div>
      <div className="font-mono break-all">{value || '—'}</div>
    </div>
  )
}

export function RequestDetailDialog({ request, loading = false, onOpenChange, onFilter }: RequestDetailDialogProps) {
  const signals = request ? getRequestSignals(request) : []
  const rawObservability = request ? JSON.stringify({
    request_id: request.request_id,
    operation: request.operation,
    modality: request.modality,
    integration_path: request.integration_path,
    auth_source: request.auth_source,
    upstream_host: request.upstream_host,
    billing_mode: request.billing_mode,
    cost_truth_source: request.cost_truth_source,
    observability_confidence: request.observability_confidence,
    provider_observability_json: request.provider_observability_json,
  }, null, 2) : ''

  return (
    <Dialog open={!!request || loading} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl max-h-[80vh] overflow-y-auto">
        {loading ? (
          <div className="space-y-4 py-4">
            <DialogHeader>
              <DialogTitle className="sr-only">Loading request detail</DialogTitle>
              <DialogDescription className="sr-only">Loading request investigation detail.</DialogDescription>
            </DialogHeader>
            <Skeleton className="h-6 w-48" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
          </div>
        ) : request && (
          <>
            <DialogHeader>
              <DialogTitle className="font-mono">Request {request.request_id || `#${request.id}`}</DialogTitle>
              <DialogDescription>Request routing, usage, cost, errors, and raw observability metadata.</DialogDescription>
            </DialogHeader>
            <div className="space-y-6 text-sm">
              <section>
                <div className="flex flex-wrap items-center gap-2 mb-3">
                  <StatusBadge status={request.status ?? ((request.status_code ?? 0) < 400 ? 'success' : 'error')} />
                  <LatencyBadge latencyMs={request.latency_ms} />
                  {signals.map(signal => <Badge key={signal} variant="outline">{requestSignalLabel(signal)}</Badge>)}
                </div>
                <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
                  <Field label="Client" value={request.client_name || request.client_id} />
                  <Field label="Time" value={request.timestamp || request.created_at} />
                  <Field label="Router Mode" value={request.router_mode || '—'} />
                  <Field label="Status Code" value={request.status_code ?? '—'} />
                </div>
              </section>

              <Separator />

              <section>
                <h3 className="font-semibold mb-3">Routing</h3>
                <div className="grid grid-cols-2 gap-4">
                  <Field label="Requested Provider" value={request.requested_provider || 'Auto'} />
                  <Field label="Served Provider" value={request.served_provider || '—'} />
                  <Field label="Requested Model" value={request.model_requested || 'Auto'} />
                  <Field label="Served Model" value={request.served_model || '—'} />
                </div>
                <div className="flex flex-wrap gap-2 mt-3">
                  {request.served_provider && onFilter && <Button size="sm" variant="outline" onClick={() => onFilter('provider', request.served_provider ?? '')}>Filter provider</Button>}
                  {request.client_id && onFilter && <Button size="sm" variant="outline" onClick={() => onFilter('client_id', request.client_id)}>Filter client</Button>}
                  {request.router_mode && onFilter && <Button size="sm" variant="outline" onClick={() => onFilter('router_mode', request.router_mode)}>Filter router mode</Button>}
                </div>
              </section>

              <Separator />

              <section>
                <h3 className="font-semibold mb-3">Usage & Cost</h3>
                <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
                  <Field label="Input Tokens" value={request.tokens_input.toLocaleString()} />
                  <Field label="Output Tokens" value={request.tokens_output.toLocaleString()} />
                  <Field label="Cost" value={`$${request.cost_usd.toFixed(4)}`} />
                  <Field label="Projected Savings" value={request.projected_savings_usd ? `$${request.projected_savings_usd.toFixed(4)}` : '—'} />
                </div>
              </section>

              {(request.has_tool_use || request.tool_call_count > 0 || request.tool_choice) && (
                <><Separator /><section><h3 className="font-semibold mb-3">Tools</h3><div className="grid grid-cols-2 gap-4"><Field label="Tool Calls" value={request.tool_call_count} /><Field label="Tool Choice" value={request.tool_choice || '—'} /></div></section></>
              )}

              {request.error_message && (
                <><Separator /><section><div className="flex items-center justify-between mb-2"><h3 className="font-semibold text-destructive">Error</h3><Button size="sm" variant="ghost" onClick={() => copyText('Error', request.error_message ?? '')}><Copy className="w-4 h-4" /></Button></div><pre className="bg-muted p-4 rounded-md text-xs font-mono overflow-x-auto">{request.error_message}</pre></section></>
              )}

              {request.fallback_attempts && request.fallback_attempts.length > 0 && (
                <><Separator /><section><h3 className="font-semibold mb-3">Fallback Attempts</h3><div className="space-y-2">{request.fallback_attempts.map((attempt, i) => <div key={attempt.id ?? i} className="flex items-center gap-3 border rounded-md p-3"><Badge variant="outline">{attempt.attempt_seq}</Badge><div className="flex-1 min-w-0"><div className="font-mono truncate">{attempt.provider} / {attempt.model}</div><div className="text-xs text-muted-foreground truncate">{attempt.error_message || 'attempt recorded'}</div></div><Badge variant={attempt.status_code < 400 ? 'default' : 'destructive'}>{attempt.status_code}</Badge><span className="text-xs text-muted-foreground">{attempt.latency_ms}ms</span></div>)}</div></section></>
              )}

              <Separator />

              <section>
                <div className="flex items-center justify-between mb-2">
                  <h3 className="font-semibold">Raw Observability</h3>
                  <Button size="sm" variant="ghost" onClick={() => copyText('Observability', rawObservability)}><Copy className="w-4 h-4" /></Button>
                </div>
                <pre className="bg-muted p-4 rounded-md text-xs font-mono overflow-x-auto max-h-56">{rawObservability}</pre>
              </section>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
