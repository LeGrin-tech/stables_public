package handlers

// dashboardHTML is the dashboard shell up to (but not including) the <script>
// tag. It is combined with dashboardJS (from dashboard_view.go) to form the
// complete dashboardIndexHTML.
const dashboardHTML = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>LLM Router Dashboard</title>
    <style>
      body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; margin: 0; background: #0f172a; color: #e2e8f0; }
      main { max-width: 960px; margin: 0 auto; padding: 32px 20px 64px; }
      h1 { margin-bottom: 8px; }
      p { color: #94a3b8; }
      .panel { background: #111827; border: 1px solid #1f2937; border-radius: 12px; padding: 16px; margin-top: 20px; }
      .row { display: flex; gap: 12px; flex-wrap: wrap; align-items: center; }
      input { flex: 1; min-width: 240px; padding: 10px 12px; border-radius: 8px; border: 1px solid #334155; background: #020617; color: #e2e8f0; }
      button { padding: 10px 14px; border-radius: 8px; border: 0; background: #2563eb; color: white; cursor: pointer; }
      table { width: 100%; border-collapse: collapse; margin-top: 16px; }
      th, td { text-align: left; padding: 10px 8px; border-bottom: 1px solid #1f2937; }
      th { color: #94a3b8; font-size: 12px; text-transform: uppercase; }
      .muted { color: #94a3b8; }
      .error { color: #fca5a5; margin-top: 12px; }
      .link { background: none; border: 0; color: #93c5fd; padding: 0; font: inherit; cursor: pointer; }
      .link:hover { text-decoration: underline; }
      .detail-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 12px; margin: 16px 0; }
      .detail-card { background: #020617; border: 1px solid #1f2937; border-radius: 10px; padding: 12px; }
      .detail-label { color: #94a3b8; font-size: 12px; margin-bottom: 6px; }
      .detail-value { font-size: 20px; }
      .stats-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: 12px; margin: 16px 0; }
      .pill { display: inline-block; padding: 2px 8px; border-radius: 999px; background: #1e293b; color: #cbd5e1; font-size: 12px; }
      .chart-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 12px; margin: 16px 0; }
      .bar-row { display: grid; grid-template-columns: 64px 1fr 64px; gap: 8px; align-items: center; margin-bottom: 8px; }
      .bar-track { background: #1e293b; border-radius: 999px; overflow: hidden; height: 10px; }
      .bar-fill { background: #3b82f6; height: 100%; }
    </style>
  </head>
  <body>
    <main>
      <h1>LLM Router Dashboard</h1>
      <p>Overview slice: enter an admin API key to load per-client usage from <code>/dashboard/api/clients</code>.</p>

      <section class="panel">
        <div class="stats-grid">
          <div class="detail-card"><div class="detail-label">Total clients</div><div id="overview-total-clients" class="detail-value">0</div></div>
          <div class="detail-card"><div class="detail-label">Total requests</div><div id="overview-total-requests" class="detail-value">0</div></div>
          <div class="detail-card"><div class="detail-label">Paid vs unpaid</div><div id="overview-paid-unpaid" class="detail-value">0 / 0</div></div>
          <div class="detail-card"><div class="detail-label">Total tokens</div><div id="overview-total-tokens" class="detail-value">0</div></div>
        </div>
        <div class="row">
          <input id="admin-key" type="password" placeholder="Admin API key" />
          <input id="range-from" type="datetime-local" aria-label="From" />
          <input id="range-to" type="datetime-local" aria-label="To" />
          <button id="load-clients" type="button">Load clients</button>
        </div>
        <div id="status" class="muted">No data loaded yet.</div>
        <div id="error" class="error"></div>
        <table>
          <thead>
            <tr>
              <th>Client</th>
              <th>Status</th>
              <th>Requests</th>
              <th>Paid</th>
              <th>Unpaid</th>
              <th>Tokens</th>
            </tr>
          </thead>
          <tbody id="client-rows">
            <tr><td colspan="6" class="muted">Load clients to populate the overview.</td></tr>
          </tbody>
        </table>
      </section>

      <section class="panel">
        <h2>Provider status</h2>
        <table>
          <thead>
            <tr><th>Provider</th><th>Health</th><th>Disabled</th><th>Quota</th></tr>
          </thead>
          <tbody id="provider-rows">
            <tr><td colspan="4" class="muted">Load clients to populate provider state.</td></tr>
          </tbody>
        </table>
      </section>

      <section class="panel">
        <h2>Client detail</h2>
        <div id="detail-status" class="muted">No client detail loaded.</div>
        <div id="detail-summary" class="detail-grid"></div>
        <div class="chart-grid">
          <div>
            <h3>Paid vs unpaid</h3>
            <div id="detail-paid-unpaid" class="muted">No client detail loaded.</div>
          </div>
          <div>
            <h3>Token usage</h3>
            <div id="detail-token-usage" class="muted">No client detail loaded.</div>
          </div>
        </div>
        <div class="row">
          <div style="flex:1; min-width:260px;">
            <h3>Provider breakdown</h3>
            <table>
              <thead>
                <tr><th>Provider</th><th>Requests</th><th>Cost</th></tr>
              </thead>
              <tbody id="detail-provider-rows">
                <tr><td colspan="3" class="muted">No client selected.</td></tr>
              </tbody>
            </table>
          </div>
          <div style="flex:1; min-width:320px;">
            <h3>Recent requests</h3>
            <table>
              <thead>
                <tr><th>Timestamp</th><th>Model</th><th>Provider</th><th>Status</th><th>Latency</th></tr>
              </thead>
              <tbody id="request-rows">
                <tr><td colspan="5" class="muted">No requests found for current filter.</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>
    </main>

`

// dashboardIndexHTML combines the shell HTML and the inline JavaScript into
// the complete page served by DashboardHandler.Index.
const dashboardIndexHTML = dashboardHTML + dashboardJS + `  </body>\n</html>\n`
