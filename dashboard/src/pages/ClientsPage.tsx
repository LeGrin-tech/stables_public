import { useState, useEffect } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import type { Profile, MetricsByProfile, FallbackChainItem, ProfileUsageAnalytics, ProfileUsageBreakdownRow } from '@/lib/types'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { WarningCircle, Plus, Pencil, Trash, Key, Copy } from '@phosphor-icons/react'
import { Separator } from '@/components/ui/separator'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog'
import { toast } from 'sonner'
import { ClientFallbackChainBuilder, validateFallbackChain, hasFallbackChainErrors } from '@/components/ClientFallbackChainBuilder'

// SECTION: available strategies for checklist
const KNOWN_STRATEGIES = ['advisory', 'cheap-first']

const PRIORITIZED_MODEL_GROUPS = [
  { label: 'opus 4.7', aliases: ['opus 4.7', 'opus-4.7', 'claude-opus-4.7', 'claude-opus-4-7'] },
  { label: 'gpt 5.5', aliases: ['gpt 5.5', 'gpt-5.5'] },
  { label: 'gpt 5.4', aliases: ['gpt 5.4', 'gpt-5.4'] },
  { label: 'sonnet 4.6', aliases: ['sonnet 4.6', 'sonnet-4.6', 'claude-sonnet-4.6', 'claude-sonnet-4-6'] },
  { label: 'haiku 4.5', aliases: ['haiku 4.5', 'haiku-4.5', 'claude-haiku-4.5', 'claude-haiku-4-5'] },
  { label: 'minimax m2.7 highspeed', aliases: ['minimax m2.7 highspeed', 'minimax-m2.7-highspeed', 'm2.7-highspeed'] },
  { label: 'gpt spark 5.3', aliases: ['gpt spark 5.3', 'gpt-spark-5.3'] },
  { label: 'gpt-4o-transcribe', aliases: ['gpt-4o-transcribe'] },
  { label: 'gpt-4o-mini-transcribe', aliases: ['gpt-4o-mini-transcribe'] },
  { label: 'whisper-1', aliases: ['whisper-1'] },
  { label: 'google/speech-to-text-v2', aliases: ['google/speech-to-text-v2'] },
] as const

function stripProviderPrefix(model: string): string {
  const trimmed = model.trim()
  if (!trimmed.includes('/')) {
    return trimmed
  }
  const [, rest] = trimmed.split(/\/(.+)/)
  return rest || trimmed
}

function canonicalModelLabel(model: string): string {
  const normalized = stripProviderPrefix(model).toLowerCase().replace(/[_.]/g, '-').replace(/\s+/g, ' ').trim()
  for (const group of PRIORITIZED_MODEL_GROUPS) {
    if (group.aliases.some(alias => normalized.includes(alias.toLowerCase().replace(/[_.]/g, '-')))) {
      return group.label
    }
  }
  return stripProviderPrefix(model)
}

function modelPriorityIndex(model: string): number {
  const label = canonicalModelLabel(model)
  const index = PRIORITIZED_MODEL_GROUPS.findIndex(group => group.label === label)
  return index === -1 ? Number.MAX_SAFE_INTEGER : index
}

function sortModels(models: string[]): string[] {
  return [...models].sort((a, b) => {
    const priorityDiff = modelPriorityIndex(a) - modelPriorityIndex(b)
    if (priorityDiff !== 0) {
      return priorityDiff
    }
    return canonicalModelLabel(a).localeCompare(canonicalModelLabel(b))
  })
}

function isAllowlistedModel(model: string, allowedModels: string[]): boolean {
  const target = canonicalModelLabel(model)
  return allowedModels.some(allowed => canonicalModelLabel(allowed) === target)
}

