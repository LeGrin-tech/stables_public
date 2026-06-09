import { useState, useEffect } from 'react'
import { api } from '@/lib/api'
import type {
  LatencyPercentileRow,
  LatencySparklineBucket,
  ErrorTaxonomyRow,
  FallbackCascadeRow,
  CostPerTokenCell,
  BedrockModelRow,
} from '@/lib/types'

export interface AnalyticsData {
  latency: {
    percentiles: LatencyPercentileRow[]
    sparkline: LatencySparklineBucket[]
  } | null
  errorTaxonomy: ErrorTaxonomyRow[] | null
  fallbackCascade: FallbackCascadeRow[] | null
  costPerToken: CostPerTokenCell[] | null
  bedrockModels: BedrockModelRow[] | null
  loading: boolean
  error: string | null
}

export function useAnalyticsData(refreshKey?: number): AnalyticsData {
  const [latency, setLatency] = useState<AnalyticsData['latency']>(null)
  const [errorTaxonomy, setErrorTaxonomy] = useState<ErrorTaxonomyRow[] | null>(null)
  const [fallbackCascade, setFallbackCascade] = useState<FallbackCascadeRow[] | null>(null)
  const [costPerToken, setCostPerToken] = useState<CostPerTokenCell[] | null>(null)
  const [bedrockModels, setBedrockModels] = useState<BedrockModelRow[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        const [lat, errTax, fb, cpt, bedrock] = await Promise.all([
          api.analytics.latencyPercentiles('24h'),
          api.analytics.errorTaxonomy('24h'),
          api.analytics.fallbackCascade('24h'),
          api.analytics.costPerToken('24h'),
          api.analytics.bedrockMetrics('24h'),
        ])
        setLatency(lat)
        setErrorTaxonomy(errTax.buckets)
        setFallbackCascade(fb.depths)
        setCostPerToken(cpt.cells)
        setBedrockModels(bedrock.models)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load analytics data')
      } finally {
        setLoading(false)
      }
    }
    loadData()
  }, [refreshKey])

  return { latency, errorTaxonomy, fallbackCascade, costPerToken, bedrockModels, loading, error }
}
