import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ArrowUp, ArrowDown } from '@phosphor-icons/react'
import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'

interface MetricCardProps {
  title: string
  value: string | number
  subtitle?: string
  trend?: 'up' | 'down'
  trendValue?: string
  loading?: boolean
  variant?: 'default' | 'success' | 'warning' | 'error'
}

export function MetricCard({
  title,
  value,
  subtitle,
  trend,
  trendValue,
  loading,
  variant = 'default',
}: MetricCardProps) {
  const variants = {
    default: 'border-border',
    success: 'border-success/30',
    warning: 'border-warning/30',
    error: 'border-destructive/30',
  }

  if (loading) {
    return (
      <Card className="border-border">
        <CardHeader className="pb-3">
          <Skeleton className="h-4 w-24" />
        </CardHeader>
        <CardContent>
          <Skeleton className="h-10 w-32 mb-2" />
          <Skeleton className="h-3 w-20" />
        </CardContent>
      </Card>
    )
  }

  return (
    <Card className={cn('border', variants[variant])}>
      <CardHeader className="pb-3">
        <CardTitle className="text-sm font-medium text-muted-foreground uppercase tracking-wider">
          {title}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <div className="text-3xl font-bold font-mono tracking-tight">{value}</div>
        {subtitle && (
          <div className="flex items-center gap-2 mt-2">
            <p className="text-sm text-muted-foreground">{subtitle}</p>
            {trend && trendValue && (
              <div className={cn(
                'flex items-center gap-1 text-xs font-medium',
                trend === 'up' ? 'text-destructive' : 'text-success'
              )}>
                {trend === 'up' ? (
                  <ArrowUp size={14} weight="bold" />
                ) : (
                  <ArrowDown size={14} weight="bold" />
                )}
                {trendValue}
              </div>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