function aggregateTopModels(breakdown: ProfileUsageBreakdownRow[]) {
  const byModel = new Map<string, {
    model: string
    request_count: number
    total_tokens_in: number
    total_tokens_out: number
    total_cost_usd: number
    providers: Set<string>
  }>()

  for (const row of breakdown) {
    const key = canonicalModelLabel(row.model)
    const existing = byModel.get(key) ?? {
      model: key,
      request_count: 0,
      total_tokens_in: 0,
      total_tokens_out: 0,
      total_cost_usd: 0,
      providers: new Set<string>(),
    }
    existing.request_count += row.request_count
    existing.total_tokens_in += row.total_tokens_in
    existing.total_tokens_out += row.total_tokens_out
    existing.total_cost_usd += row.total_cost_usd
    existing.providers.add(row.provider)
    byModel.set(key, existing)
  }

  return [...byModel.values()].sort((a, b) => {
    if (b.request_count !== a.request_count) {
      return b.request_count - a.request_count
    }
    const aTokens = a.total_tokens_in + a.total_tokens_out
    const bTokens = b.total_tokens_in + b.total_tokens_out
    if (bTokens !== aTokens) {
      return bTokens - aTokens
    }
    return modelPriorityIndex(a.model) - modelPriorityIndex(b.model)
  })
}

type ClientFormData = {
  name: string
  default_model: string
  preferred_provider: string
  cost_limit_monthly_usd: number
  rate_limit_rpm: number
  fallback_chain: FallbackChainItem[]
  strategies_enabled: string[]
}

const emptyForm: ClientFormData = {
  name: '',
  default_model: 'router/auto',
  preferred_provider: '',
  cost_limit_monthly_usd: 0,
  rate_limit_rpm: 60,
  fallback_chain: [],
  strategies_enabled: [],
}

