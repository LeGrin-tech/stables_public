import { useState, useEffect } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { StatusDot } from '@/components/StatusBadge'
import { api } from '@/lib/api'
import type { ProvidersStatus, MetricsByProvider } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { WarningCircle, ArrowCounterClockwise } from '@phosphor-icons/react'
import { Separator } from '@/components/ui/separator'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'

// SECTION: token health types
type TokenStatus = 'ok' | 'auth_expired' | 'quota_exhausted' | 'unreachable' | 'stale' | 'unchecked' | 'unconfigured' | 'disabled' | 'error' | 'unknown' | 'healthy'
type TokenHealthEntry = { status: TokenStatus; last_checked?: string; latency_ms?: number; auth_state?: string }
type TokenHealthMap = Record<string, TokenHealthEntry> | null

const METRICS_WINDOW = '24h'

// SECTION: type guard
function isTokenHealthMap(value: unknown): value is Record<string, TokenHealthEntry> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

// SECTION: badge styling
const TOKEN_BADGE_GREEN = 'bg-green-500/15 text-green-700 border-green-500/30'
const TOKEN_BADGE_YELLOW = 'bg-yellow-500/15 text-yellow-700 border-yellow-500/30'
const TOKEN_BADGE_RED = 'bg-red-500/15 text-red-700 border-red-500/30'
const TOKEN_BADGE_DEFAULT = 'bg-muted text-muted-foreground border-border'

function tokenStatusBadgeClass(status: TokenStatus): string {
  switch (status) {
    case 'ok':
    case 'healthy': return TOKEN_BADGE_GREEN
    case 'quota_exhausted':
    case 'stale':
    case 'unchecked':
    case 'unconfigured': return TOKEN_BADGE_YELLOW
    case 'auth_expired':
    case 'unreachable':
    case 'disabled':
    case 'error': return TOKEN_BADGE_RED
    default: return TOKEN_BADGE_DEFAULT
  }
}

// SECTION: metrics helpers
function buildMetricsMap(metrics: MetricsByProvider[]): Record<string, MetricsByProvider> {
  return metrics.reduce((acc, m) => { acc[m.provider] = m; return acc }, {} as Record<string, MetricsByProvider>)
}

// SECTION: display name helper
const fmtName = (s: string) => s.replace(/_/g, ' ')

// SECTION: ProviderCard sub-component
interface ProviderCardProps {
  provider: ProvidersStatus[number]
  metrics: MetricsByProvider | undefined
  toggling: string | null
  onToggle: (name: string, currentlyEnabled: boolean) => void
  onResetQuota: (name: string) => void
}

function ProviderCard({ provider, metrics, toggling, onToggle, onResetQuota }: ProviderCardProps) {
  const isToggling = toggling === provider.name
  const isEnabled = !provider.disabled
  const isHealthy = provider.health?.status === 'healthy'

  return (
    <Card className="relative">
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle className="text-lg capitalize">{fmtName(provider.name)}</CardTitle>
          <StatusDot status={isEnabled ? (isHealthy ? 'healthy' : 'degraded') : 'down'} pulse={isEnabled} />
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Enabled</span>
          <Switch checked={isEnabled} disabled={isToggling} onCheckedChange={() => onToggle(provider.name, !isEnabled)} />
        </div>
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Health</span>
          <Badge variant={isHealthy ? 'default' : 'destructive'} className="text-xs">{provider.health?.status ?? 'unknown'}</Badge>
        </div>
        {!provider.has_quota && (
          <div className="flex items-center justify-between">
            <span className="text-sm text-muted-foreground">Quota</span>
            <div className="flex items-center gap-2">
              <Badge variant="destructive" className="text-xs">Exhausted</Badge>
              <Button size="sm" variant="outline" disabled={isToggling} onClick={() => onResetQuota(provider.name)}>
                <ArrowCounterClockwise className="w-3 h-3 mr-1" />Reset
              </Button>
            </div>
          </div>
        )}
        {metrics && (
          <>
            <Separator />
            <div className="space-y-1.5 text-sm">
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Requests (24h)</span>
                <span className="font-mono">{metrics.request_count.toLocaleString()}</span>
              </div>
              {metrics.error_count > 0 && (
                <div className="flex items-center justify-between">
                  <span className="text-muted-foreground">Errors</span>
                  <span className="font-mono text-destructive">{metrics.error_count.toLocaleString()}</span>
                </div>
              )}
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Avg Latency</span>
                <span className="font-mono">{metrics.avg_latency_ms.toLocaleString()}ms</span>
              </div>
              {metrics.total_cost_usd > 0 && (
                <div className="flex items-center justify-between">
                  <span className="text-muted-foreground">Cost</span>
                  <span className="font-mono">${metrics.total_cost_usd.toFixed(2)}</span>
                </div>
              )}
            </div>
          </>
        )}
        {provider.health?.last_checked && (
          <div className="text-xs text-muted-foreground">Last checked: {new Date(provider.health.last_checked).toLocaleTimeString()}</div>
        )}
      </CardContent>
    </Card>
  )
}

