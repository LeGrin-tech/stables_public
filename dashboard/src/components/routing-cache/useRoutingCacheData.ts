import { useState, useEffect } from 'react'
import { api } from '@/lib/api'
import type { MetricsOverview, CacheMetrics, Profile, MetricsHealth } from '@/lib/types'

export interface RoutingCacheData {
  overview: MetricsOverview | null
  cache: CacheMetrics | null
  profiles: Profile[]
  health: MetricsHealth | null
  loading: boolean
  error: string | null
}

export function useRoutingCacheData(refreshKey?: number): RoutingCacheData {
  const [overview, setOverview] = useState<MetricsOverview | null>(null)
  const [cache, setCache] = useState<CacheMetrics | null>(null)
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [health, setHealth] = useState<MetricsHealth | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        const [overviewData, cacheData, profilesData, healthData] = await Promise.all([
          api.metrics.overview('24h'),
          api.metrics.cache(),
          api.profiles.list(),
          api.metrics.health(),
        ])
        setOverview(overviewData)
        setCache(cacheData)
        setProfiles(profilesData)
        setHealth(healthData)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load routing and cache data')
      } finally {
        setLoading(false)
      }
    }
    loadData()
  }, [refreshKey])

  return { overview, cache, profiles, health, loading, error }
}
