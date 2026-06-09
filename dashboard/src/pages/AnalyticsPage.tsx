import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { ChartContainer, ChartTooltip, ChartTooltipContent, ChartLegend, ChartLegendContent } from '@/components/ui/chart'
import { useAnalyticsData } from '@/hooks/useAnalyticsData'
import { WarningCircle } from '@phosphor-icons/react'
import {
  BarChart, Bar, XAxis, YAxis, CartesianGrid, Tooltip, Legend, ResponsiveContainer,
  LineChart, Line, Cell,
} from 'recharts'
import { cn } from '@/lib/utils'
import type { BedrockModelRow } from '@/lib/types'

interface AnalyticsPageProps { refreshKey?: number }

// SECTION: Panel 1 — Latency Percentile Strip

function LatencyPercentilePanel({
  percentiles,
  sparkline,
}: {
  percentiles: NonNullable<NonNullable<ReturnType<typeof useAnalyticsData>['latency']>['percentiles']>
  sparkline: NonNullable<NonNullable<ReturnType<typeof useAnalyticsData>['latency']>['sparkline']>
}) {
  const chartConfig = {
    p50: { label: 'p50', color: 'hsl(var(--chart-1))' },
    p75: { label: 'p75', color: 'hsl(var(--chart-2))' },
    p95: { label: 'p95', color: 'hsl(var(--chart-3))' },
    p99: { label: 'p99', color: 'hsl(var(--chart-4))' },
  }

  const sparkConfig = {
    latency: { label: 'Avg latency (ms)', color: 'hsl(var(--primary))' },
  }

  return (
    <div className="grid gap-4 lg:grid-cols-3">
      {/* Percentile strip table */}
      <Card className="lg:col-span-2">
        <CardHeader>
          <CardTitle className="text-base">Latency Percentiles by Provider</CardTitle>
          <CardDescription>24h — 2xx only — p99 &gt;10s in red</CardDescription>
        </CardHeader>
        <CardContent>
          <div className="overflow-x-auto">
            <table className="w-full text-xs">
              <thead>
                <tr className="border-b border-border">
                  <th className="text-left py-2 pr-4 font-medium text-muted-foreground">Provider</th>
                  <th className="text-right py-2 px-2 font-medium text-muted-foreground">p50</th>
                  <th className="text-right py-2 px-2 font-medium text-muted-foreground">p75</th>
                  <th className="text-right py-2 px-2 font-medium text-muted-foreground">p95</th>
                  <th className="text-right py-2 pl-2 font-medium text-muted-foreground">p99</th>
                  <th className="text-right py-2 pl-4 font-medium text-muted-foreground">n</th>
                </tr>
              </thead>
              <tbody>
                {percentiles.map((row) => (
                  <tr key={row.provider} className="border-b border-border/50">
                    <td className="py-2 pr-4 font-mono font-medium">{row.provider}</td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums">{row.p50_ms.toFixed(0)}ms</td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums">{row.p75_ms.toFixed(0)}ms</td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums">{row.p95_ms.toFixed(0)}ms</td>
                    <td className={cn(
                      "text-right py-2 pl-2 font-mono tabular-nums font-semibold",
                      row.p99_ms > 10000 ? "text-destructive" : ""
                    )}>
                      {row.p99_ms.toFixed(0)}ms
                    </td>
                    <td className="text-right py-2 pl-4 font-mono tabular-nums text-muted-foreground">
                      {row.sample_count.toLocaleString()}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </CardContent>
      </Card>

      {/* Sparkline */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Last-Hour Latency</CardTitle>
          <CardDescription>5-min avg — 2xx only</CardDescription>
        </CardHeader>
        <CardContent>
          <ChartContainer config={sparkConfig} className="h-48 w-full">
            <LineChart data={sparkline}>
              <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" />
              <XAxis
                dataKey="bucket_time"
                tickFormatter={(v: string) => {
                  const d = new Date(v)
                  return `${d.getHours().toString().padStart(2, '0')}:${d.getMinutes().toString().padStart(2, '0')}`
                }}
                stroke="var(--muted-foreground)"
                fontSize={10}
                tickLine={false}
                axisLine={false}
              />
              <YAxis stroke="var(--muted-foreground)" fontSize={10} tickLine={false} axisLine={false} width={40} />
              <ChartTooltip
                content={<ChartTooltipContent
                  formatter={(value: number) => [`${value.toFixed(0)}ms`, 'Avg latency']}
                  labelFormatter={(label: string) => new Date(label).toLocaleTimeString()}
                />}
              />
              <Line
                type="monotone"
                dataKey="avg_lat_ms"
                stroke="var(--primary)"
                strokeWidth={2}
                dot={false}
                name="Avg latency"
              />
            </LineChart>
          </ChartContainer>
        </CardContent>
      </Card>
    </div>
  )
}

// SECTION: Panel 2 — Error Taxonomy Stacked Bar

const ERROR_CATEGORY_COLORS: Record<string, string> = {
  rate_limit: 'hsl(var(--chart-1))',
  quota_exhausted: 'hsl(var(--chart-1))',
  auth_error: 'hsl(var(--chart-2))',
  timeout: 'hsl(var(--chart-3))',
  network_error: 'hsl(var(--chart-3))',
  server_error: 'hsl(var(--chart-4))',
  bad_request: 'hsl(var(--chart-5))',
  upstream_error: 'hsl(var(--muted-foreground))',
  unknown: 'hsl(var(--muted-foreground))',
}

const ERROR_CATEGORIES = ['rate_limit', 'quota_exhausted', 'auth_error', 'timeout', 'network_error', 'server_error', 'bad_request', 'upstream_error', 'unknown']

function ErrorTaxonomyPanel({ buckets }: { buckets: NonNullable<ReturnType<typeof useAnalyticsData>['errorTaxonomy']> }) {
  // Pivot: time buckets → series per category
  const timeMap = new Map<string, Record<string, number>>()
  for (const row of buckets) {
    if (!timeMap.has(row.bucket_time)) {
      timeMap.set(row.bucket_time, { bucket_time: row.bucket_time } as Record<string, number>)
    }
    timeMap.get(row.bucket_time)![row.category] = row.error_count
  }
  const chartData = Array.from(timeMap.values()).sort((a, b) =>
    (a.bucket_time as string).localeCompare(b.bucket_time as string)
  )

  const chartConfig = Object.fromEntries(
    ERROR_CATEGORIES.map(cat => [cat, { label: cat.replace(/_/g, ' '), color: ERROR_CATEGORY_COLORS[cat] }])
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Error Taxonomy — 24h in 5-min Buckets</CardTitle>
        <CardDescription>Categorized via error_message pattern</CardDescription>
      </CardHeader>
      <CardContent>
        <ChartContainer config={chartConfig} className="h-64 w-full">
          <BarChart data={chartData} margin={{ top: 5, right: 10, left: -20, bottom: 5 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
            <XAxis
              dataKey="bucket_time"
              tickFormatter={(v: string) => {
                const d = new Date(v)
                return `${d.getHours().toString().padStart(2, '0')}:${d.getMinutes().toString().padStart(2, '0')}`
              }}
              stroke="var(--muted-foreground)"
              fontSize={10}
              tickLine={false}
              axisLine={false}
              interval={Math.floor(chartData.length / 8)}
            />
            <YAxis stroke="var(--muted-foreground)" fontSize={10} tickLine={false} axisLine={false} width={40} />
            <ChartTooltip
              content={<ChartTooltipContent
                formatter={(value: number) => [value, '']}
                labelFormatter={(label: string) => new Date(label).toLocaleString()}
              />}
            />
            <ChartLegend content={<ChartLegendContent />} />
            {ERROR_CATEGORIES.map(cat => (
              <Bar key={cat} dataKey={cat} stackId="errors" fill={ERROR_CATEGORY_COLORS[cat]} name={cat.replace(/_/g, ' ')} />
            ))}
          </BarChart>
        </ChartContainer>
      </CardContent>
    </Card>
  )
}

// SECTION: Panel 3 — Fallback Cascade Funnel

function FallbackCascadePanel({ depths }: { depths: NonNullable<ReturnType<typeof useAnalyticsData>['fallbackCascade']> }) {
  const totalSucceeded = depths.reduce((sum, d) => sum + d.fallback_count, 0)
  const totalFailed = depths.reduce((sum, d) => sum + d.failed_count, 0)
  const total = totalSucceeded + totalFailed

  const chartConfig = {
    succeeded: { label: 'Succeeded', color: 'hsl(var(--chart-1))' },
    failed: { label: 'Failed', color: 'hsl(var(--destructive))' },
  }

  const chartData = depths.map(d => ({
    depth: `Depth ${d.depth}${d.depth === 4 ? '+' : ''}`,
    succeeded: d.fallback_count,
    failed: d.failed_count,
    total: d.fallback_count + d.failed_count,
  }))

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Fallback Cascade Funnel</CardTitle>
        <CardDescription>
          Depth 1-4+ — {total.toLocaleString()} total fallback requests
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {/* Summary badges */}
        <div className="flex gap-3">
          <Badge variant="outline" className="text-xs">
            {totalSucceeded.toLocaleString()} succeeded
          </Badge>
          <Badge variant="outline" className="text-xs text-destructive">
            {totalFailed.toLocaleString()} failed
          </Badge>
        </div>

        {/* Stacked bar chart */}
        <ChartContainer config={chartConfig} className="h-48 w-full">
          <BarChart data={chartData} layout="vertical" margin={{ top: 5, right: 30, left: 60, bottom: 5 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" horizontal={false} />
            <XAxis type="number" stroke="var(--muted-foreground)" fontSize={10} tickLine={false} axisLine={false} />
            <YAxis type="category" dataKey="depth" stroke="var(--muted-foreground)" fontSize={11} tickLine={false} axisLine={false} width={50} />
            <ChartTooltip
              content={<ChartTooltipContent
                formatter={(value: number, name: string) => [value, name === 'succeeded' ? 'Succeeded' : 'Failed']}
              />}
            />
            <ChartLegend content={<ChartLegendContent />} />
            <Bar dataKey="succeeded" stackId="cascade" fill="var(--chart-1)" name="Succeeded" />
            <Bar dataKey="failed" stackId="cascade" fill="var(--destructive)" name="Failed" />
          </BarChart>
        </ChartContainer>
      </CardContent>
    </Card>
  )
}

// SECTION: Panel 4 — Cost-per-1k-tokens Heatmap

const HEATMAP_COLORS = [
  'hsl(var(--chart-1))',
  'hsl(var(--chart-2))',
  'hsl(var(--chart-3))',
  'hsl(var(--chart-4))',
  'hsl(var(--chart-5))',
]

function CostPerTokenPanel({
  cells,
  onCellClick,
}: {
  cells: NonNullable<ReturnType<typeof useAnalyticsData>['costPerToken']>
  onCellClick: (provider: string, model: string) => void
}) {
  if (!cells.length) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Cost per 1K Tokens — Provider × Model</CardTitle>
          <CardDescription>24h — click cell to filter requests</CardDescription>
        </CardHeader>
        <CardContent>
          <p className="text-sm text-muted-foreground">No data available</p>
        </CardContent>
      </Card>
    )
  }

  const providers = [...new Set(cells.map(c => c.provider))].sort()
  const models = [...new Set(cells.map(c => c.model))].sort()

  const maxCost = Math.max(...cells.map(c => c.cost_per_1k_tokens), 1)
  const minCost = Math.min(...cells.map(c => c.cost_per_1k_tokens), 0)

  function getColor(cost: number): string {
    const t = maxCost === minCost ? 0.5 : (cost - minCost) / (maxCost - minCost)
    const idx = Math.min(Math.floor(t * HEATMAP_COLORS.length), HEATMAP_COLORS.length - 1)
    return HEATMAP_COLORS[idx]
  }

  function getCell(provider: string, model: string) {
    return cells.find(c => c.provider === provider && c.model === model)
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Cost per 1K Tokens — Provider × Model</CardTitle>
        <CardDescription>24h — click cell to filter requests</CardDescription>
      </CardHeader>
      <CardContent>
        <div className="overflow-x-auto">
          <table className="w-full text-xs border-collapse">
            <thead>
              <tr>
                <th className="text-left py-1 pr-3 font-medium text-muted-foreground sticky left-0 bg-card min-w-[120px]">Provider</th>
                {models.map(m => (
                  <th key={m} className="text-right py-1 px-2 font-medium text-muted-foreground min-w-[100px]">{m}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {providers.map(provider => (
                <tr key={provider}>
                  <td className="py-1 pr-3 font-mono font-medium sticky left-0 bg-card">{provider}</td>
                  {models.map(model => {
                    const cell = getCell(provider, model)
                    if (!cell) {
                      return <td key={model} className="py-1 px-1" />
                    }
                    return (
                      <td key={model} className="py-1 px-1">
                        <button
                          onClick={() => onCellClick(provider, model)}
                          className="w-full rounded px-2 py-1 font-mono tabular-nums text-right hover:opacity-80 transition-opacity text-xs"
                          style={{ backgroundColor: getColor(cell.cost_per_1k_tokens) + '33', color: 'var(--foreground)' }}
                          title={`${provider}/${model}: $${cell.cost_per_1k_tokens.toFixed(4)}/1k tokens · ${cell.request_count} reqs · ${cell.avg_latency_ms}ms avg`}
                        >
                          ${cell.cost_per_1k_tokens.toFixed(3)}
                        </button>
                      </td>
                    )
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {/* Color scale legend */}
        <div className="flex items-center gap-2 mt-3">
          <span className="text-xs text-muted-foreground">${minCost.toFixed(3)}</span>
          <div className="flex-1 h-2 rounded-full" style={{
            background: `linear-gradient(to right, ${HEATMAP_COLORS.map(c => c + '33').join(', ')})`,
          }} />
          <span className="text-xs text-muted-foreground">${maxCost.toFixed(3)}</span>
        </div>
      </CardContent>
    </Card>
  )
}

// SECTION: Panel 5 — Bedrock Per-Model Usage

function BedrockMetricsPanel({ models }: { models: BedrockModelRow[] }) {
  const totalCost = models.reduce((s, m) => s + m.total_cost_usd, 0)
  const totalRequests = models.reduce((s, m) => s + m.request_count, 0)

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Bedrock — Per-Model Usage</CardTitle>
        <CardDescription>
          24h · {totalRequests.toLocaleString()} requests · ${totalCost.toFixed(4)} total cost
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="overflow-x-auto">
          <table className="w-full text-xs">
            <thead>
              <tr className="border-b border-border">
                <th className="text-left py-2 pr-4 font-medium text-muted-foreground">Model</th>
                <th className="text-right py-2 px-2 font-medium text-muted-foreground">Requests</th>
                <th className="text-right py-2 px-2 font-medium text-muted-foreground">Errors</th>
                <th className="text-right py-2 px-2 font-medium text-muted-foreground">Tokens In</th>
                <th className="text-right py-2 px-2 font-medium text-muted-foreground">Tokens Out</th>
                <th className="text-right py-2 px-2 font-medium text-muted-foreground">Cost (USD)</th>
                <th className="text-right py-2 pl-2 font-medium text-muted-foreground">Avg Lat</th>
              </tr>
            </thead>
            <tbody>
              {models.map((m) => {
                const errorRate = m.request_count > 0 ? m.error_count / m.request_count : 0
                return (
                  <tr key={m.model} className="border-b border-border/50">
                    <td className="py-2 pr-4 font-mono font-medium max-w-[220px] truncate" title={m.model}>{m.model}</td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums">{m.request_count.toLocaleString()}</td>
                    <td className={cn(
                      "text-right py-2 px-2 font-mono tabular-nums",
                      errorRate > 0.05 ? "text-destructive font-semibold" : "text-muted-foreground"
                    )}>
                      {m.error_count}
                    </td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums text-muted-foreground">{(m.total_tokens_in / 1000).toFixed(1)}k</td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums text-muted-foreground">{(m.total_tokens_out / 1000).toFixed(1)}k</td>
                    <td className="text-right py-2 px-2 font-mono tabular-nums">${m.total_cost_usd.toFixed(4)}</td>
                    <td className="text-right py-2 pl-2 font-mono tabular-nums text-muted-foreground">{m.avg_latency_ms}ms</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </CardContent>
    </Card>
  )
}

// SECTION: Main Analytics Page

export function AnalyticsPage({ refreshKey }: AnalyticsPageProps) {
  const { latency, errorTaxonomy, fallbackCascade, costPerToken, bedrockModels, loading, error } = useAnalyticsData(refreshKey)

  function handleCostCellClick(provider: string, model: string) {
    // Store filter in localStorage for cross-page navigation
    localStorage.setItem('stables-pending-request-filter', JSON.stringify({
      provider, model, setAt: Date.now(),
    }))
    window.location.hash = '#requests'
  }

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

  if (loading) {
    return (
      <div className="p-8 space-y-6">
        <div>
          <Skeleton className="h-8 w-64 mb-2" />
          <Skeleton className="h-4 w-96" />
        </div>
        <div className="space-y-4">
          {[1, 2].map(i => <Skeleton key={i} className="h-48" />)}
          <div className="grid gap-4 lg:grid-cols-2">
            <Skeleton className="h-64" />
            <Skeleton className="h-64" />
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className="p-8 space-y-6">
      {/* Page header */}
      <div>
        <h1 className="text-3xl font-bold tracking-tight">Analytics</h1>
        <p className="text-muted-foreground mt-1">
          Query-driven observability — latency, errors, fallback cascade, and cost heatmap
        </p>
      </div>

      {/* Panel 1 — Latency Percentiles */}
      {latency && latency.percentiles.length > 0 && (
        <LatencyPercentilePanel percentiles={latency.percentiles} sparkline={latency.sparkline} />
      )}

      {/* Panel 2 — Error Taxonomy */}
      {errorTaxonomy && errorTaxonomy.length > 0 && (
        <ErrorTaxonomyPanel buckets={errorTaxonomy} />
      )}

      {/* Panels 3 & 4 — side by side */}
      <div className="grid gap-4 lg:grid-cols-2">
        {fallbackCascade && fallbackCascade.length > 0 && (
          <FallbackCascadePanel depths={fallbackCascade} />
        )}
        {costPerToken && costPerToken.length > 0 && (
          <CostPerTokenPanel cells={costPerToken} onCellClick={handleCostCellClick} />
        )}
      </div>

      {/* Panel 5 — Bedrock per-model breakdown */}
      {bedrockModels && bedrockModels.length > 0 && (
        <BedrockMetricsPanel models={bedrockModels} />
      )}
    </div>
  )
}
