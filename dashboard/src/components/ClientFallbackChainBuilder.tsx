/**
 * ClientFallbackChainBuilder
 *
 * Structured fallback chain editor for the Add/Edit Client dialog.
 * Each step has a provider and a list of models (entered comma-separated,
 * displayed as badges). Supports add / remove / reorder.
 *
 * Validation rules (frontend UX guards — not all enforced by backend ValidateFallbackChain,
 *   which only validates model refs):
 *   - Non-empty steps require provider (max 50 chars) and ≥1 model.
 *   - Each model must be in "provider/model" format (max 255 chars).
 *   - Invalid rows surface inline errors; save is blocked in ClientsPage via
 *     the exported `validateFallbackChain` / `hasFallbackChainErrors` helpers.
 *
 * Advisory warnings (non-blocking, frontend-only — not enforced by backend):
 *   - Provider not in allowedProviders list.
 *   - Model not in allowedModels list.
 */

import { ArrowUp, ArrowDown, Plus, X, WarningCircle } from '@phosphor-icons/react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import type { FallbackChainItem } from '@/lib/types'

// ─── Validation ──────────────────────────────────────────────────────────────

const MAX_PROVIDER_LEN = 50
const MAX_MODEL_LEN = 255

export interface FallbackChainStepError {
  provider?: string
  models?: string
}

export function validateFallbackChain(chain: FallbackChainItem[]): FallbackChainStepError[] {
  return chain.map((step) => {
    const errs: FallbackChainStepError = {}

    if (!step.provider.trim()) {
      errs.provider = 'Provider is required'
    } else if (step.provider.trim().length > MAX_PROVIDER_LEN) {
      errs.provider = `Provider must be ≤ ${MAX_PROVIDER_LEN} chars`
    }

    if (step.models.length === 0) {
      errs.models = 'At least one model is required'
    } else {
      const badModels = step.models.filter((m) => {
        if (m.length > MAX_MODEL_LEN) return true
        // Must be "provider/model" format
        const parts = m.split('/')
        return parts.length < 2 || !parts[0].trim() || !parts[1].trim()
      })
      if (badModels.length > 0) {
        errs.models = `Models must be in provider/model format: ${badModels.slice(0, 2).join(', ')}${badModels.length > 2 ? '…' : ''}`
      }
    }

    return errs
  })
}

export function hasFallbackChainErrors(errors: FallbackChainStepError[]): boolean {
  return errors.some((e) => e.provider !== undefined || e.models !== undefined)
}

// ─── Advisory warnings ───────────────────────────────────────────────────────

function providerWarning(provider: string, allowedProviders: string[]): string | null {
  if (!provider.trim() || allowedProviders.length === 0) return null
  if (!allowedProviders.includes(provider.trim())) {
    return `"${provider.trim()}" is not in the allowed providers list`
  }
  return null
}

function modelWarnings(models: string[], allowedModels: string[]): string[] {
  if (allowedModels.length === 0) return []
  return models.filter((m) => !allowedModels.includes(m.trim()))
}

// ─── Component ───────────────────────────────────────────────────────────────

interface Props {
  chain: FallbackChainItem[]
  onChange: (chain: FallbackChainItem[]) => void
  /** Raw text being typed per step (before comma-split). Keyed by step index. */
  rawModels: Record<number, string>
  onRawModelsChange: (raw: Record<number, string>) => void
  allowedProviders?: string[]
  allowedModels?: string[]
  errors: FallbackChainStepError[]
}

