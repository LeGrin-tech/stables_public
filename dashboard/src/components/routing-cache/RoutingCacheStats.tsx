import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import {
  ArrowsClockwise,
  Database,
  ChartBar,
  Path,
} from '@phosphor-icons/react'
import type { MetricsOverview, CacheMetrics } from '@/lib/types'
import { deriveCacheStats } from './helpers'

interface RoutingCacheStatsProps {
  overview: MetricsOverview
  cache: CacheMetrics
}

export function RoutingCacheStats({ overview, cache }: RoutingCacheStatsProps) {
  const { hits, misses, sets, ttl, total, hitRate } = deriveCacheStats(cache)
  const cacheUtilization = 0 // API does not expose size metrics yet

  return (
    <div className="grid gap-6 md:grid-cols-2 lg:grid-cols-4">
      {/* Fallback Rate */}
      <Card>
        <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
          <CardTitle className="text-sm font-medium">Fallback Rate</CardTitle>
          <ArrowsClockwise className="h-4 w-4 text-muted-foreground" />
        </CardHeader>
        <CardContent>
          <div className="text-2xl font-bold">{(overview.fallback_rate * 100).toFixed(1)}%</div>
          <p className="text-xs text-muted-foreground mt-1">
            {overview.fallback_count.toLocaleString()} of{' '}
            {overview.request_count.toLocaleString()} requests
          </p>
          <Progress value={overview.fallback_rate * 100} className="mt-3" />
        </CardContent>
      </Card>

      {/* Cache Hit Rate */}
      <Card>
        <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
          <CardTitle className="text-sm font-medium">Cache Hit Rate</CardTitle>
          <Database className="h-4 w-4 text-muted-foreground" />
        </CardHeader>
        <CardContent>
          <div className="text-2xl font-bold">{hitRate.toFixed(1)}%</div>
          <p className="text-xs text-muted-foreground mt-1">
            {hits.toLocaleString()} hits / {total.toLocaleString()} requests
          </p>
          <Progress value={hitRate} className="mt-3" />
        </CardContent>
      </Card>

      {/* Cache Utilization */}
      <Card>
        <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
          <CardTitle className="text-sm font-medium">Cache Utilization</CardTitle>
          <ChartBar className="h-4 w-4 text-muted-foreground" />
        </CardHeader>
        <CardContent>
          <div className="text-2xl font-bold">{cacheUtilization.toFixed(0)}%</div>
          <p className="text-xs text-muted-foreground mt-1">
            {sets.toLocaleString()} sets / TTL {ttl}
          </p>
          <Progress value={cacheUtilization} className="mt-3" />
        </CardContent>
      </Card>

      {/* Fallback Success */}
      <Card>
        <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
          <CardTitle className="text-sm font-medium">Fallback Success</CardTitle>
          <Path className="h-4 w-4 text-muted-foreground" />
        </CardHeader>
        <CardContent>
          <div className="text-2xl font-bold">
            {overview.fallback_count > 0
              ? ((1 - overview.error_count / overview.request_count) * 100).toFixed(1)
              : '0.0'}
            %
          </div>
          <p className="text-xs text-muted-foreground mt-1">
            Requests recovered via fallback
          </p>
        </CardContent>
      </Card>
    </div>
  )
}
