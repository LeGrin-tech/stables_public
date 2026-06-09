import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { LatencyBadge, StatusBadge } from '@/components/StatusBadge'
import type { Request } from '@/lib/types'
import { getRequestSignals, requestSignalLabel } from './requestSignals'

interface RequestTableProps {
  requests: Request[]
  loading?: boolean
  emptyMessage?: string
  clientNameById?: Record<string, string>
  onRequestOpen: (request: Request) => void
}

function formatTimestamp(raw: string | undefined | null): { short: string; full: string } {
  if (!raw) return { short: '—', full: '' }
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return { short: raw, full: raw }
  return {
    short: date.toLocaleString('en-US', { month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' }),
    full: date.toISOString(),
  }
}

function statusFor(request: Request): string {
  return request.status ?? (request.status_code && request.status_code < 400 ? 'success' : 'error')
}

function clientLabelFor(request: Request, clientNameById: Record<string, string>): string {
  const name = clientNameById[request.client_id] || request.client_name
  if (name && name.trim()) return name
  if (!request.client_id) return '—'
  return `(unnamed client) ${request.client_id.slice(0, 8)}`
}

export function RequestTable({ requests, loading = false, emptyMessage = 'No requests found', clientNameById = {}, onRequestOpen }: RequestTableProps) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Time</TableHead>
          <TableHead>Request ID</TableHead>
          <TableHead>Client</TableHead>
          <TableHead>Route</TableHead>
          <TableHead>Provider</TableHead>
          <TableHead>Model</TableHead>
          <TableHead>Status</TableHead>
          <TableHead>Latency</TableHead>
          <TableHead>Signal</TableHead>
          <TableHead>Error</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {loading ? (
          Array.from({ length: 8 }).map((_, i) => (
            <TableRow key={i}>
              {Array.from({ length: 10 }).map((__, j) => <TableCell key={j}><Skeleton className="h-4 w-full" /></TableCell>)}
            </TableRow>
          ))
        ) : requests.length > 0 ? (
          requests.map((request) => {
            const ts = formatTimestamp(request.timestamp || request.created_at)
            const signals = getRequestSignals(request)
            return (
              <TableRow
                key={request.request_id || request.id}
                role="button"
                aria-label={`Open request ${request.request_id || request.id}`}
                tabIndex={0}
                className="cursor-pointer hover:bg-secondary/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
                onClick={() => onRequestOpen(request)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault()
                    onRequestOpen(request)
                  }
                }}
              >
                <TableCell className="font-mono text-sm whitespace-nowrap"><span title={ts.full}>{ts.short}</span></TableCell>
                <TableCell className="font-mono text-sm max-w-[180px] truncate">{request.request_id || '—'}</TableCell>
                <TableCell className="font-mono text-sm">
                  {clientLabelFor(request, clientNameById)}
                </TableCell>
                <TableCell className="font-mono text-xs">
                  <div>{request.router_mode || 'direct'}</div>
                  {request.smart_strategy ? <div className="text-muted-foreground">{request.smart_strategy}</div> : null}
                </TableCell>
                <TableCell className="font-mono text-xs">
                  <div>req: {request.requested_provider || '—'}</div>
                  <div className="text-muted-foreground">used: {request.served_provider || request.routed_provider || request.provider_used || '—'}</div>
                </TableCell>
                <TableCell className="font-mono text-xs max-w-[180px] truncate">
                  <div title={request.model_requested || undefined}>req: {request.model_requested || '—'}</div>
                  <div className="text-muted-foreground truncate" title={request.served_model || request.model_routed || undefined}>used: {request.served_model || request.model_routed || '—'}</div>
                </TableCell>
                <TableCell><StatusBadge status={statusFor(request)} /></TableCell>
                <TableCell><LatencyBadge latencyMs={request.latency_ms} /></TableCell>
                <TableCell>
                  <div className="flex flex-wrap gap-1">
                    {signals.length > 0 ? signals.slice(0, 2).map(signal => (
                      <Badge key={signal} variant="outline" className="text-[10px]">{requestSignalLabel(signal)}</Badge>
                    )) : <span className="text-muted-foreground">—</span>}
                  </div>
                </TableCell>
                <TableCell className="max-w-[240px] truncate text-sm">
                  {request.error_message || request.error_type ? (
                    <span aria-label={`Error: ${request.error_message || request.error_type}`} className="inline-flex items-center gap-2">
                      <Badge variant="destructive" className="text-[10px]">Error</Badge>
                      <span className="text-muted-foreground truncate">{request.error_message || request.error_type}</span>
                    </span>
                  ) : '—'}
                </TableCell>
              </TableRow>
            )
          })
        ) : (
          <TableRow>
            <TableCell colSpan={10} className="text-center py-8 text-muted-foreground">{emptyMessage}</TableCell>
          </TableRow>
        )}
      </TableBody>
    </Table>
  )
}
