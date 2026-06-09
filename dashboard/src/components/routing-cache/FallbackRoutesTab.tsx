import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Progress } from '@/components/ui/progress'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  CheckCircle,
  XCircle,
  ArrowsClockwise,
  Path,
  ChartBar,
  WarningCircle,
} from '@phosphor-icons/react'
import type { MetricsOverview } from '@/lib/types'

interface FallbackRoutesTabProps {
  overview: MetricsOverview
}

// SECTION: top routes table
function TopRoutesTable({ overview }: { overview: MetricsOverview }) {
  if (overview.top_fallback_routes.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center py-12 text-center">
        <CheckCircle className="h-12 w-12 text-success mb-4" />
        <p className="text-sm font-medium">No Fallbacks Triggered</p>
        <p className="text-xs text-muted-foreground mt-1">
          All requests were successfully served by the primary provider
        </p>
      </div>
    )
  }

  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Fallback Route</TableHead>
          <TableHead>Primary Provider</TableHead>
          <TableHead>Fallback Provider</TableHead>
          <TableHead className="text-right">Count</TableHead>
          <TableHead className="text-right">% of Total</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {overview.top_fallback_routes.map((route, idx) => {
          const [primary, fallback] = route.route.split(' -> ')
          const percentage =
            overview.fallback_count > 0
              ? (route.count / overview.fallback_count) * 100
              : 0

          return (
            <TableRow key={idx}>
              <TableCell className="font-mono text-sm">{route.route}</TableCell>
              <TableCell>
                <Badge variant="outline">{primary}</Badge>
              </TableCell>
              <TableCell>
                <Badge variant="secondary">{fallback}</Badge>
              </TableCell>
              <TableCell className="text-right font-medium">
                {route.count.toLocaleString()}
              </TableCell>
              <TableCell className="text-right">
                <div className="flex items-center justify-end gap-2">
                  <span className="text-sm">{percentage.toFixed(1)}%</span>
                  <div className="w-16">
                    <Progress value={percentage} />
                  </div>
                </div>
              </TableCell>
            </TableRow>
          )
        })}
      </TableBody>
    </Table>
  )
}

// SECTION: insights card
function FallbackInsightsCard({ overview }: { overview: MetricsOverview }) {
  return (
    <CardContent className="space-y-4">
      {/* Fallback rate health */}
      <div className="flex items-start gap-3">
        <div
          className={`p-2 rounded-lg ${
            overview.fallback_rate > 0.1 ? 'bg-destructive/10' : 'bg-success/10'
          }`}
        >
          {overview.fallback_rate > 0.1 ? (
            <XCircle className="h-5 w-5 text-destructive" />
          ) : (
            <CheckCircle className="h-5 w-5 text-success" />
          )}
        </div>
        <div className="flex-1">
          <p className="text-sm font-medium">
            {overview.fallback_rate > 0.1 ? 'High Fallback Rate' : 'Healthy Fallback Rate'}
          </p>
          <p className="text-xs text-muted-foreground mt-1">
            {overview.fallback_rate > 0.1
              ? 'Primary providers may be experiencing issues'
              : 'Primary providers are performing well'}
          </p>
        </div>
      </div>

      {/* Fallback distribution */}
      <div className="flex items-start gap-3">
        <div className="p-2 rounded-lg bg-accent/10">
          <ChartBar className="h-5 w-5 text-accent" />
        </div>
        <div className="flex-1">
          <p className="text-sm font-medium">Fallback Distribution</p>
          <p className="text-xs text-muted-foreground mt-1">
            {overview.top_fallback_routes.length > 0
              ? `${overview.top_fallback_routes.length} unique fallback routes active`
              : 'No fallback routes used'}
          </p>
        </div>
      </div>

      {/* Recovery rate */}
      <div className="flex items-start gap-3">
        <div className="p-2 rounded-lg bg-primary/10">
          <Path className="h-5 w-5 text-primary" />
        </div>
        <div className="flex-1">
          <p className="text-sm font-medium">Recovery Rate</p>
          <p className="text-xs text-muted-foreground mt-1">
            {overview.fallback_count > 0
              ? `${((overview.fallback_count /
                      (overview.fallback_count + overview.error_count)) *
                  100
                ).toFixed(1)}% of failures recovered`
              : 'No failures to recover'}
          </p>
        </div>
      </div>
    </CardContent>
  )
}

// SECTION: recommendations card
function RecommendationsCard({ overview }: { overview: MetricsOverview }) {
  return (
    <CardContent className="space-y-3">
      {overview.fallback_rate > 0.1 && (
        <Alert>
          <WarningCircle className="h-4 w-4" />
          <AlertDescription className="text-xs">
            Consider investigating primary provider health — fallback rate exceeds 10%
          </AlertDescription>
        </Alert>
      )}

      {overview.top_fallback_routes.length > 0 && (
        <Alert>
          <ArrowsClockwise className="h-4 w-4" />
          <AlertDescription className="text-xs">
            Review fallback chain configuration for top routes to optimize cost and latency
          </AlertDescription>
        </Alert>
      )}

      {overview.fallback_count === 0 && (
        <Alert>
          <CheckCircle className="h-4 w-4" />
          <AlertDescription className="text-xs">
            All systems operating normally — no fallbacks needed in the last 24 hours
          </AlertDescription>
        </Alert>
      )}
    </CardContent>
  )
}

export function FallbackRoutesTab({ overview }: FallbackRoutesTabProps) {
  return (
    <>
      {/* Top routes table */}
      <Card>
        <CardHeader>
          <CardTitle>Top Fallback Routes</CardTitle>
          <CardDescription>
            Most frequently used fallback provider chains in the last 24 hours
          </CardDescription>
        </CardHeader>
        <CardContent>
          <TopRoutesTable overview={overview} />
        </CardContent>
      </Card>

      {/* Insights + Recommendations grid */}
      <div className="grid gap-6 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Fallback Insights</CardTitle>
            <CardDescription>Analysis of fallback patterns</CardDescription>
          </CardHeader>
          <FallbackInsightsCard overview={overview} />
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Recommendations</CardTitle>
            <CardDescription>Suggested actions based on current patterns</CardDescription>
          </CardHeader>
          <RecommendationsCard overview={overview} />
        </Card>
      </div>
    </>
  )
}
