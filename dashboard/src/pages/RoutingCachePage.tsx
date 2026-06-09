import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Skeleton } from '@/components/ui/skeleton'
import { WarningCircle } from '@phosphor-icons/react'

import { useRoutingCacheData } from '@/components/routing-cache/useRoutingCacheData'
import { RouterModesCard } from '@/components/routing-cache/RouterModesCard'
import { RoutingCacheStats } from '@/components/routing-cache/RoutingCacheStats'
import { FallbackChainsTab } from '@/components/routing-cache/FallbackChainsTab'
import { FallbackRoutesTab } from '@/components/routing-cache/FallbackRoutesTab'
import { CachePerformanceTab } from '@/components/routing-cache/CachePerformanceTab'

interface RoutingCachePageProps {
  refreshKey?: number
}

export function RoutingCachePage({ refreshKey }: RoutingCachePageProps) {
  const { overview, cache, profiles, health, loading, error } = useRoutingCacheData(refreshKey)

  // Error state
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

  // Loading skeleton
  if (loading || !overview || !cache) {
    return (
      <div className="p-8 space-y-6">
        <div>
          <Skeleton className="h-8 w-64 mb-2" />
          <Skeleton className="h-4 w-96" />
        </div>
        <div className="grid gap-6 md:grid-cols-2 lg:grid-cols-4">
          {[1, 2, 3, 4].map((i) => (
            <Skeleton key={i} className="h-32" />
          ))}
        </div>
        <Skeleton className="h-96" />
      </div>
    )
  }

  return (
    <div className="p-8 space-y-6">
      {/* Page header */}
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Routing & Cache Analytics</h1>
        <p className="text-muted-foreground mt-1">
          Fallback routing patterns and cache performance insights
        </p>
      </div>

      {/* Router modes education */}
      <RouterModesCard overview={overview} />

      {/* Summary stats */}
      <RoutingCacheStats overview={overview} cache={cache} />

      {/* Tabbed content */}
      <Tabs defaultValue="chains" className="space-y-4">
        <TabsList>
          <TabsTrigger value="chains">Fallback Chains</TabsTrigger>
          <TabsTrigger value="fallbacks">Fallback Routes</TabsTrigger>
          <TabsTrigger value="cache">Cache Performance</TabsTrigger>
        </TabsList>

        <TabsContent value="chains" className="space-y-4">
          <FallbackChainsTab profiles={profiles} health={health} />
        </TabsContent>

        <TabsContent value="fallbacks" className="space-y-4">
          <FallbackRoutesTab overview={overview} />
        </TabsContent>

        <TabsContent value="cache" className="space-y-4">
          <CachePerformanceTab cache={cache} />
        </TabsContent>
      </Tabs>
    </div>
  )
}
