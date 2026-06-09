import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'
import {
  ArrowRight,
  CheckCircle,
  XCircle,
  Path,
  Warning,
  Lightning,
  ChartBar,
} from '@phosphor-icons/react'
import { cn } from '@/lib/utils'
import type { Profile, MetricsHealth } from '@/lib/types'
import { getProviderHealthData, hasOpenCircuit } from './helpers'

interface FallbackChainsTabProps {
  profiles: Profile[]
  health: MetricsHealth | null
}

// SECTION: profile card — was inline inside profiles.map()
function ProfileFallbackCard({
  profile,
  health,
}: {
  profile: Profile
  health: MetricsHealth | null
}) {
  const fallbackCount = profile.fallback_chain.length

  return (
    <Card key={profile.id} className="border-2">
      <CardHeader>
        <div className="flex items-start justify-between">
          <div>
            <CardTitle className="text-lg">{profile.name}</CardTitle>
            <CardDescription className="mt-1">
              {profile.preferred_provider || 'No preferred provider'}
            </CardDescription>
          </div>
          <Badge variant="outline" className="font-mono">
            {fallbackCount} {fallbackCount === 1 ? 'provider' : 'providers'}
          </Badge>
        </div>
      </CardHeader>
      <CardContent>
        {/* Default model + budget */}
        <div className="space-y-4">
          <div className="flex items-center gap-2 mb-4">
            <span className="text-xs font-medium text-muted-foreground">Default Model:</span>
            <Badge variant="secondary" className="font-mono text-xs">
              {profile.default_model}
            </Badge>
            {profile.cost_limit_monthly_usd > 0 && (
              <>
                <Separator orientation="vertical" className="h-4" />
                <span className="text-xs font-medium text-muted-foreground">Budget:</span>
                <Badge variant="outline" className="font-mono text-xs">
                  ${profile.cost_limit_monthly_usd.toLocaleString()}/mo
                </Badge>
              </>
            )}
          </div>

          {/* Chain items */}
          <div className="space-y-3">
            {profile.fallback_chain.map((chainItem, idx) => {
              const { health: providerHealth, circuit } = getProviderHealthData(
                chainItem.provider,
                health,
              )
              const isPrimary = idx === 0
              const hasCircuitOpen = circuit?.state === 'OPEN'

              return (
                <div key={idx}>
                  <div className="flex items-center gap-3">
                    {/* Step number */}
                    <div className="flex-shrink-0 w-8 h-8 rounded-full bg-muted flex items-center justify-center">
                      <span className="text-xs font-bold text-muted-foreground">{idx + 1}</span>
                    </div>

                    {/* Chain item card */}
                    <div className="flex-1">
                      <Card
                        className={cn(
                          'transition-all',
                          isPrimary && 'border-primary/50 bg-primary/5',
                          hasCircuitOpen && 'border-destructive/50 bg-destructive/5',
                        )}
                      >
                        <CardContent className="p-4">
                          <div className="grid gap-4 md:grid-cols-2">
                            {/* Provider + models + circuit */}
                            <div>
                              <div className="flex items-center gap-2 mb-2">
                                <h4 className="font-semibold capitalize">
                                  {chainItem.provider.replace(/_/g, ' ')}
                                </h4>
                                {isPrimary && (
                                  <Badge variant="default" className="text-xs">
                                    <Lightning className="h-3 w-3 mr-1" />
                                    Primary
                                  </Badge>
                                )}
                                {!isPrimary && (
                                  <Badge variant="secondary" className="text-xs">
                                    Fallback {idx}
                                  </Badge>
                                )}
                              </div>

                              <div className="flex flex-wrap gap-1 mb-3">
                                {chainItem.models.map((model, modelIdx) => (
                                  <Badge
                                    key={modelIdx}
                                    variant="outline"
                                    className="text-xs font-mono"
                                  >
                                    {model}
                                  </Badge>
                                ))}
                              </div>

                              {circuit && (
                                <div className="flex items-center gap-2 text-xs">
                                  <span className="text-muted-foreground">Circuit:</span>
                                  <Badge
                                    variant={
                                      circuit.state === 'CLOSED'
                                        ? 'default'
                                        : circuit.state === 'OPEN'
                                          ? 'destructive'
                                          : 'secondary'
                                    }
                                    className="text-xs"
                                  >
                                    {circuit.state}
                                  </Badge>
                                  {circuit.state === 'OPEN' && (
                                    <span className="text-destructive flex items-center gap-1">
                                      <Warning className="h-3 w-3" />
                                      {circuit.failures} failures
                                    </span>
                                  )}
                                </div>
                              )}
                            </div>

                            {/* Provider health data */}
                            <div className="space-y-2">
                              {providerHealth ? (
                                <div className="text-xs text-muted-foreground">
                                  Provider health data available via Observability page
                                </div>
                              ) : (
                                <div className="flex flex-col items-center justify-center py-4 text-center">
                                  <Warning className="h-8 w-8 text-muted-foreground mb-2" />
                                  <p className="text-xs text-muted-foreground">
                                    No health data available
                                  </p>
                                </div>
                              )}
                            </div>
                          </div>
                        </CardContent>
                      </Card>
                    </div>
                  </div>

                  {/* Fallback arrow between chain items */}
                  {idx < profile.fallback_chain.length - 1 && (
                    <div className="flex items-center justify-center py-2">
                      <div className="flex flex-col items-center gap-1">
                        <ArrowRight className="h-5 w-5 text-muted-foreground rotate-90" />
                        <span className="text-xs text-muted-foreground font-medium">Fallback</span>
                      </div>
                    </div>
                  )}
                </div>
              )
            })}
          </div>

          <Separator className="my-4" />

          {/* Chain health summary */}
          <div className="grid gap-3 md:grid-cols-3">
            <div className="flex items-start gap-2">
              <div className="p-2 rounded-lg bg-muted/50">
                <CheckCircle className="h-4 w-4 text-muted-foreground" />
              </div>
              <div>
                <p className="text-xs font-medium">Chain Health</p>
                <p className="text-xs text-muted-foreground mt-0.5">
                  {fallbackCount} providers configured
                </p>
              </div>
            </div>

            <div className="flex items-start gap-2">
              <div
                className={cn(
                  'p-2 rounded-lg',
                  hasOpenCircuit(profile.fallback_chain, health)
                    ? 'bg-destructive/10'
                    : 'bg-success/10',
                )}
              >
                {hasOpenCircuit(profile.fallback_chain, health) ? (
                  <XCircle className="h-4 w-4 text-destructive" />
                ) : (
                  <CheckCircle className="h-4 w-4 text-success" />
                )}
              </div>
              <div>
                <p className="text-xs font-medium">Circuit Status</p>
                <p className="text-xs text-muted-foreground mt-0.5">
                  {hasOpenCircuit(profile.fallback_chain, health)
                    ? 'Circuit breakers open'
                    : 'All circuits closed'}
                </p>
              </div>
            </div>

            <div className="flex items-start gap-2">
              <div className="p-2 rounded-lg bg-primary/10">
                <ChartBar className="h-4 w-4 text-primary" />
              </div>
              <div>
                <p className="text-xs font-medium">Redundancy</p>
                <p className="text-xs text-muted-foreground mt-0.5">
                  {fallbackCount - 1} fallback {fallbackCount - 1 === 1 ? 'level' : 'levels'}
                </p>
              </div>
            </div>
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

// SECTION: empty state
function EmptyProfilesState() {
  return (
    <div className="flex flex-col items-center justify-center py-12 text-center">
      <Path className="h-12 w-12 text-muted-foreground mb-4" />
      <p className="text-sm font-medium">No Profiles Configured</p>
      <p className="text-xs text-muted-foreground mt-1">
        Configure client profiles to see fallback chain visualizations
      </p>
    </div>
  )
}

export function FallbackChainsTab({ profiles, health }: FallbackChainsTabProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Provider Fallback Chain Visualizations</CardTitle>
        <CardDescription>
          Detailed view of each client&apos;s fallback chains with provider health and success rates
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-6">
        {profiles.length === 0 ? (
          <EmptyProfilesState />
        ) : (
          profiles.map((profile) => (
            <ProfileFallbackCard key={profile.id} profile={profile} health={health} />
          ))
        )}
      </CardContent>
    </Card>
  )
}
