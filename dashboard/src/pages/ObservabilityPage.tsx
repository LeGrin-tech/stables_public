import { Fragment, useState, useEffect } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api } from '@/lib/api'
import type { ObservabilityProviders, ObservabilitySummary } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { WarningCircle } from '@phosphor-icons/react'

interface ObservabilityPageProps { refreshKey?: number }
export function ObservabilityPage({ refreshKey }: ObservabilityPageProps) {
  const [providers, setProviders] = useState<ObservabilityProviders | null>(null)
  const [summary, setSummary] = useState<ObservabilitySummary | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        const [p, s] = await Promise.all([
          api.observability.providers(),
          api.observability.summary(),
        ])
        setProviders(p)
        setSummary(s)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load observability data')
      } finally {
        setLoading(false)
      }
    }
    loadData()
  }, [refreshKey])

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

  const confidenceColor = (level: string) => {
    switch (level) {
      case 'high': return 'default'
      case 'medium': return 'secondary'
      default: return 'outline'
    }
  }

  function openRequestsFilter(filters: Record<string, string>) {
    localStorage.setItem('stables-pending-request-filter', JSON.stringify(filters))
    window.dispatchEvent(new CustomEvent('stables:navigate', { detail: 'requests' }))
  }

  const totalRequests = summary?.overall?.request_count ?? 0
  const errorCount = summary?.overall?.error_count ?? 0
  const fallbackCount = summary?.overall?.fallback_count ?? 0
  const errorRate = totalRequests > 0 ? (errorCount / totalRequests) * 100 : 0
  const fallbackRate = totalRequests > 0 ? (fallbackCount / totalRequests) * 100 : 0

  return (
    <div className="p-8 space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Observability</h1>
        <p className="text-muted-foreground mt-1">Provider capabilities, billing truth, and confidence levels</p>
      </div>

      {loading ? (
        <div className="space-y-4">
          <div className="grid gap-4 grid-cols-2 md:grid-cols-4">
            {Array.from({ length: 4 }).map((_, i) => <Skeleton key={i} className="h-28" />)}
          </div>
          <Skeleton className="h-64" />
          <Skeleton className="h-48" />
        </div>
      ) : (
        <>
          <div className="grid gap-4 grid-cols-2 md:grid-cols-4">
            <Card><CardHeader className="pb-2"><CardTitle className="text-sm text-muted-foreground">Total Requests</CardTitle></CardHeader><CardContent><div className="text-2xl font-mono font-bold">{totalRequests.toLocaleString()}</div></CardContent></Card>
            <Card><CardHeader className="pb-2"><CardTitle className="text-sm text-muted-foreground">Error Rate</CardTitle></CardHeader><CardContent><div className="text-2xl font-mono font-bold">{errorRate.toFixed(1)}%</div></CardContent></Card>
            <Card><CardHeader className="pb-2"><CardTitle className="text-sm text-muted-foreground">Avg Latency</CardTitle></CardHeader><CardContent><div className="text-2xl font-mono font-bold">{summary?.overall?.avg_latency_ms ?? 0}ms</div></CardContent></Card>
            <Card><CardHeader className="pb-2"><CardTitle className="text-sm text-muted-foreground">Fallback Rate</CardTitle></CardHeader><CardContent><div className="text-2xl font-mono font-bold">{fallbackRate.toFixed(1)}%</div></CardContent></Card>
          </div>

          <div className="grid gap-4 md:grid-cols-3">
            <Card className="border-destructive/20">
              <CardHeader><CardTitle className="text-sm">Error Signals</CardTitle></CardHeader>
              <CardContent className="space-y-3"><p className="text-sm text-muted-foreground">{errorCount.toLocaleString()} failed requests in the selected window.</p><Button size="sm" variant="outline" onClick={() => openRequestsFilter({ status: 'error' })}>Open error requests</Button></CardContent>
            </Card>
            <Card className="border-amber-300/70 dark:border-amber-500/30">
              <CardHeader><CardTitle className="text-sm">Slow Signals</CardTitle></CardHeader>
              <CardContent className="space-y-3"><p className="text-sm text-muted-foreground">Sort request explorer by latency to inspect slow calls.</p><Button size="sm" variant="outline" onClick={() => openRequestsFilter({ sort_by: 'latency_ms', sort_dir: 'desc' })}>Open slow requests</Button></CardContent>
            </Card>
            <Card className="border-primary/20">
              <CardHeader><CardTitle className="text-sm">Fallback Signals</CardTitle></CardHeader>
              <CardContent className="space-y-3"><p className="text-sm text-muted-foreground">{fallbackCount.toLocaleString()} requests used fallback routing.</p><Button size="sm" variant="outline" onClick={() => openRequestsFilter({ used_fallback: 'true' })}>Open fallback requests</Button></CardContent>
            </Card>
          </div>

          {/* Capability matrix */}
          {providers && (
            <Card>
              <CardHeader>
                <CardTitle>Provider Capability Matrix</CardTitle>
              </CardHeader>
              <CardContent>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Provider</TableHead>
                      <TableHead>Transport</TableHead>
                      <TableHead>Billing</TableHead>
                      <TableHead>Cost Source</TableHead>
                      <TableHead>Confidence</TableHead>
                      <TableHead className="text-center">Tools</TableHead>
                      <TableHead className="text-center">Stream</TableHead>
                      <TableHead className="text-center">Vision</TableHead>
                      <TableHead className="text-center">Thinking</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {providers.providers.map((p) => {
                      const hasMixedCaps = p.model_capabilities && Object.keys(p.model_capabilities).length > 0
                      return (
                        <Fragment key={p.name}>
                          <TableRow key={p.name}>
                            <TableCell className="font-mono font-medium">{p.name}</TableCell>
                            <TableCell className="text-xs text-muted-foreground">{p.transport}</TableCell>
                            <TableCell>
                              <Badge variant="outline" className="text-xs">{p.billing_mode}</Badge>
                            </TableCell>
                            <TableCell className="text-xs">{p.cost_truth_source}</TableCell>
                            <TableCell>
                              <Badge variant={confidenceColor(p.observability_confidence)} className="text-xs">
                                {p.observability_confidence}
                              </Badge>
                            </TableCell>
                            <TableCell className="text-center">
                              {hasMixedCaps ? <span className="text-xs text-muted-foreground">mixed</span> : (p.tool_calls ? '+' : '-')}
                            </TableCell>
                            <TableCell className="text-center">
                              {hasMixedCaps ? <span className="text-xs text-muted-foreground">mixed</span> : (p.streaming ? '+' : '-')}
                            </TableCell>
                            <TableCell className="text-center">
                              {hasMixedCaps ? <span className="text-xs text-muted-foreground">mixed</span> : (p.vision ? '+' : '-')}
                            </TableCell>
                            <TableCell className="text-center">
                              {hasMixedCaps ? <span className="text-xs text-muted-foreground">mixed</span> : (p.thinking ? '+' : '-')}
                            </TableCell>
                          </TableRow>
                          {hasMixedCaps && Object.entries(p.model_capabilities!).map(([alias, caps]) => (
                            <TableRow key={`${p.name}-${alias}`} className="bg-muted/30">
                              <TableCell className="pl-8 font-mono text-xs text-muted-foreground">↳ {alias}</TableCell>
                              <TableCell colSpan={3} />
                              <TableCell />
                              <TableCell className="text-center text-xs">{caps.tool_calls ? '+' : '-'}</TableCell>
                              <TableCell className="text-center text-xs">{caps.streaming ? '+' : '-'}</TableCell>
                              <TableCell className="text-center text-xs">{caps.vision ? '+' : '-'}</TableCell>
                              <TableCell className="text-center text-xs">{caps.thinking ? '+' : '-'}</TableCell>
                            </TableRow>
                          ))}
                        </Fragment>
                      )
                    })}
                  </TableBody>
                </Table>
              </CardContent>
            </Card>
          )}

          {providers && providers.providers.length === 0 && !summary?.overall && (
            <Card><CardContent className="py-12 text-center text-sm text-muted-foreground">No observability data available yet.</CardContent></Card>
          )}

          {/* Provider usage summary */}
          {summary && summary.providers.length > 0 && (
            <Card>
              <CardHeader>
                <CardTitle>Provider Usage (24h)</CardTitle>
              </CardHeader>
              <CardContent>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Provider</TableHead>
                      <TableHead className="text-right">Requests</TableHead>
                      <TableHead className="text-right">Errors</TableHead>
                      <TableHead className="text-right">Avg Latency</TableHead>
                      <TableHead className="text-right">Cost</TableHead>
                      <TableHead className="text-right">Tokens In</TableHead>
                      <TableHead className="text-right">Tokens Out</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {summary.providers.map((p) => (
                      <TableRow key={p.provider}>
                        <TableCell className="font-mono">{p.provider}</TableCell>
                        <TableCell className="text-right">{p.request_count}</TableCell>
                        <TableCell className="text-right">{p.error_count}</TableCell>
                        <TableCell className="text-right">{p.avg_latency_ms}ms</TableCell>
                        <TableCell className="text-right font-mono">${p.total_cost_usd.toFixed(4)}</TableCell>
                        <TableCell className="text-right">{p.total_tokens_in.toLocaleString()}</TableCell>
                        <TableCell className="text-right">{p.total_tokens_out.toLocaleString()}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </CardContent>
            </Card>
          )}

          {/* Overall summary */}
          {summary?.overall && (
            <Card>
              <CardHeader>
                <CardTitle>Overall Summary</CardTitle>
              </CardHeader>
              <CardContent>
                <div className="grid gap-4 grid-cols-2 md:grid-cols-4">
                  <div>
                    <div className="text-sm text-muted-foreground">Total Requests</div>
                    <div className="text-lg font-mono">{summary.overall.request_count}</div>
                  </div>
                  <div>
                    <div className="text-sm text-muted-foreground">Error Rate</div>
                    <div className="text-lg font-mono">
                      {summary.overall.request_count > 0
                        ? ((summary.overall.error_count / summary.overall.request_count) * 100).toFixed(1)
                        : 0}%
                    </div>
                  </div>
                  <div>
                    <div className="text-sm text-muted-foreground">Total Cost</div>
                    <div className="text-lg font-mono">${summary.overall.total_cost_usd.toFixed(4)}</div>
                  </div>
                  <div>
                    <div className="text-sm text-muted-foreground">Avg Latency</div>
                    <div className="text-lg font-mono">{summary.overall.avg_latency_ms}ms</div>
                  </div>
                </div>
              </CardContent>
            </Card>
          )}
        </>
      )}
    </div>
  )
}
