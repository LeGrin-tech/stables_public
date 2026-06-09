import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Toaster } from '@/components/ui/sonner'
import { OverviewPage } from '@/pages/OverviewPage'
import { RequestsPage } from '@/pages/RequestsPage'
import { ClientsPage } from '@/pages/ClientsPage'
import { ProvidersPage } from '@/pages/ProvidersPage'
import { RoutingCachePage } from '@/pages/RoutingCachePage'
import { ErrorsPage } from '@/pages/ErrorsPage'
import { SmartPage } from '@/pages/SmartPage'
import { ObservabilityPage } from '@/pages/ObservabilityPage'
import { AnalyticsPage } from '@/pages/AnalyticsPage'
import { House, ListBullets, Users, Cloud, ArrowsClockwise, Warning, Lightning, Eye, Gear, Circle, WarningCircle, ChartLine } from '@phosphor-icons/react'
import { cn } from '@/lib/utils'
import { setAdminKey, clearAdminKey } from '@/lib/api'

// SECTION: Types
type Page = 'overview' | 'requests' | 'clients' | 'providers' | 'routing' | 'errors' | 'smart' | 'observability' | 'analytics'

type NavItem = {
  id: Page
  label: string
  icon: typeof House
  description: string
  groupBefore?: boolean
}

// SECTION: Static data — defined outside component to avoid recreation on every render
const NAV_ITEMS: NavItem[] = [
  { id: 'overview', label: 'Overview', icon: House, description: 'Request volume, cost, and health summary' },
  { id: 'requests', label: 'Requests', icon: ListBullets, description: 'Browse and filter individual requests' },
  { id: 'clients', label: 'Clients', icon: Users, description: 'Manage client profiles and API keys' },
  { id: 'providers', label: 'Providers', icon: Cloud, description: 'Provider health and enable/disable controls' },
  { id: 'smart', label: 'Smart', icon: Lightning, description: 'AI routing strategies and cost optimisation' },
  { id: 'observability', label: 'Observability', icon: Eye, description: 'Provider capability and latency breakdown' },
  { id: 'analytics', label: 'Analytics', icon: ChartLine, description: 'Latency percentiles, error taxonomy, fallback cascade, cost heatmap' },
  { id: 'errors', label: 'Errors', icon: Warning, description: 'Error log, types, and recent failures', groupBefore: true },
  { id: 'routing', label: 'Routing & Cache', icon: ArrowsClockwise, description: 'Fallback chain analytics and cache stats' },
]

// SECTION: Page component lookup — single render point for all pages
const PAGE_COMPONENTS: Record<Page, React.ComponentType<{ refreshKey: number }>> = {
  overview: OverviewPage,
  requests: RequestsPage,
  clients: ClientsPage,
  providers: ProvidersPage,
  smart: SmartPage,
  observability: ObservabilityPage,
  analytics: AnalyticsPage,
  errors: ErrorsPage,
  routing: RoutingCachePage,
}

// SECTION: Sub-components

function AuthGuidanceBanner({ onDismiss }: { onDismiss: () => void }) {
  return (
    <div className="bg-destructive/10 border-b border-destructive/20 px-6 py-3 flex items-center justify-between gap-4">
      <div className="flex items-center gap-3">
        <WarningCircle size={16} className="text-destructive flex-shrink-0" />
        <p className="text-sm text-destructive">
          <strong>No admin key configured.</strong>{' '}
          <span className="text-destructive/80">
            Click the gear icon below and enter your{' '}
            <code className="font-mono text-xs bg-destructive/10 px-1 rounded">STABLES_ADMIN_KEY</code>{' '}
            value to enable live data.
          </span>
        </p>
      </div>
      <button onClick={onDismiss} className="text-xs text-muted-foreground hover:text-foreground flex-shrink-0 px-2">
        Dismiss
      </button>
    </div>
  )
}

function StatusDot({ authorized }: { authorized: boolean }) {
  return (
    <Circle
      size={8}
      weight="fill"
      className={authorized ? 'text-green-500' : 'text-red-500'}
    />
  )
}