// SECTION: TokenHealth section
function TokenHealthSection({ tokenHealth }: { tokenHealth: TokenHealthMap }) {
  if (!isTokenHealthMap(tokenHealth) || Object.keys(tokenHealth).length === 0) return null
  return (
    <Card>
      <CardHeader><CardTitle className="text-base">Subscription Token Health</CardTitle></CardHeader>
      <CardContent className="space-y-2">
        {Object.entries(tokenHealth).map(([name, info]) => (
          <div key={name} className="flex items-center justify-between text-sm">
            <span className="font-medium capitalize">{fmtName(name)}</span>
            <div className="flex items-center gap-3">
              {info.last_checked && <span className="text-xs text-muted-foreground">{new Date(info.last_checked).toLocaleTimeString()}</span>}
              <span className={cn('px-2 py-0.5 rounded-full text-xs font-medium border', tokenStatusBadgeClass(info.status))}>
                {fmtName(info.status)}
              </span>
            </div>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

// SECTION: main component
interface ProvidersPageProps { refreshKey?: number }
export function ProvidersPage({ refreshKey }: ProvidersPageProps) {
  const [providers, setProviders] = useState<ProvidersStatus | null>(null)
  const [providerMetrics, setProviderMetrics] = useState<Record<string, MetricsByProvider>>({})
  const [tokenHealth, setTokenHealth] = useState<TokenHealthMap>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [toggling, setToggling] = useState<string | null>(null)

  async function loadData() {
    try {
      setLoading(true)
      setError(null)
      const [data, metrics, tokens] = await Promise.all([
        api.providers.status(),
        api.metrics.byProvider(METRICS_WINDOW).catch(() => [] as MetricsByProvider[]),
        api.providers.tokensStatus().catch(() => null),
      ])
      setProviders(data)
      setProviderMetrics(buildMetricsMap(metrics))
      setTokenHealth(tokens as TokenHealthMap)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load provider data')
    } finally {
      setLoading(false)
    }
  }

  async function handleToggle(name: string, currentlyEnabled: boolean) {
    try {
      setToggling(name)
      if (currentlyEnabled) {
        await api.providers.disable(name)
        toast.success(`${name} disabled`)
      } else {
        await api.providers.enable(name)
        toast.success(`${name} enabled`)
      }
      await loadData()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to toggle provider')
    } finally {
      setToggling(null)
    }
  }

  async function handleResetQuota(name: string) {
    try {
      setToggling(name)
      await api.providers.resetQuota(name)
      toast.success(`${name} quota reset`)
      await loadData()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to reset quota')
    } finally {
      setToggling(null)
    }
  }

  useEffect(() => { loadData() }, [refreshKey])

  if (error) {
    return (
      <div className="p-8">
        <Alert variant="destructive"><WarningCircle className="h-4 w-4" /><AlertDescription>{error}</AlertDescription></Alert>
      </div>
    )
  }

  return (
    <div className="p-8 space-y-6">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Providers</h1>
        <p className="text-muted-foreground mt-1">Provider status and health monitoring</p>
      </div>
      <div className="grid gap-4 grid-cols-1 md:grid-cols-2 lg:grid-cols-3">
        {loading ? (
          Array.from({ length: 6 }).map((_, i) => (
            <Card key={i}>
              <CardHeader><Skeleton className="h-5 w-32" /></CardHeader>
              <CardContent className="space-y-2">
                <Skeleton className="h-4 w-full" />
                <Skeleton className="h-4 w-3/4" />
              </CardContent>
            </Card>
          ))
        ) : providers && providers.length > 0 ? (
          providers.map((provider) => (
            <ProviderCard
              key={provider.name}
              provider={provider}
              metrics={providerMetrics[provider.name]}
              toggling={toggling}
              onToggle={handleToggle}
              onResetQuota={handleResetQuota}
            />
          ))
        ) : (
          <Card className="col-span-full"><CardContent className="py-12 text-center"><p className="text-muted-foreground">No providers configured</p></CardContent></Card>
        )}
      </div>
      <TokenHealthSection tokenHealth={tokenHealth} />
    </div>
  )
}
