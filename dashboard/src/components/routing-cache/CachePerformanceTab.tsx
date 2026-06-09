import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { CheckCircle, WarningCircle, Database, ChartBar } from '@phosphor-icons/react'
import type { CacheMetrics } from '@/lib/types'
import { deriveCacheStats } from './helpers'

interface CachePerformanceTabProps {
  cache: CacheMetrics
}

// SECTION: cache performance detail card
function CachePerformanceCard({ cache }: { cache: CacheMetrics }) {
  const { hits, misses, total, hitRate } = deriveCacheStats(cache)

  return (
    <CardContent>
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Hit Count</span>
          <span className="text-sm font-medium">{hits.toLocaleString()}</span>
        </div>
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Miss Count</span>
          <span className="text-sm font-medium">{misses.toLocaleString()}</span>
        </div>
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Total Requests</span>
          <span className="text-sm font-medium">{total.toLocaleString()}</span>
        </div>
        <div className="h-px bg-border" />
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Hit Rate</span>
          <span className="text-lg font-bold">{hitRate.toFixed(2)}%</span>
        </div>
        <Progress value={hitRate} className="h-2" />
      </div>
    </CardContent>
  )
}

// SECTION: cache storage card
function CacheStorageCard({ cache }: { cache: CacheMetrics }) {
  const { sets, hitRate } = deriveCacheStats(cache)
  const cacheUtilization = 0 // API does not expose size metrics yet

  return (
    <CardContent>
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Cache Writes (sets)</span>
          <span className="text-sm font-medium">{sets.toLocaleString()}</span>
        </div>
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Max Capacity</span>
          <span className="text-sm font-medium text-muted-foreground">—</span>
        </div>
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Available Space</span>
          <span className="text-sm font-medium text-muted-foreground">—</span>
        </div>
        <div className="h-px bg-border" />
        <div className="flex items-center justify-between">
          <span className="text-sm text-muted-foreground">Utilization</span>
          <span className="text-lg font-bold">{cacheUtilization.toFixed(1)}%</span>
        </div>
        <Progress value={cacheUtilization} className="h-2" />
      </div>
    </CardContent>
  )
}

// SECTION: cache insights card
function CacheInsightsCard({ cache }: { cache: CacheMetrics }) {
  const { hits, total, hitRate } = deriveCacheStats(cache)
  const cacheUtilization = 0

  return (
    <CardContent className="space-y-4">
      <div className="grid gap-4 md:grid-cols-3">
        {/* Hit rate status */}
        <div className="flex items-start gap-3">
          <div
            className={`p-2 rounded-lg ${
              hitRate > 50
                ? 'bg-success/10'
                : hitRate > 20
                  ? 'bg-warning/10'
                  : 'bg-destructive/10'
            }`}
          >
            {hitRate > 50 ? (
              <CheckCircle className="h-5 w-5 text-success" />
            ) : hitRate > 20 ? (
              <WarningCircle className="h-5 w-5 text-warning" />
            ) : (
              <CheckCircle className="h-5 w-5 text-destructive" />
            )}
          </div>
          <div className="flex-1">
            <p className="text-sm font-medium">Hit Rate Status</p>
            <p className="text-xs text-muted-foreground mt-1">
              {hitRate > 50
                ? 'Excellent'
                : hitRate > 20
                  ? 'Moderate'
                  : 'Low'}{' '}
              cache effectiveness
            </p>
          </div>
        </div>

        {/* Storage status */}
        <div className="flex items-start gap-3">
          <div
            className={`p-2 rounded-lg ${
              cacheUtilization > 80 ? 'bg-warning/10' : 'bg-accent/10'
            }`}
          >
            <Database className="h-5 w-5 text-accent" />
          </div>
          <div className="flex-1">
            <p className="text-sm font-medium">Storage Status</p>
            <p className="text-xs text-muted-foreground mt-1">
              {cacheUtilization > 80 ? 'Near capacity' : 'Healthy capacity'}
            </p>
          </div>
        </div>

        {/* Cache value */}
        <div className="flex items-start gap-3">
          <div className="p-2 rounded-lg bg-primary/10">
            <ChartBar className="h-5 w-5 text-primary" />
          </div>
          <div className="flex-1">
            <p className="text-sm font-medium">Cache Value</p>
            <p className="text-xs text-muted-foreground mt-1">
              {hits > 0 ? `Saved ${hits} requests` : 'No requests saved yet'}
            </p>
          </div>
        </div>
      </div>

      {/* Alerts */}
      <div className="space-y-3 mt-6">
        {total === 0 && (
          <Alert>
            <Database className="h-4 w-4" />
            <AlertDescription className="text-xs">
              No cacheable requests processed yet — cache is available but unused
            </AlertDescription>
          </Alert>
        )}

        {hitRate < 20 && total > 0 && (
          <Alert>
            <WarningCircle className="h-4 w-4" />
            <AlertDescription className="text-xs">
              Low cache hit rate — consider reviewing cache configuration or TTL settings
            </AlertDescription>
          </Alert>
        )}

        {cacheUtilization > 80 && (
          <Alert>
            <WarningCircle className="h-4 w-4" />
            <AlertDescription className="text-xs">
              Cache approaching capacity — consider increasing max_size or reviewing eviction policy
            </AlertDescription>
          </Alert>
        )}

        {hitRate > 50 && total > 100 && (
          <Alert>
            <CheckCircle className="h-4 w-4" />
            <AlertDescription className="text-xs">
              Cache performing well — significantly reducing provider load and improving response times
            </AlertDescription>
          </Alert>
        )}
      </div>
    </CardContent>
  )
}

export function CachePerformanceTab({ cache }: CachePerformanceTabProps) {
  return (
    <>
      {/* Performance + Storage grid */}
      <div className="grid gap-6 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Cache Performance</CardTitle>
            <CardDescription>Detailed cache statistics and metrics</CardDescription>
          </CardHeader>
          <CachePerformanceCard cache={cache} />
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Cache Storage</CardTitle>
            <CardDescription>Memory and capacity utilization</CardDescription>
          </CardHeader>
          <CacheStorageCard cache={cache} />
        </Card>
      </div>

      {/* Insights card */}
      <Card>
        <CardHeader>
          <CardTitle>Cache Insights</CardTitle>
          <CardDescription>Performance analysis and optimization suggestions</CardDescription>
        </CardHeader>
        <CacheInsightsCard cache={cache} />
      </Card>
    </>
  )
}
