import { useState, useEffect } from 'react'
import { MetricCard } from '@/components/MetricCard'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { StatusBadge, StatusDot } from '@/components/StatusBadge'
import { Badge } from '@/components/ui/badge'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api } from '@/lib/api'
import type { MetricsOverview, ProvidersStatus } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { WarningCircle } from '@phosphor-icons/react'

// SECTION: Constants
const PERIOD_OPTIONS = [
  { value: '1h', label: 'Last hour' },
  { value: '24h', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: '30d', label: 'Last 30 days' },
] as const

const SKELETON_ROWS = [1, 2, 3] as const
const MAX_PROVIDER_LIST = 5
const MAX_FALLBACK_ROUTES = 5
const WARN_FALLBACK_RATE = 0.1
const WARN_LATENCY_MS = 5000

// SECTION: Shared class strings (Sonar: duplicated string literals)
const CLS_SKELETON_ROW = 'flex items-center justify-between'
const CLS_PROVIDER_META = 'text-sm text-muted-foreground font-mono'
const CLS_EMPTY_STATE = 'text-sm text-muted-foreground'

// SECTION: Helper functions
function resolveProviderStatus(provider: ProvidersStatus[number]): 'healthy' | 'degraded' | 'down' {
  if (provider.disabled) return 'down'
  if (!provider.has_quota) return 'degraded'
  return provider.health.status === 'healthy' ? 'healthy' : 'degraded'
}

function SkeletonRows() {
  return (
    <>
      {SKELETON_ROWS.map((i) => (
        <div key={i} className={CLS_SKELETON_ROW}>
          <Skeleton className="h-4 w-32" />
          <Skeleton className="h-4 w-16" />
        </div>
      ))}
    </>
  )
}

function ErrorAlert({ message }: { message: string }) {
  return (
    <div className="p-8">
      <Alert variant="destructive">
        <WarningCircle className="h-4 w-4" />
        <AlertDescription>{message}</AlertDescription>
      </Alert>
    </div>
  )
}

interface OverviewPageProps { refreshKey?: number }

