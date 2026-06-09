import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

interface StatusBadgeProps {
  status: string
  className?: string
}

export function StatusBadge({ status, className }: StatusBadgeProps) {
  const normalized = status.toLowerCase()
  
  const variants: Record<string, { color: string; label: string }> = {
    success: { color: 'bg-success/10 text-success border-success/20', label: 'Success' },
    error: { color: 'bg-destructive/10 text-destructive border-destructive/20', label: 'Error' },
    pending: { color: 'bg-warning/10 text-warning border-warning/20', label: 'Pending' },
    cached: { color: 'bg-info/10 text-info border-info/20', label: 'Cached' },
    fallback: { color: 'bg-accent/10 text-accent border-accent/20', label: 'Fallback' },
  }

  const variant = variants[normalized] || { 
    color: 'bg-muted text-muted-foreground border-border', 
    label: status 
  }

  return (
    <Badge 
      variant="outline" 
      className={cn(variant.color, 'font-mono text-xs', className)}
    >
      {variant.label}
    </Badge>
  )
}

interface LatencyBadgeProps {
  latencyMs: number
  className?: string
}

export function LatencyBadge({ latencyMs, className }: LatencyBadgeProps) {
  let color = 'bg-success/10 text-success border-success/20'
  
  if (latencyMs > 5000) {
    color = 'bg-destructive/10 text-destructive border-destructive/20'
  } else if (latencyMs > 1000) {
    color = 'bg-warning/10 text-warning border-warning/20'
  }

  const seconds = (latencyMs / 1000).toFixed(2)

  return (
    <Badge 
      variant="outline" 
      className={cn(color, 'font-mono text-xs', className)}
    >
      {seconds}s
    </Badge>
  )
}

interface StatusDotProps {
  status: 'healthy' | 'degraded' | 'down'
  pulse?: boolean
  className?: string
}

export function StatusDot({ status, pulse = false, className }: StatusDotProps) {
  const colors = {
    healthy: 'bg-success',
    degraded: 'bg-warning',
    down: 'bg-destructive',
  }

  return (
    <div className={cn('relative', className)}>
      <div 
        className={cn(
          'w-2 h-2 rounded-full',
          colors[status],
          pulse && 'animate-[pulse-dot_2s_ease-in-out_infinite]'
        )}
      />
    </div>
  )
}
