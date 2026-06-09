// Shared constants and pure helpers for RoutingCachePage
import type { MetricsHealth, CircuitState } from '@/lib/types'

export interface RouterMode {
  id: string
  icon: React.ComponentType<{ className?: string }>
  title: string
  description: string
}

export const ROUTER_MODES: RouterMode[] = [
  {
    id: 'direct',
    icon: ArrowRightIcon,
    title: 'direct',
    description: 'Direct: send the requested provider/model without strategy routing.',
  },
  {
    id: 'router/auto',
    icon: RobotIcon,
    title: 'router/auto',
    description: "Automatic: uses your client's configured fallback chain.",
  },
  {
    id: 'router/smart',
    icon: SparkleIcon,
    title: 'router/smart',
    description: 'Smart: AI-scored routing with strategy envelope (advisory, cheap-first)',
  },
]

// Pure helper — extracted from duplicated inline closures inside profile .map()
export function getProviderHealthData(
  providerName: string,
  health: MetricsHealth | null,
): { health: unknown; circuit: CircuitState | null } {
  return {
    health: health?.providers?.[providerName] || null,
    circuit: health?.circuits?.[providerName] || null,
  }
}

// Derived cache stats — keeps computation out of component bodies
export function deriveCacheStats(cache: { hits?: number; misses?: number; sets?: number; ttl?: string }) {
  const hits = cache.hits ?? 0
  const misses = cache.misses ?? 0
  const sets = cache.sets ?? 0
  const ttl = cache.ttl ?? '—'
  const total = hits + misses
  const hitRate = total > 0 ? (hits / total) * 100 : 0
  return { hits, misses, sets, ttl, total, hitRate }
}

// Placeholder imports for icon components (actual icons resolved at usage site)
function ArrowRightIcon(props: React.SVGProps<SVGSVGElement> & { className?: string }) {
  return null
}
function RobotIcon(props: React.SVGProps<SVGSVGElement> & { className?: string }) {
  return null
}
function SparkleIcon(props: React.SVGProps<SVGSVGElement> & { className?: string }) {
  return null
}
