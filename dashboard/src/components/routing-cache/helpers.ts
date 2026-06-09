// Pure helpers for RoutingCachePage — no React imports, no side effects
import type { MetricsHealth, CircuitState } from '@/lib/types'

/**
 * Extracted from duplicated inline closures inside profile .map().
 * Previously defined 4x within the same render callback.
 */
export function getProviderHealthData(
  providerName: string,
  health: MetricsHealth | null,
): { health: unknown; circuit: CircuitState | null } {
  return {
    health: health?.providers?.[providerName] || null,
    circuit: health?.circuits?.[providerName] || null,
  }
}

/** Derived cache statistics — keeps computation out of component bodies */
export function deriveCacheStats(cache: { hits?: number; misses?: number; sets?: number; ttl?: string }) {
  const hits = cache.hits ?? 0
  const misses = cache.misses ?? 0
  const sets = cache.sets ?? 0
  const ttl = cache.ttl ?? '—'
  const total = hits + misses
  const hitRate = total > 0 ? (hits / total) * 100 : 0
  return { hits, misses, sets, ttl, total, hitRate }
}

/** Check if any circuit in a fallback chain is open */
export function hasOpenCircuit(
  chain: Array<{ provider: string }>,
  health: MetricsHealth | null,
): boolean {
  return chain.some(({ provider }) => health?.circuits?.[provider]?.state === 'OPEN')
}
