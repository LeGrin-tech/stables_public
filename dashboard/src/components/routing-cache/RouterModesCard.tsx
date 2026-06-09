import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { ArrowRight, Robot, Sparkle } from '@phosphor-icons/react'
import type { MetricsOverview } from '@/lib/types'

interface RouterMode {
  id: string
  Icon: React.ComponentType<{ className?: string }>
  title: string
  description: string
}

const ROUTER_MODES: RouterMode[] = [
  {
    id: 'direct',
    Icon: ArrowRight,
    title: 'direct',
    description: 'Direct: send the requested provider/model without strategy routing.',
  },
  {
    id: 'router/auto',
    Icon: Robot,
    title: 'router/auto',
    description: "Automatic: uses your client's configured fallback chain.",
  },
  {
    id: 'router/smart',
    Icon: Sparkle,
    title: 'router/smart',
    description: 'Smart: AI-scored routing with strategy envelope (advisory, cheap-first)',
  },
]

interface RouterModesCardProps {
  overview: MetricsOverview | null
}

export function RouterModesCard({ overview }: RouterModesCardProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Router Modes</CardTitle>
        <CardDescription>
          Set <code className="font-mono text-xs bg-muted px-1 py-0.5 rounded">model</code> to one of these values to control routing behaviour per request
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {ROUTER_MODES.map((mode) => {
            const Icon = mode.Icon
            const routeCount = overview?.top_fallback_routes.find((r) =>
              r.route.startsWith(mode.id),
            )?.count
            return (
              <div
                key={mode.id}
                className="flex flex-col gap-2 p-3 rounded-lg border bg-muted/30"
              >
                <div className="flex items-center gap-2">
                  <Icon className="h-4 w-4 text-muted-foreground flex-shrink-0" />
                  <code className="text-xs font-mono font-semibold truncate">{mode.title}</code>
                  {routeCount !== undefined && (
                    <Badge
                      variant="secondary"
                      className="ml-auto text-xs flex-shrink-0"
                    >
                      {routeCount}
                    </Badge>
                  )}
                </div>
                <p className="text-xs text-muted-foreground leading-relaxed">{mode.description}</p>
              </div>
            )
          })}
        </div>
      </CardContent>
    </Card>
  )
}
