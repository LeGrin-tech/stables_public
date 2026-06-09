import { useState, useEffect } from 'react'
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Skeleton } from '@/components/ui/skeleton'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'
import type { MetricsOverview, Request, RequestsResponse, RequestDetail } from '@/lib/types'
import { WarningCircle, XCircle, Warning, CaretRight } from '@phosphor-icons/react'
import { toast } from 'sonner'
import { RequestTable } from '@/components/requests/RequestTable'
import { RequestDetailDialog } from '@/components/requests/RequestDetailDialog'

interface ErrorsPageProps { refreshKey?: number }
export function ErrorsPage({ refreshKey }: ErrorsPageProps) {
  const [overview, setOverview] = useState<MetricsOverview | null>(null)
  const [errorRequests, setErrorRequests] = useState<RequestsResponse | null>(null)
  const [selectedRequest, setSelectedRequest] = useState<RequestDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadingRequests, setLoadingRequests] = useState(false)
  const [loadingDetail, setLoadingDetail] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [requestsError, setRequestsError] = useState<string | null>(null)
  const [period, setPeriod] = useState('24h')
  const [selectedErrorType, setSelectedErrorType] = useState<string>('')

  useEffect(() => {
    async function loadData() {
      try {
        setLoading(true)
        setError(null)
        const overviewData = await api.metrics.overview(period)
        setOverview(overviewData)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load error data')
      } finally {
        setLoading(false)
      }
    }
    loadData()
  }, [period, refreshKey])

  useEffect(() => {
    async function loadErrorRequests() {
      try {
        setLoadingRequests(true)
        setRequestsError(null)
        const requestsData = await api.metrics.requests({
          period,
          status: 'error',
          limit: 100,
          offset: 0,
        })
        setErrorRequests(requestsData)
      } catch (err) {
        setErrorRequests(null)
        setRequestsError(err instanceof Error ? err.message : 'Failed to load error requests')
      } finally {
        setLoadingRequests(false)
      }
    }
    loadErrorRequests()
  }, [period, refreshKey])

  async function handleRequestClick(request: Request) {
    try {
      setLoadingDetail(true)
      const detail = await api.metrics.request(request.request_id, request.id)
      setSelectedRequest(detail)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load request details')
    } finally {
      setLoadingDetail(false)
    }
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

  const errorRate = overview && overview.request_count > 0
    ? (overview.error_count / overview.request_count) * 100
    : 0

  const visibleErrorRequests = (errorRequests?.items ?? [])
    .filter(req => !selectedErrorType || req.error_type === selectedErrorType)
    .slice(0, 50)

  return (
    <div className="p-8 space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold tracking-tight">Errors</h1>
          <p className="text-muted-foreground mt-1">Error analysis and debugging</p>
        </div>
        <Select value={period} onValueChange={setPeriod}>
          <SelectTrigger className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="1h">Last hour</SelectItem>
            <SelectItem value="24h">Last 24 hours</SelectItem>
            <SelectItem value="7d">Last 7 days</SelectItem>
            <SelectItem value="30d">Last 30 days</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div className="grid gap-6 md:grid-cols-3">
        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm font-medium text-muted-foreground uppercase tracking-wider">
              Total Errors
            </CardTitle>
          </CardHeader>
          <CardContent>
            {loading ? (
              <>
                <Skeleton className="h-10 w-32 mb-2" />
                <Skeleton className="h-3 w-20" />
              </>
            ) : (
              <>
                <div className="text-3xl font-bold font-mono tracking-tight">
                  {overview?.error_count.toLocaleString() ?? '0'}
                </div>
                <p className="text-sm text-muted-foreground mt-2">
                  in {period}
                </p>
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm font-medium text-muted-foreground uppercase tracking-wider">
              Error Rate
            </CardTitle>
          </CardHeader>
          <CardContent>
            {loading ? (
              <>
                <Skeleton className="h-10 w-32 mb-2" />
                <Skeleton className="h-3 w-20" />
              </>
            ) : (
              <>
                <div className={cn(
                  "text-3xl font-bold font-mono tracking-tight",
                  errorRate > 10 ? "text-destructive" : errorRate > 5 ? "text-warning" : ""
                )}>
                  {errorRate.toFixed(2)}%
                </div>
                <p className="text-sm text-muted-foreground mt-2">
                  of {overview?.request_count.toLocaleString() ?? '0'} requests
                </p>
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm font-medium text-muted-foreground uppercase tracking-wider">
              Unique Error Types
            </CardTitle>
          </CardHeader>
          <CardContent>
            {loading ? (
              <>
                <Skeleton className="h-10 w-32 mb-2" />
                <Skeleton className="h-3 w-20" />
              </>
            ) : (
              <>
                <div className="text-3xl font-bold font-mono tracking-tight">
                  {overview?.error_types.length ?? 0}
                </div>
                <p className="text-sm text-muted-foreground mt-2">
                  distinct error categories
                </p>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      {errorRate > 10 && (
        <Alert variant="destructive">
          <XCircle className="h-4 w-4" />
          <AlertDescription>
            Error rate exceeds 10% - immediate investigation recommended
          </AlertDescription>
        </Alert>
      )}

      {errorRate > 5 && errorRate <= 10 && (
        <Alert>
          <Warning className="h-4 w-4" />
          <AlertDescription>
            Error rate is elevated - monitor provider health and review recent changes
          </AlertDescription>
        </Alert>
      )}

      <Card>
        <CardHeader>
          <CardTitle>Error Types</CardTitle>
          <CardDescription>
            Grouped error summaries by error type
          </CardDescription>
        </CardHeader>
        <CardContent>
          {loading ? (
            <div className="space-y-3">
              {[1, 2, 3].map((i) => (
                <div key={i} className="flex items-center justify-between">
                  <Skeleton className="h-4 w-48" />
                  <Skeleton className="h-4 w-16" />
                </div>
              ))}
            </div>
          ) : overview && overview.error_types.length > 0 ? (
            <div className="space-y-3">
              {overview.error_types.map((errorType, idx) => {
                const percentage = overview.error_count > 0
                  ? (errorType.error_count / overview.error_count) * 100
                  : 0
                const isSelected = selectedErrorType === errorType.error_type

                return (
                  <div
                    key={idx}
                    className={cn(
                      "flex items-center justify-between p-3 rounded-lg border transition-all cursor-pointer hover:border-primary/50",
                      isSelected ? "border-primary bg-primary/5" : "border-border"
                    )}
                    onClick={() => setSelectedErrorType(isSelected ? '' : errorType.error_type)}
                  >
                    <div className="flex items-center gap-3 flex-1">
                      <div className="flex-shrink-0">
                        <XCircle className="h-5 w-5 text-destructive" />
                      </div>
                      <div className="flex-1 min-w-0">
                        <div className="flex items-center gap-2 mb-1">
                          <span className="font-medium text-sm">{errorType.error_type}</span>
                          <Badge variant="destructive" className="text-xs">
                            {errorType.error_count.toLocaleString()}
                          </Badge>
                        </div>
                        <div className="text-xs text-muted-foreground">
                          {percentage.toFixed(1)}% of all errors
                        </div>
                      </div>
                      <CaretRight 
                        className={cn(
                          "h-5 w-5 text-muted-foreground transition-transform",
                          isSelected && "rotate-90"
                        )} 
                      />
                    </div>
                  </div>
                )
              })}
            </div>
          ) : (
            <div className="flex flex-col items-center justify-center py-12 text-center">
              <XCircle className="h-12 w-12 text-muted-foreground mb-4" />
              <p className="text-sm font-medium">No Errors</p>
              <p className="text-xs text-muted-foreground mt-1">
                All requests completed successfully
              </p>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Recent Error Requests</CardTitle>
          <CardDescription>
            {selectedErrorType
              ? `Showing requests with error type: ${selectedErrorType}`
              : 'All failed requests in the selected period'
            }
          </CardDescription>
        </CardHeader>
        <CardContent>
          {requestsError && (
            <Alert variant="destructive" className="mb-4">
              <WarningCircle className="h-4 w-4" />
              <AlertDescription>{requestsError}</AlertDescription>
            </Alert>
          )}
          {loadingRequests ? (
            <RequestTable requests={[]} loading onRequestOpen={handleRequestClick} />
          ) : visibleErrorRequests.length > 0 ? (
            <RequestTable requests={visibleErrorRequests} onRequestOpen={handleRequestClick} />
          ) : requestsError ? (
            <div className="flex flex-col items-center justify-center py-12 text-center">
              <WarningCircle className="h-12 w-12 text-destructive mb-4" />
              <p className="text-sm font-medium">Request Data Unavailable</p>
              <p className="text-xs text-muted-foreground mt-1">
                Failed to load recent error requests for the selected period.
              </p>
            </div>
          ) : (
            <div className="flex flex-col items-center justify-center py-12 text-center">
              <XCircle className="h-12 w-12 text-muted-foreground mb-4" />
              <p className="text-sm font-medium">No Error Requests</p>
              <p className="text-xs text-muted-foreground mt-1">
                {selectedErrorType
                  ? `No requests found with error type: ${selectedErrorType}`
                  : 'No failed requests in the selected period'
                }
              </p>
            </div>
          )}
        </CardContent>
      </Card>

      <RequestDetailDialog request={selectedRequest} loading={loadingDetail} onOpenChange={() => setSelectedRequest(null)} />
    </div>
  )
}