export function OverviewPage({ refreshKey }: OverviewPageProps) {
  const [overview, setOverview] = useState<MetricsOverview | null>(null)
  const [providerList, setProviderList] = useState<ProvidersStatus | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [period, setPeriod] = useState('24h')

  useEffect(() => {
    let cancelled = false
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        const [overviewData, providerData] = await Promise.all([
          api.metrics.overview(period),
          api.providers.status(),
        ])
        if (!cancelled) {
          setOverview(overviewData)
          setProviderList(providerData)
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Failed to load metrics')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    }
    loadData()
    return () => { cancelled = true }
  }, [period, refreshKey])

  if (error) return <ErrorAlert message={error} />

  // SECTION: Render helpers
  const formatPct = (value: number | undefined, fallback: number) =>
    overview ? `${((value ?? fallback) * 100).toFixed(1)}%` : '—'

  const variantFor = (condition: boolean, warn: boolean) =>
    condition ? (warn ? 'warning' : 'error') : 'default'

  const fallbackVariant = variantFor(
    overview != null && overview.fallback_rate > WARN_FALLBACK_RATE, true
  )
  const latencyVariant = variantFor(
    overview != null && overview.avg_latency_ms > WARN_LATENCY_MS, true
  )
  const errorVariant = variantFor(
    overview != null && overview.error_count > 0, false
  )

  return (
    <div className="p-8 space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold tracking-tight">Overview</h1>
          <p className="text-muted-foreground mt-1">System metrics and provider health</p>
        </div>
        <Select value={period} onValueChange={setPeriod}>
          <SelectTrigger className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {PERIOD_OPTIONS.map(({ value, label }) => (
              <SelectItem key={value} value={value}>{label}</SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* Primary metrics */}
      <div className="grid gap-4 grid-cols-1 md:grid-cols-2 lg:grid-cols-4">
        <MetricCard title="Total Requests" value={overview?.request_count?.toLocaleString() ?? '—'} subtitle={period} loading={loading} />
        <MetricCard title="Errors" value={overview?.error_count?.toLocaleString() ?? '—'} subtitle={period} loading={loading} variant={errorVariant} />
        <MetricCard title="Total Cost" value={overview ? `$${overview.total_cost_usd.toFixed(2)}` : '—'} subtitle={overview ? `$${overview.total_savings_usd.toFixed(2)} saved` : ''} loading={loading} />
        <MetricCard title="Avg Latency" value={overview ? `${overview.avg_latency_ms.toLocaleString()}ms` : '—'} subtitle={period} loading={loading} variant={latencyVariant} />
      </div>

      {/* Secondary metrics */}
      <div className="grid gap-4 grid-cols-1 md:grid-cols-2 lg:grid-cols-4">
        <MetricCard title="Fallback Rate" value={formatPct(overview?.fallback_rate, 0)} subtitle={`${overview?.fallback_count ?? 0} fallbacks`} loading={loading} variant={fallbackVariant} />
        <MetricCard title="Cache Hit Rate" value={formatPct(overview?.cache_hit_rate, 0)} subtitle={`${overview?.cache_hit_count ?? 0} hits`} loading={loading} variant="success" />
        <MetricCard title="Input Tokens" value={overview?.total_tokens_in.toLocaleString() ?? '—'} subtitle={period} loading={loading} />
        <MetricCard title="Output Tokens" value={overview?.total_tokens_out.toLocaleString() ?? '—'} subtitle={period} loading={loading} />
      </div>

      <div className="grid gap-6 grid-cols-1 lg:grid-cols-2">
        {/* Provider Health */}
        <Card>
          <CardHeader><CardTitle className="text-lg">Provider Health</CardTitle></CardHeader>
          <CardContent>
            {loading ? (
              <div className="space-y-3"><SkeletonRows /></div>
            ) : providerList && providerList.length > 0 ? (
              <div className="space-y-3">
                {providerList.slice(0, MAX_PROVIDER_LIST).map((provider) => (
                  <div key={provider.name} className={CLS_SKELETON_ROW}>
                    <div className="flex items-center gap-3">
                      <StatusDot status={resolveProviderStatus(provider)} />
                      <span className="font-medium capitalize">{provider.name.replace(/_/g, ' ')}</span>
                    </div>
                    <div className={`flex items-center gap-3 ${CLS_PROVIDER_META}`}>
                      <StatusBadge status={provider.health.status ?? 'unknown'} />
                      {!provider.has_quota && <Badge variant="destructive" className="text-xs">Quota</Badge>}
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <p className={CLS_EMPTY_STATE}>No provider data available</p>
            )}
          </CardContent>
        </Card>

        {/* Top Fallback Routes */}
        <Card>
          <CardHeader><CardTitle className="text-lg">Top Fallback Routes</CardTitle></CardHeader>
          <CardContent>
            {loading ? (
              <div className="space-y-3"><SkeletonRows /></div>
            ) : overview && overview.top_fallback_routes.length > 0 ? (
              <div className="space-y-3">
                {overview.top_fallback_routes.slice(0, MAX_FALLBACK_ROUTES).map((route) => (
                  <div key={route.route} className={CLS_SKELETON_ROW}>
                    <span className="font-mono text-sm">{route.route}</span>
                    <span className={CLS_PROVIDER_META}>{route.count}×</span>
                  </div>
                ))}
              </div>
            ) : (
              <p className={CLS_EMPTY_STATE}>No fallback routes</p>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Top Error Types */}
      <Card>
        <CardHeader><CardTitle className="text-lg">Top Error Types</CardTitle></CardHeader>
        <CardContent>
          {loading ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Error Type</TableHead>
                  <TableHead className="text-right">Count</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {SKELETON_ROWS.map((i) => (
                  <TableRow key={i}>
                    <TableCell><Skeleton className="h-4 w-32" /></TableCell>
                    <TableCell><Skeleton className="h-4 w-16 ml-auto" /></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : overview && overview.error_types.length > 0 ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Error Type</TableHead>
                  <TableHead className="text-right">Count</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {overview.error_types.map((errorType) => (
                  <TableRow key={errorType.error_type}>
                    <TableCell className="font-mono">{errorType.error_type}</TableCell>
                    <TableCell className="text-right font-mono">{errorType.error_count.toLocaleString()}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className={CLS_EMPTY_STATE}>No errors</p>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