function App() {
  const [currentPage, setCurrentPage] = useState<Page>('overview')
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [draftKey, setDraftKey] = useState('')
  const [dismissedBanner, setDismissedBanner] = useState(false)
  const [refreshKey, setRefreshKey] = useState(0)

  // Auth state: reactive to localStorage changes only. Build-time env is intentionally
  // NOT consulted — baking an admin key into the bundle leaks it to anyone with the JS.
  const hasKey = !!localStorage.getItem('stables_admin_key')
  const activePageKey = `${currentPage}:${refreshKey}:${hasKey ? 'authorized' : 'unauthorized'}`

  const handleSaveKey = () => {
    setAdminKey(draftKey.trim())
    setDraftKey('')
    setSettingsOpen(false)
    setDismissedBanner(true)
    setRefreshKey(k => k + 1)
    toast.success('Admin key saved')
  }

  const handleClearKey = () => {
    clearAdminKey()
    setDraftKey('')
    setSettingsOpen(false)
    setDismissedBanner(false)
    setRefreshKey(k => k + 1)
    toast.info('Admin key cleared')
  }

  const PageComponent = PAGE_COMPONENTS[currentPage]

  useEffect(() => {
    function handleNavigate(event: Event) {
      const page = (event as CustomEvent<Page>).detail
      if (page && page in PAGE_COMPONENTS) setCurrentPage(page)
    }
    window.addEventListener('stables:navigate', handleNavigate)
    return () => window.removeEventListener('stables:navigate', handleNavigate)
  }, [])

  return (
    <div className="flex h-screen bg-background">
      {/* SECTION: Sidebar */}
      <aside className="w-64 border-r border-border bg-card flex flex-col">
        <div className="p-6 border-b border-border">
          <h1 className="text-xl font-bold tracking-tight">Stables</h1>
          <p className="text-xs text-muted-foreground mt-1">Operations Dashboard</p>
        </div>

        <nav className="flex-1 p-4 space-y-1">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon
            const isActive = currentPage === item.id
            return (
              <div key={item.id}>
                {item.groupBefore && (
                  <div className="flex items-center gap-2 my-2">
                    <div className="flex-1 h-px bg-border" />
                    <span className="text-[10px] uppercase tracking-wider text-muted-foreground font-medium">Ops</span>
                    <div className="flex-1 h-px bg-border" />
                  </div>
                )}
                <button
                  onClick={() => setCurrentPage(item.id)}
                  title={item.description}
                  className={cn(
                    'w-full flex items-center gap-3 px-3 py-2 rounded-md text-sm font-medium transition-colors',
                    isActive
                      ? 'bg-primary text-primary-foreground'
                      : 'text-muted-foreground hover:bg-secondary hover:text-foreground'
                  )}
                >
                  <Icon size={20} weight={isActive ? 'fill' : 'regular'} />
                  {item.label}
                </button>
              </div>
            )
          })}
        </nav>

        <div className="border-t border-border">
          {settingsOpen && (
            <div className="p-4 space-y-2 border-b border-border">
              <p className="text-xs font-medium text-foreground">Admin Key</p>
              <p className="text-[10px] text-muted-foreground leading-relaxed">
                Found in the stables server config or environment variable{' '}
                <code className="font-mono bg-muted px-1 rounded">STABLES_ADMIN_KEY</code>.
              </p>
              <input
                type="password"
                value={draftKey}
                onChange={(e) => setDraftKey(e.target.value)}
                placeholder="Enter admin key…"
                className="w-full text-xs rounded-md border border-input bg-background px-2 py-1.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring"
              />
              <div className="flex gap-2">
                <button
                  onClick={handleSaveKey}
                  className="flex-1 text-xs rounded-md bg-primary text-primary-foreground px-2 py-1.5 hover:opacity-90 transition-opacity"
                >
                  Save
                </button>
                <button
                  onClick={handleClearKey}
                  className="text-xs rounded-md border border-border px-2 py-1.5 text-muted-foreground hover:text-foreground hover:bg-secondary transition-colors"
                >
                  Clear
                </button>
              </div>
            </div>
          )}
          <div className="p-4 flex items-center justify-between">
            <div className="text-xs text-muted-foreground font-mono">v1.0.0</div>
            <button
              onClick={() => setSettingsOpen(o => !o)}
              title="Admin key settings"
              className="flex items-center gap-1.5 text-muted-foreground hover:text-foreground transition-colors"
            >
              <StatusDot authorized={hasKey} />
              <Gear size={16} weight={settingsOpen ? 'fill' : 'regular'} />
            </button>
          </div>
        </div>
      </aside>

      {/* SECTION: Main content */}
      <main className="flex-1 overflow-y-auto">
        {!hasKey && !dismissedBanner && <AuthGuidanceBanner onDismiss={() => setDismissedBanner(true)} />}
        <PageComponent key={activePageKey} refreshKey={refreshKey} />
      </main>

      <Toaster />
    </div>
  )
}

export default App