interface ClientsPageProps { refreshKey?: number }
export function ClientsPage({ refreshKey }: ClientsPageProps) {
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [clientMetrics, setClientMetrics] = useState<Record<string, MetricsByProfile>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [form, setForm] = useState<ClientFormData>(emptyForm)
  const [saving, setSaving] = useState(false)
  const [rawModels, setRawModels] = useState<Record<number, string>>({})
  const [deleteConfirm, setDeleteConfirm] = useState<string | null>(null)
  const [apiKeyDisplay, setApiKeyDisplay] = useState<string | null>(null)
  const [usageProfile, setUsageProfile] = useState<Profile | null>(null)
  const [usageAnalytics, setUsageAnalytics] = useState<Record<string, ProfileUsageAnalytics>>({})
  const [usageLoadingId, setUsageLoadingId] = useState<string | null>(null)
  const [usageError, setUsageError] = useState<string | null>(null)

  async function loadData() {
    try {
      setLoading(true)
      setError(null)
      const [data, metrics] = await Promise.all([
        api.profiles.list(),
        api.metrics.byProfile('24h').catch(() => [] as MetricsByProfile[]),
      ])
      setProfiles(data)
      const metricsMap: Record<string, MetricsByProfile> = {}
      for (const m of metrics) {
        metricsMap[m.client_id] = m
      }
      setClientMetrics(metricsMap)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load clients')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => { loadData() }, [refreshKey])

  function openCreate() {
    setEditingId(null)
    setForm(emptyForm)
    setRawModels({})
    setDialogOpen(true)
  }

  function openEdit(profile: Profile) {
    setEditingId(profile.id)
    const chain = profile.fallback_chain ?? []
    setForm({
      name: profile.name,
      default_model: profile.default_model,
      preferred_provider: profile.preferred_provider,
      cost_limit_monthly_usd: profile.cost_limit_monthly_usd,
      rate_limit_rpm: profile.rate_limit_rpm,
      fallback_chain: chain,
      strategies_enabled: profile.strategies_enabled ?? [],
    })
    // Pre-populate rawModels from existing chain
    const raw: Record<number, string> = {}
    chain.forEach((step, i) => { raw[i] = step.models.join(', ') })
    setRawModels(raw)
    setDialogOpen(true)
  }

  async function handleSave() {
    if (!form.name.trim()) {
      toast.error('Client name is required')
      return
    }
    const chainErrors = validateFallbackChain(form.fallback_chain)
    if (hasFallbackChainErrors(chainErrors)) {
      toast.error('Fix fallback chain errors before saving')
      return
    }
    // Normalize provider/model strings before sending to backend.
    // Preserves [] (clear) behavior — empty array stays empty.
    const normalizedChain = form.fallback_chain.map((step) => ({
      provider: step.provider.trim(),
      models: step.models.map((m) => m.trim()).filter(Boolean),
    }))
    try {
      setSaving(true)
      if (editingId) {
        await api.profiles.update(editingId, {
          name: form.name,
          default_model: form.default_model,
          preferred_provider: form.preferred_provider,
          cost_limit_monthly_usd: form.cost_limit_monthly_usd,
          rate_limit_rpm: form.rate_limit_rpm,
          fallback_chain: normalizedChain,
          strategies_enabled: form.strategies_enabled,
        })
        toast.success('Client updated')
        setDialogOpen(false)
      } else {
        const result = await api.profiles.create({ ...form, fallback_chain: normalizedChain } as Omit<Profile, 'id'>)
        setDialogOpen(false)
        setApiKeyDisplay(result.api_key)
      }
      await loadData()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save client')
    } finally {
      setSaving(false)
    }
  }

  async function handleRotateKey(id: string) {
    try {
      const result = await api.profiles.rotateKey(id)
      setApiKeyDisplay(result.api_key)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to rotate key')
    }
  }

  async function handleDelete(id: string) {
    try {
      await api.profiles.delete(id)
      toast.success('Client deactivated')
      setDeleteConfirm(null)
      await loadData()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to delete client')
    }
  }

  async function openUsage(profile: Profile) {
    setUsageProfile(profile)
    setUsageError(null)
    if (usageAnalytics[profile.id]) {
      return
    }
    try {
      setUsageLoadingId(profile.id)
      const detail = await api.profiles.usageAnalytics(profile.id, '24h')
      setUsageAnalytics(prev => ({ ...prev, [profile.id]: detail }))
    } catch (err) {
      setUsageError(err instanceof Error ? err.message : 'Failed to load usage analytics')
    } finally {
      setUsageLoadingId(null)
    }
  }

  const activeUsage = usageProfile ? usageAnalytics[usageProfile.id] : null
  const activeTopModels = activeUsage ? aggregateTopModels(activeUsage.breakdown).slice(0, 6) : []

  // For advisory warnings in the dialog
  const editingProfile = editingId ? profiles.find(p => p.id === editingId) : null
  const dialogAllowedProviders = editingProfile?.allowed_providers ?? []
  const dialogAllowedModels = editingProfile?.allowed_models ?? []
  const chainErrors = validateFallbackChain(form.fallback_chain)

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
          <h1 className="text-3xl font-bold tracking-tight">Clients</h1>
          <p className="text-muted-foreground mt-1">Client profiles and configurations</p>
        </div>
        <Button onClick={openCreate}>
          <Plus className="w-4 h-4 mr-2" />
          Add Client
        </Button>
      </div>

      <div className="grid gap-4 grid-cols-1 md:grid-cols-2 lg:grid-cols-3">
        {loading ? (
          Array.from({ length: 6 }).map((_, i) => (
            <Card key={i}>
              <CardHeader>
                <Skeleton className="h-5 w-32" />
              </CardHeader>
              <CardContent className="space-y-2">
                <Skeleton className="h-4 w-full" />
                <Skeleton className="h-4 w-3/4" />
              </CardContent>
            </Card>
          ))
        ) : profiles.length > 0 ? (
          profiles.map((profile) => (
            <Card key={profile.id} className="relative group">
              <div className="absolute top-3 right-3 flex gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
                <Button size="sm" variant="ghost" title="Rotate API key" onClick={() => handleRotateKey(profile.id)}>
                  <Key className="w-4 h-4" />
                </Button>
                <Button size="sm" variant="ghost" onClick={() => openEdit(profile)}>
                  <Pencil className="w-4 h-4" />
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setDeleteConfirm(profile.id)}>
                  <Trash className="w-4 h-4 text-destructive" />
                </Button>
              </div>
              <CardHeader>
                <div className="flex items-center gap-2">
                  <CardTitle className="text-lg">{profile.name}</CardTitle>
                  {!profile.is_active && <Badge variant="destructive">Inactive</Badge>}
                </div>
              </CardHeader>
              <CardContent className="space-y-3">
                <div className="flex items-center justify-between">
                  <span className="text-sm text-muted-foreground">Default Model</span>
                  <Badge className="font-mono text-xs">{profile.default_model}</Badge>
                </div>

                {profile.preferred_provider && (
                  <div className="flex items-center justify-between">
                    <span className="text-sm text-muted-foreground">Preferred</span>
                    <Badge variant="outline" className="font-mono text-xs">{profile.preferred_provider}</Badge>
                  </div>
                )}

                <Separator />

                {profile.cost_limit_monthly_usd > 0 && (
                  <div className="flex items-center justify-between">
                    <span className="text-sm text-muted-foreground">Budget</span>
                    <span className="font-mono font-semibold">${profile.cost_limit_monthly_usd.toLocaleString()}</span>
                  </div>
                )}

                <div className="flex items-center justify-between">
                  <span className="text-sm text-muted-foreground">Rate Limit</span>
                  <span className="font-mono text-sm">{profile.rate_limit_rpm} rpm</span>
                </div>

                {profile.allowed_models.length > 0 && (
                  <>
                    <Separator />
                    <div className="space-y-2">
                      <div className="text-sm text-muted-foreground">Allowlist</div>
                      <div className="flex flex-wrap gap-1.5">
                        {sortModels(profile.allowed_models).slice(0, 6).map((model) => (
                          <Badge key={model} variant="secondary" className="text-xs">
                            {canonicalModelLabel(model)}
                          </Badge>
                        ))}
                        {profile.allowed_models.length > 6 && (
                          <Badge variant="outline" className="text-xs">+{profile.allowed_models.length - 6} more</Badge>
                        )}
                      </div>
                    </div>
                  </>
                )}

                {clientMetrics[profile.id] && (
                  <>
                    <Separator />
                    <div className="space-y-1.5 text-sm">
                      <div className="flex items-center justify-between">
                        <span className="text-muted-foreground">Requests (24h)</span>
                        <span className="font-mono">{clientMetrics[profile.id].request_count.toLocaleString()}</span>
                      </div>
                      {clientMetrics[profile.id].error_count > 0 && (
                        <div className="flex items-center justify-between">
                          <span className="text-muted-foreground">Errors</span>
                          <span className="font-mono text-destructive">{clientMetrics[profile.id].error_count.toLocaleString()}</span>
                        </div>
                      )}
                      {clientMetrics[profile.id].total_cost_usd > 0 && (
                        <div className="flex items-center justify-between">
                          <span className="text-muted-foreground">Cost (24h)</span>
                          <span className="font-mono">${clientMetrics[profile.id].total_cost_usd.toFixed(2)}</span>
                        </div>
                      )}
                      {(clientMetrics[profile.id].total_tokens_in > 0 || clientMetrics[profile.id].total_tokens_out > 0) && (
                        <div className="flex items-center justify-between">
                          <span className="text-muted-foreground">Tokens (24h)</span>
                          <span className="font-mono">{(clientMetrics[profile.id].total_tokens_in + clientMetrics[profile.id].total_tokens_out).toLocaleString()}</span>
                        </div>
                      )}
                    </div>
                  </>
                )}

                <Button variant="outline" className="w-full" onClick={() => openUsage(profile)}>
                  View Usage Breakdown
                </Button>

                {profile.fallback_chain.length > 0 ? (
                  <>
                    <Separator />
                    <div>
                      <div className="flex items-center justify-between mb-1.5">
                        <div className="text-sm text-muted-foreground">Fallback Chain</div>
                        <Badge variant="secondary" className="text-xs">custom</Badge>
                      </div>
                      <div className="space-y-1">
                        {profile.fallback_chain.map((item, idx) => (
                          <div key={idx} className="text-xs">
                            <span className="font-mono">{idx + 1}. {item.provider}</span>
                            <div className="text-muted-foreground ml-4">
                              {item.models.join(', ')}
                            </div>
                          </div>
                        ))}
                      </div>
                    </div>
                  </>
                ) : (
                  <>
                    <Separator />
                    <div className="flex items-center justify-between">
                      <span className="text-sm text-muted-foreground">Fallback Chain</span>
                      <Badge variant="outline" className="text-xs">system default</Badge>
                    </div>
                  </>
                )}
              </CardContent>
            </Card>
          ))
        ) : (
          <Card className="col-span-full">
            <CardContent className="py-12 text-center">
              <p className="text-muted-foreground">No clients configured</p>
            </CardContent>
          </Card>
        )}
      </div>

      <Dialog open={!!usageProfile} onOpenChange={(open) => {
        if (!open) {
          setUsageProfile(null)
          setUsageError(null)
        }
      }}>
        <DialogContent className="max-w-5xl max-h-[85vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {usageProfile ? `${usageProfile.name} usage by profile` : 'Usage by profile'}
            </DialogTitle>
          </DialogHeader>

          {usageLoadingId && usageProfile?.id === usageLoadingId ? (
            <div className="space-y-4 py-2">
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-40 w-full" />
              <Skeleton className="h-64 w-full" />
            </div>
          ) : usageError ? (
            <Alert variant="destructive">
              <WarningCircle className="h-4 w-4" />
              <AlertDescription>{usageError}</AlertDescription>
            </Alert>
          ) : usageProfile && activeUsage ? (
            <div className="space-y-6">
              <div className="grid gap-3 md:grid-cols-4">
                <Card>
                  <CardContent className="pt-6">
                    <div className="text-sm text-muted-foreground">Requests (24h)</div>
                    <div className="mt-1 text-2xl font-semibold">{activeUsage.summary?.request_count.toLocaleString() ?? 0}</div>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="pt-6">
                    <div className="text-sm text-muted-foreground">Tokens (24h)</div>
                    <div className="mt-1 text-2xl font-semibold">{((activeUsage.summary?.total_tokens_in ?? 0) + (activeUsage.summary?.total_tokens_out ?? 0)).toLocaleString()}</div>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="pt-6">
                    <div className="text-sm text-muted-foreground">USD Cost (24h)</div>
                    <div className="mt-1 text-2xl font-semibold">${(activeUsage.summary?.total_cost_usd ?? 0).toFixed(2)}</div>
                  </CardContent>
                </Card>
                <Card>
                  <CardContent className="pt-6">
                    <div className="text-sm text-muted-foreground">Errors (24h)</div>
                    <div className="mt-1 text-2xl font-semibold">{activeUsage.summary?.error_count.toLocaleString() ?? 0}</div>
                  </CardContent>
                </Card>
              </div>

              <Card>
                <CardHeader>
                  <CardTitle className="text-lg">Top Models vs Allowlist</CardTitle>
                </CardHeader>
                <CardContent className="space-y-3">
                  <div className="flex flex-wrap gap-2">
                    {sortModels(usageProfile.allowed_models).map((model) => (
                      <Badge key={model} variant="secondary">
                        {canonicalModelLabel(model)}
                      </Badge>
                    ))}
                  </div>
                  <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
                    {activeTopModels.length > 0 ? activeTopModels.map((item) => {
                      const allowlisted = isAllowlistedModel(item.model, usageProfile.allowed_models)
                      return (
                        <div key={item.model} className="rounded-lg border p-3 space-y-2">
                          <div className="flex items-start justify-between gap-2">
                            <div>
                              <div className="font-medium">{item.model}</div>
                              <div className="text-xs text-muted-foreground">{item.providers.size} provider{item.providers.size === 1 ? '' : 's'}</div>
                            </div>
                            <Badge variant={allowlisted ? 'default' : 'outline'}>
                              {allowlisted ? 'Allowlisted' : 'Outside allowlist'}
                            </Badge>
                          </div>
                          <div className="text-sm space-y-1">
                            <div className="flex items-center justify-between"><span className="text-muted-foreground">Requests</span><span className="font-mono">{item.request_count.toLocaleString()}</span></div>
                            <div className="flex items-center justify-between"><span className="text-muted-foreground">Tokens</span><span className="font-mono">{(item.total_tokens_in + item.total_tokens_out).toLocaleString()}</span></div>
                            <div className="flex items-center justify-between"><span className="text-muted-foreground">Cost</span><span className="font-mono">${item.total_cost_usd.toFixed(2)}</span></div>
                          </div>
                        </div>
                      )
                    }) : (
                      <div className="text-sm text-muted-foreground">No model usage found for the current window.</div>
                    )}
                  </div>
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle className="text-lg">Model / Provider Breakdown</CardTitle>
                </CardHeader>
                <CardContent>
                  {activeUsage.breakdown.length > 0 ? (
                    <div className="overflow-x-auto">
                      <table className="w-full text-sm">
                        <thead>
                          <tr className="border-b text-left text-muted-foreground">
                            <th className="py-2 pr-3 font-medium">Provider</th>
                            <th className="py-2 pr-3 font-medium">Model</th>
                            <th className="py-2 pr-3 font-medium">Requests</th>
                            <th className="py-2 pr-3 font-medium">Tokens</th>
                            <th className="py-2 pr-3 font-medium">USD Cost</th>
                            <th className="py-2 pr-3 font-medium">Errors</th>
                            <th className="py-2 font-medium">Avg Latency</th>
                          </tr>
                        </thead>
                        <tbody>
                          {activeUsage.breakdown.map((row) => {
                            const allowlisted = isAllowlistedModel(row.model, usageProfile.allowed_models)
                            return (
                              <tr key={`${row.provider}:${row.model}`} className="border-b last:border-0">
                                <td className="py-2 pr-3 font-mono text-xs">{row.provider || 'unknown'}</td>
                                <td className="py-2 pr-3">
                                  <div className="flex items-center gap-2">
                                    <span>{canonicalModelLabel(row.model)}</span>
                                    <Badge variant={allowlisted ? 'default' : 'outline'} className="text-[10px]">
                                      {allowlisted ? 'allowlisted' : 'outside'}
                                    </Badge>
                                  </div>
                                </td>
                                <td className="py-2 pr-3 font-mono">{row.request_count.toLocaleString()}</td>
                                <td className="py-2 pr-3 font-mono">{(row.total_tokens_in + row.total_tokens_out).toLocaleString()}</td>
                                <td className="py-2 pr-3 font-mono">${row.total_cost_usd.toFixed(2)}</td>
                                <td className="py-2 pr-3 font-mono">{row.error_count.toLocaleString()}</td>
                                <td className="py-2 font-mono">{row.avg_latency_ms} ms</td>
                              </tr>
                            )
                          })}
                        </tbody>
                      </table>
                    </div>
                  ) : (
                    <div className="text-sm text-muted-foreground">No provider/model breakdown found for the current window.</div>
                  )}
                </CardContent>
              </Card>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{editingId ? 'Edit Client' : 'Add Client'}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <div>
              <label className="text-sm font-medium">Name</label>
              <Input
                value={form.name}
                onChange={(e) => setForm(prev => ({ ...prev, name: e.target.value }))}
                placeholder="e.g. local-production-client"
              />
            </div>
            <div>
              <label className="text-sm font-medium">Default Model</label>
              <Input
                value={form.default_model}
                onChange={(e) => setForm(prev => ({ ...prev, default_model: e.target.value }))}
                placeholder="router/auto, claude-sonnet-4-20250514, etc."
              />
            </div>
            <div>
              <label className="text-sm font-medium">Preferred Provider</label>
              <Input
                value={form.preferred_provider}
                onChange={(e) => setForm(prev => ({ ...prev, preferred_provider: e.target.value }))}
                placeholder="claude-max, copilot, openai, etc."
              />
            </div>
            <div className="grid grid-cols-2 gap-4">
              <div>
                <label className="text-sm font-medium">Monthly Budget (USD)</label>
                <Input
                  type="number"
                  value={form.cost_limit_monthly_usd}
                  onChange={(e) => setForm(prev => ({ ...prev, cost_limit_monthly_usd: Number(e.target.value) }))}
                />
              </div>
              <div>
                <label className="text-sm font-medium">Rate Limit (RPM)</label>
                <Input
                  type="number"
                  value={form.rate_limit_rpm}
                  onChange={(e) => setForm(prev => ({ ...prev, rate_limit_rpm: Number(e.target.value) }))}
                />
              </div>
            </div>

            {/* SECTION: Fallback Chain Builder */}
            <ClientFallbackChainBuilder
              chain={form.fallback_chain}
              onChange={(chain) => setForm(prev => ({ ...prev, fallback_chain: chain }))}
              rawModels={rawModels}
              onRawModelsChange={setRawModels}
              allowedProviders={dialogAllowedProviders}
              allowedModels={dialogAllowedModels}
              errors={chainErrors}
            />

            {/* SECTION: Strategies Checklist */}
            <div>
              <label className="text-sm font-medium block mb-2">Strategies Enabled</label>
              <div className="flex flex-wrap gap-2">
                {KNOWN_STRATEGIES.map((strategy) => {
                  const active = form.strategies_enabled.includes(strategy)
                  return (
                    <button
                      key={strategy}
                      type="button"
                      onClick={() => setForm(prev => ({
                        ...prev,
                        strategies_enabled: active
                          ? prev.strategies_enabled.filter(s => s !== strategy)
                          : [...prev.strategies_enabled, strategy],
                      }))}
                      className={`px-3 py-1 rounded-full text-xs font-medium border transition-colors ${
                        active
                          ? 'bg-primary text-primary-foreground border-primary'
                          : 'text-muted-foreground border-border hover:border-foreground'
                      }`}
                    >
                      {strategy}
                    </button>
                  )
                })}
              </div>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDialogOpen(false)}>Cancel</Button>
            <Button onClick={handleSave} disabled={saving}>
              {saving ? 'Saving...' : editingId ? 'Update' : 'Create'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!deleteConfirm} onOpenChange={() => setDeleteConfirm(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Deactivate Client</DialogTitle>
          </DialogHeader>
          <p className="text-sm text-muted-foreground py-4">
            This will deactivate the client. Their API key will stop working. This action can be reversed by re-activating the client.
          </p>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteConfirm(null)}>Cancel</Button>
            <Button variant="destructive" onClick={() => deleteConfirm && handleDelete(deleteConfirm)}>
              Deactivate
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!apiKeyDisplay} onOpenChange={() => setApiKeyDisplay(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>API Key</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <Alert>
              <WarningCircle className="h-4 w-4" />
              <AlertDescription>
                Copy this key now. It will not be shown again.
              </AlertDescription>
            </Alert>
            <div className="flex items-center gap-2">
              <code className="flex-1 bg-muted p-3 rounded-md text-sm font-mono break-all">
                {apiKeyDisplay}
              </code>
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  navigator.clipboard.writeText(apiKeyDisplay ?? '')
                  toast.success('API key copied to clipboard')
                }}
              >
                <Copy className="w-4 h-4" />
              </Button>
            </div>
          </div>
          <DialogFooter>
            <Button onClick={() => setApiKeyDisplay(null)}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
