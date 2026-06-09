import { useState, useEffect } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { MetricCard } from '@/components/MetricCard'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import type { SmartAnalytics, SmartTestResponse } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { WarningCircle } from '@phosphor-icons/react'
import { toast } from 'sonner'

interface SmartPageProps { refreshKey?: number }
export function SmartPage({ refreshKey }: SmartPageProps) {
  const [data, setData] = useState<SmartAnalytics | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [toggling, setToggling] = useState<string | null>(null)
  const [testInput, setTestInput] = useState('')
  const [testResult, setTestResult] = useState<SmartTestResponse | null>(null)
  const [testing, setTesting] = useState(false)

  async function handleToggle(name: string, field: 'enabled' | 'paid_fallback', value: boolean) {
    try {
      setToggling(name)
      await api.smart.updateStrategy(name, { [field]: value })
      const analytics = await api.smart.analytics('24h')
      setData(analytics)
      toast.success(`Strategy "${name}" updated`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to update strategy')
    } finally {
      setToggling(null)
    }
  }

  async function handleTest() {
    if (!testInput.trim()) return
    try {
      setTesting(true)
      const res = await api.smart.test(testInput)
      setTestResult(res)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to test strategy')
    } finally {
      setTesting(false)
    }
  }

  useEffect(() => {
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        const analytics = await api.smart.analytics('24h')
        setData(analytics)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load smart analytics')
      } finally {
        setLoading(false)
      }
    }
    loadData()
  }, [refreshKey])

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

  return (
    <div className="p-8 space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold tracking-tight">Smart Routing</h1>
          <p className="text-muted-foreground mt-1">Strategy analytics and configuration</p>
        </div>
      </div>

      {/* Testing Playground */}
      <Card className="border-amber-500/20 bg-amber-500/5">
        <CardHeader>
          <CardTitle className="text-lg">Testing Playground</CardTitle>
          <p className="text-sm text-muted-foreground">
            Test how different strategies would classify your prompt.
          </p>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex gap-2">
            <Input
              placeholder="Enter a test prompt..."
              value={testInput}
              onChange={(e) => setTestInput(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && handleTest()}
            />
            <Button onClick={handleTest} disabled={testing || !testInput.trim()}>
              {testing ? 'Testing...' : 'Analyze'}
            </Button>
          </div>

          {testResult && (
            <div className="grid gap-4 grid-cols-1 md:grid-cols-2 mt-4">
              <div className="space-y-2">
                <h4 className="text-sm font-semibold">Advisory Classifier</h4>
                <div className="bg-card p-3 rounded-md border text-sm space-y-1">
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Complexity:</span>
                    <Badge variant="outline" className="capitalize">{testResult.advisory.complexity}</Badge>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Score:</span>
                    <span className="font-mono">{(testResult.advisory.score * 100).toFixed(1)}%</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Token Hint:</span>
                    <span className="font-mono">{testResult.advisory.token_hint}</span>
                  </div>
                  <div className="pt-1 text-xs text-muted-foreground italic">
                    Reason: {testResult.advisory.reason}
                  </div>
                </div>
              </div>

              <div className="space-y-2">
                <h4 className="text-sm font-semibold">Cheap-First Eligibility</h4>
                <div className="bg-card p-3 rounded-md border text-sm space-y-1">
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Eligible:</span>
                    <Badge variant={testResult.cheap.eligible ? 'default' : 'destructive'}>
                      {testResult.cheap.eligible ? 'Yes' : 'No'}
                    </Badge>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Approx Tokens:</span>
                    <span className="font-mono">{testResult.cheap.approx_tokens}</span>
                  </div>
                  {testResult.cheap.reasons.length > 0 && (
                    <div className="pt-1">
                      <span className="text-xs text-muted-foreground block">Reasons:</span>
                      <div className="flex flex-wrap gap-1 mt-1">
                        {testResult.cheap.reasons.map(r => (
                          <Badge key={r} variant="secondary" className="text-[10px]">{r}</Badge>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              </div>

              <div className="space-y-2">
                <h4 className="text-sm font-semibold">Tiny Model Intent (Simulated)</h4>
                <div className="bg-card p-3 rounded-md border text-sm space-y-1">
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Intent:</span>
                    <Badge variant="outline" className="capitalize">{testResult.tiny_model?.complexity}</Badge>
                  </div>
                  <div className="pt-1 text-xs text-muted-foreground italic">
                    {testResult.tiny_model?.reason}
                  </div>
                </div>
              </div>

              <div className="space-y-2">
                <h4 className="text-sm font-semibold">Parallel Judge (Simulated)</h4>
                <div className="bg-card p-3 rounded-md border text-sm space-y-1">
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Winner Index:</span>
                    <span className="font-mono">{testResult.judge?.winner_index}</span>
                  </div>
                  <div className="pt-1 text-xs text-muted-foreground italic">
                    {testResult.judge?.reason}
                  </div>
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Config status */}
      {loading ? (
        <div className="grid gap-4 grid-cols-1 md:grid-cols-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className="h-24" />
          ))}
        </div>
      ) : data ? (
        <>
          <div className="grid gap-4 grid-cols-1 md:grid-cols-4">
            <MetricCard
              title="Smart Enabled"
              value={data.config.enabled ? 'Yes' : 'No'}
            />
            <MetricCard
              title="Default Strategy"
              value={data.config.default_strategy}
            />
            <MetricCard
              title="Total Requests"
              value={data.overall?.request_count ?? 0}
            />
            <MetricCard
              title="Projected Savings"
              value={`$${(data.strategies.reduce((sum, s) => sum + s.projected_savings_usd, 0)).toFixed(2)}`}
            />
          </div>

          {/* Strategy cards */}
          <Card>
            <CardHeader>
              <CardTitle>Strategies</CardTitle>
            </CardHeader>
            <CardContent>
              <div className="grid gap-4 grid-cols-1 md:grid-cols-2">
                {data.config.strategies.map((strategy) => (
                  <Card key={strategy.name} className="border">
                    <CardHeader className="pb-2">
                      <div className="flex items-center justify-between gap-2">
                        <CardTitle className="text-base font-mono">{strategy.name}</CardTitle>
                        <div className="flex items-center gap-1.5">
                          {strategy.stage && (
                            <Badge variant="outline" className="text-[10px] uppercase">{strategy.stage}</Badge>
                          )}
                          {strategy.status && strategy.status !== 'ga' && (
                            <Badge
                              variant="outline"
                              className={`text-[10px] uppercase ${
                                strategy.status === 'planned'
                                  ? 'border-muted-foreground/40 text-muted-foreground'
                                  : 'border-amber-500/50 text-amber-500'
                              }`}
                            >
                              {strategy.status}
                            </Badge>
                          )}
                          <Badge variant={strategy.enabled ? 'default' : 'secondary'}>
                            {strategy.enabled ? 'Active' : 'Disabled'}
                          </Badge>
                        </div>
                      </div>
                    </CardHeader>
                    <CardContent className="text-sm space-y-3">
                      <p className="text-muted-foreground">{strategy.description}</p>
                      <div className="flex items-center justify-between">
                        <span>Enabled</span>
                        <Switch
                          checked={strategy.enabled}
                          disabled={toggling === strategy.name}
                          onCheckedChange={(v) => handleToggle(strategy.name, 'enabled', v)}
                        />
                      </div>
                      <div className="flex items-center justify-between">
                        <span>Paid Fallback</span>
                        <Switch
                          checked={strategy.paid_fallback}
                          disabled={toggling === strategy.name}
                          onCheckedChange={(v) => handleToggle(strategy.name, 'paid_fallback', v)}
                        />
                      </div>
                    </CardContent>
                  </Card>
                ))}
                {data.config.strategies.length === 0 && (
                  <p className="text-muted-foreground col-span-2">No strategies configured</p>
                )}
              </div>
            </CardContent>
          </Card>

          {/* Strategy analytics table */}
          <Card>
            <CardHeader>
              <CardTitle>Strategy Performance</CardTitle>
            </CardHeader>
            <CardContent>
              {data.strategies.length > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Strategy</TableHead>
                      <TableHead className="text-right">Requests</TableHead>
                      <TableHead className="text-right">Errors</TableHead>
                      <TableHead className="text-right">Fallbacks</TableHead>
                      <TableHead className="text-right">Avg Latency</TableHead>
                      <TableHead className="text-right">Cost</TableHead>
                      <TableHead className="text-right">Savings</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.strategies.map((s) => (
                      <TableRow key={s.strategy}>
                        <TableCell className="font-mono">{s.strategy || '(unnamed)'}</TableCell>
                        <TableCell className="text-right">{s.request_count}</TableCell>
                        <TableCell className="text-right">{s.error_count}</TableCell>
                        <TableCell className="text-right">{s.fallback_count}</TableCell>
                        <TableCell className="text-right">{s.avg_latency_ms}ms</TableCell>
                        <TableCell className="text-right font-mono">${s.total_cost_usd.toFixed(4)}</TableCell>
                        <TableCell className="text-right font-mono text-green-500">
                          ${s.projected_savings_usd.toFixed(4)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-muted-foreground text-center py-8">
                  No Smart routing traffic recorded yet
                </p>
              )}
            </CardContent>
          </Card>

          {/* Routes per strategy — concrete provider/model pairs dispatched under each strategy */}
          <Card>
            <CardHeader>
              <CardTitle>Routes per strategy</CardTitle>
              <p className="text-sm text-muted-foreground">
                Top provider/model pairs dispatched by each Smart strategy in the selected window.
                Helps spot when a strategy is silently favouring a paid path, or stuck on a single provider.
              </p>
            </CardHeader>
            <CardContent>
              {(data.routes ?? []).length > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Strategy</TableHead>
                      <TableHead>Provider</TableHead>
                      <TableHead>Model</TableHead>
                      <TableHead className="text-right">Requests</TableHead>
                      <TableHead className="text-right">Errors</TableHead>
                      <TableHead className="text-right">Avg latency</TableHead>
                      <TableHead className="text-right">Cost</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(data.routes ?? []).map((r, i) => (
                      <TableRow key={`${r.strategy}-${r.provider}-${r.model}-${i}`}>
                        <TableCell className="font-mono">{r.strategy || '(unnamed)'}</TableCell>
                        <TableCell className="font-mono">{r.provider || '—'}</TableCell>
                        <TableCell className="font-mono">{r.model || '—'}</TableCell>
                        <TableCell className="text-right">{r.request_count}</TableCell>
                        <TableCell className="text-right">
                          <span className={r.error_count > 0 ? 'text-destructive' : ''}>{r.error_count}</span>
                        </TableCell>
                        <TableCell className="text-right">{r.avg_latency_ms}ms</TableCell>
                        <TableCell className="text-right font-mono">${r.total_cost_usd.toFixed(4)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-muted-foreground text-center py-8">
                  No smart-routed traffic in this window yet
                </p>
              )}
            </CardContent>
          </Card>

          {/* Overall summary */}
          {data.overall && (
            <Card>
              <CardHeader>
                <CardTitle>Overall Smart Summary</CardTitle>
              </CardHeader>
              <CardContent>
                <div className="grid gap-4 grid-cols-2 md:grid-cols-4">
                  <div>
                    <div className="text-sm text-muted-foreground">Error Rate</div>
                    <div className="text-lg font-mono">
                      {data.overall.request_count > 0
                        ? ((data.overall.error_count / data.overall.request_count) * 100).toFixed(1)
                        : 0}%
                    </div>
                  </div>
                  <div>
                    <div className="text-sm text-muted-foreground">Fallback Rate</div>
                    <div className="text-lg font-mono">
                      {data.overall.request_count > 0
                        ? ((data.overall.fallback_count / data.overall.request_count) * 100).toFixed(1)
                        : 0}%
                    </div>
                  </div>
                  <div>
                    <div className="text-sm text-muted-foreground">Total Cost</div>
                    <div className="text-lg font-mono">${data.overall.total_cost_usd.toFixed(4)}</div>
                  </div>
                  <div>
                    <div className="text-sm text-muted-foreground">Total Savings</div>
                    <div className="text-lg font-mono text-green-500">${data.overall.total_savings_usd.toFixed(4)}</div>
                  </div>
                </div>
              </CardContent>
            </Card>
          )}
        </>
      ) : null}
    </div>
  )
}