export function ClientFallbackChainBuilder({
  chain,
  onChange,
  rawModels,
  onRawModelsChange,
  allowedProviders = [],
  allowedModels = [],
  errors,
}: Props) {
  function addStep() {
    onChange([...chain, { provider: '', models: [] }])
  }

  function removeStep(idx: number) {
    const next = chain.filter((_, i) => i !== idx)
    // Rebuild rawModels without the removed index
    const nextRaw: Record<number, string> = {}
    Object.entries(rawModels).forEach(([k, v]) => {
      const ki = Number(k)
      if (ki < idx) nextRaw[ki] = v
      else if (ki > idx) nextRaw[ki - 1] = v
    })
    onRawModelsChange(nextRaw)
    onChange(next)
  }

  function moveStep(idx: number, direction: -1 | 1) {
    const target = idx + direction
    if (target < 0 || target >= chain.length) return
    const next = [...chain]
    ;[next[idx], next[target]] = [next[target], next[idx]]
    // Swap rawModels too
    const nextRaw = { ...rawModels }
    ;[nextRaw[idx], nextRaw[target]] = [nextRaw[target] ?? '', nextRaw[idx] ?? '']
    onRawModelsChange(nextRaw)
    onChange(next)
  }

  function updateProvider(idx: number, value: string) {
    const next = [...chain]
    // Store the raw typed value so the controlled input doesn't trim on every
    // keystroke. Validation uses .trim(); normalization happens before API save.
    next[idx] = { ...next[idx], provider: value }
    onChange(next)
  }

  function updateModelsRaw(idx: number, raw: string) {
    onRawModelsChange({ ...rawModels, [idx]: raw })
    // Parse immediately so chain state stays in sync
    const parsed = raw
      .split(',')
      .map((m) => m.trim())
      .filter(Boolean)
    const next = [...chain]
    next[idx] = { ...next[idx], models: parsed }
    onChange(next)
  }

  if (chain.length === 0) {
    return (
      <div className="space-y-2">
        <div className="flex items-center justify-between">
          <label className="text-sm font-medium">Fallback Chain</label>
          <Button type="button" size="sm" variant="outline" onClick={addStep}>
            <Plus className="w-3 h-3 mr-1" />
            Add Step
          </Button>
        </div>
        <p className="text-xs text-muted-foreground rounded-md border border-dashed px-3 py-2">
          Using system default chain
        </p>
      </div>
    )
  }

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <label className="text-sm font-medium">Fallback Chain</label>
        <Button type="button" size="sm" variant="outline" onClick={addStep}>
          <Plus className="w-3 h-3 mr-1" />
          Add Step
        </Button>
      </div>

      <div className="space-y-3">
        {chain.map((step, idx) => {
          const stepErr = errors[idx] ?? {}
          const provWarn = providerWarning(step.provider, allowedProviders)
          const modWarnList = modelWarnings(step.models, allowedModels)

          return (
            <div key={idx} className="rounded-md border p-3 space-y-2">
              {/* Row header: index + reorder + remove */}
              <div className="flex items-center gap-1">
                <span className="text-xs text-muted-foreground w-5 text-right flex-shrink-0 font-mono">
                  {idx + 1}.
                </span>
                <div className="flex gap-0.5 ml-auto">
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-6 w-6 p-0"
                    disabled={idx === 0}
                    onClick={() => moveStep(idx, -1)}
                    aria-label="Move step up"
                  >
                    <ArrowUp className="w-3 h-3" />
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-6 w-6 p-0"
                    disabled={idx === chain.length - 1}
                    onClick={() => moveStep(idx, 1)}
                    aria-label="Move step down"
                  >
                    <ArrowDown className="w-3 h-3" />
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-6 w-6 p-0"
                    onClick={() => removeStep(idx)}
                    aria-label="Remove step"
                  >
                    <X className="w-3 h-3 text-destructive" />
                  </Button>
                </div>
              </div>

              {/* Provider input */}
              <div>
                <Input
                  placeholder="Provider (e.g. copilot)"
                  value={step.provider}
                  aria-label={`Step ${idx + 1} provider`}
                  className={stepErr.provider ? 'border-destructive' : ''}
                  onChange={(e) => updateProvider(idx, e.target.value)}
                />
                {stepErr.provider && (
                  <p className="text-xs text-destructive mt-1 flex items-center gap-1">
                    <WarningCircle className="w-3 h-3 flex-shrink-0" />
                    {stepErr.provider}
                  </p>
                )}
                {!stepErr.provider && provWarn && (
                  <p className="text-xs text-amber-600 dark:text-amber-400 mt-1 flex items-center gap-1">
                    <WarningCircle className="w-3 h-3 flex-shrink-0" />
                    {provWarn}
                  </p>
                )}
              </div>

              {/* Models input */}
              <div>
                <Input
                  placeholder="Models — comma-separated, e.g. copilot/gpt-4o, copilot/o3"
                  value={rawModels[idx] ?? step.models.join(', ')}
                  aria-label={`Step ${idx + 1} models`}
                  className={stepErr.models ? 'border-destructive' : ''}
                  onChange={(e) => updateModelsRaw(idx, e.target.value)}
                />
                {stepErr.models && (
                  <p className="text-xs text-destructive mt-1 flex items-center gap-1">
                    <WarningCircle className="w-3 h-3 flex-shrink-0" />
                    {stepErr.models}
                  </p>
                )}
              </div>

              {/* Parsed model badges */}
              {step.models.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {step.models.map((m, i) => {
                    const isOutside = allowedModels.length > 0 && !allowedModels.includes(m.trim())
                    return (
                      <Badge
                        key={`${m}-${i}`}
                        variant={isOutside ? 'outline' : 'secondary'}
                        className={`text-xs font-mono ${isOutside ? 'border-amber-500 text-amber-700 dark:text-amber-400' : ''}`}
                      >
                        {m}
                      </Badge>
                    )
                  })}
                </div>
              )}

              {/* Advisory: models outside allowlist */}
              {modWarnList.length > 0 && !stepErr.models && (
                <p className="text-xs text-amber-600 dark:text-amber-400 flex items-center gap-1">
                  <WarningCircle className="w-3 h-3 flex-shrink-0" />
                  {modWarnList.length === 1
                    ? `"${modWarnList[0]}" is not in the allowed models list`
                    : `${modWarnList.length} models are not in the allowed models list`}
                </p>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}
