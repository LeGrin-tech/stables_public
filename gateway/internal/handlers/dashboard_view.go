package handlers

// dashboardJS is the inline <script> block for the dashboard shell.
// It is combined with dashboardHTML (from dashboard_html.go) to form the
// complete page.
const dashboardJS = `    <script>
      const keyInput = document.getElementById('admin-key');
      const loadButton = document.getElementById('load-clients');
      const rangeFrom = document.getElementById('range-from');
      const rangeTo = document.getElementById('range-to');
      const status = document.getElementById('status');
      const detailStatus = document.getElementById('detail-status');
      const error = document.getElementById('error');
      const rows = document.getElementById('client-rows');
      const detailSummary = document.getElementById('detail-summary');
      const providerRows = document.getElementById('provider-rows');
      const detailProviderRows = document.getElementById('detail-provider-rows');
      const requestRows = document.getElementById('request-rows');
      const detailPaidUnpaid = document.getElementById('detail-paid-unpaid');
      const detailTokenUsage = document.getElementById('detail-token-usage');
      const overviewTotalClients = document.getElementById('overview-total-clients');
      const overviewTotalRequests = document.getElementById('overview-total-requests');
      const overviewPaidUnpaid = document.getElementById('overview-paid-unpaid');
      const overviewTotalTokens = document.getElementById('overview-total-tokens');
      const savedKey = window.localStorage.getItem('llm-router-dashboard-admin-key');
      if (savedKey) keyInput.value = savedKey;

      function buildDashboardQuery() {
        const searchParams = new URLSearchParams();
        if (rangeFrom.value) searchParams.set('from', new Date(rangeFrom.value).toISOString());
        if (rangeTo.value) searchParams.set('to', new Date(rangeTo.value).toISOString());
        const query = searchParams.toString();
        return query ? '?' + query : '';
      }

      function resetClientDetail() {
        detailStatus.textContent = 'No client detail loaded.';
        detailSummary.innerHTML = '';
        detailPaidUnpaid.innerHTML = 'No client detail loaded.';
        detailTokenUsage.innerHTML = 'No client detail loaded.';
        detailProviderRows.innerHTML = '<tr><td colspan="3" class="muted">No client detail loaded.</td></tr>';
        requestRows.innerHTML = '<tr><td colspan="5" class="muted">No requests found for current filter.</td></tr>';
      }

      function resetProviderStatus() {
        providerRows.innerHTML = '<tr><td colspan="4" class="muted">No providers found for current filter.</td></tr>';
      }

      function renderBarRow(label, value, maxValue) {
        const safeMax = maxValue > 0 ? maxValue : 1;
        const width = Math.max(4, Math.round((value / safeMax) * 100));
        return '<div class="bar-row">' +
          '<div class="muted">' + label + '</div>' +
          '<div class="bar-track"><div class="bar-fill" style="width:' + width + '%"></div></div>' +
          '<div>' + value + '</div>' +
        '</div>';
      }

      async function loadClientDetail(client) {
        const adminKey = keyInput.value.trim();
        detailStatus.textContent = 'Loading client detail for ' + client.name + '...';
        const response = await fetch('/dashboard/api/clients/' + client.id + '/usage' + buildDashboardQuery(), {
          headers: { Authorization: 'Bearer ' + adminKey },
        });
        if (!response.ok) {
          resetClientDetail();
          detailStatus.textContent = 'Failed to load client detail.';
          return;
        }

        const payload = await response.json();
        const summary = payload.summary || {};
        detailStatus.textContent = client.name + ' · ' + client.id;
        detailSummary.innerHTML = [
          ['Requests', summary.total_requests || 0],
          ['Paid', summary.paid_requests || 0],
          ['Unpaid', summary.unpaid_requests || 0],
          ['Tokens', (summary.total_tokens_in || 0) + (summary.total_tokens_out || 0)],
        ].map(([label, value]) => '<div class="detail-card"><div class="detail-label">' + label + '</div><div class="detail-value">' + value + '</div></div>').join('');
        const maxPaidUnpaid = Math.max(summary.paid_requests || 0, summary.unpaid_requests || 0);
        detailPaidUnpaid.innerHTML = [
          renderBarRow('Paid', summary.paid_requests || 0, maxPaidUnpaid),
          renderBarRow('Unpaid', summary.unpaid_requests || 0, maxPaidUnpaid),
        ].join('');
        const maxTokens = Math.max(summary.total_tokens_in || 0, summary.total_tokens_out || 0);
        detailTokenUsage.innerHTML = [
          renderBarRow('Input', summary.total_tokens_in || 0, maxTokens),
          renderBarRow('Output', summary.total_tokens_out || 0, maxTokens),
        ].join('');

        const providerBreakdown = payload.provider_breakdown || [];
        detailProviderRows.innerHTML = providerBreakdown.length
          ? providerBreakdown.map((row) => '<tr><td>' + row.provider + '</td><td>' + row.request_count + '</td><td>$' + Number(row.cost_usd || 0).toFixed(4) + '</td></tr>').join('')
          : '<tr><td colspan="3" class="muted">No provider data.</td></tr>';

        const recentRequests = payload.recent_requests || [];
        requestRows.innerHTML = recentRequests.length
          ? recentRequests.map((row) => {
            const statusText = row.error_message ? 'error' : 'ok';
            const timestamp = row.created_at ? new Date(row.created_at).toLocaleString() : '—';
            const latency = row.latency_ms ? row.latency_ms + ' ms' : '0 ms';
            return '<tr><td>' + timestamp + '</td><td>' + (row.model_actual || row.model_requested || 'unknown') + '</td><td>' + row.provider_used + '</td><td>' + statusText + '</td><td>' + latency + '</td></tr>';
          }).join('')
          : '<tr><td colspan="5" class="muted">No recent requests.</td></tr>';
      }

      loadButton.addEventListener('click', async () => {
        const adminKey = keyInput.value.trim();
        error.textContent = '';
        if (!adminKey) {
          error.textContent = 'Admin API key is required.';
          resetClientDetail();
          resetProviderStatus();
          return;
        }
        window.localStorage.setItem('llm-router-dashboard-admin-key', adminKey);
        status.textContent = 'Loading clients...';
        resetClientDetail();
        resetProviderStatus();

        const response = await fetch('/dashboard/api/clients' + buildDashboardQuery(), {
          headers: { Authorization: 'Bearer ' + adminKey },
        });
        if (!response.ok) {
          status.textContent = 'Load failed.';
          error.textContent = 'Dashboard API returned ' + response.status + '.';
          resetClientDetail();
          resetProviderStatus();
          return;
        }

        const clients = await response.json();
        const totals = clients.reduce((acc, entry) => {
          const summary = entry.summary || {};
          acc.requests += summary.total_requests || 0;
          acc.paid += summary.paid_requests || 0;
          acc.unpaid += summary.unpaid_requests || 0;
          acc.tokens += (summary.total_tokens_in || 0) + (summary.total_tokens_out || 0);
          return acc;
        }, { requests: 0, paid: 0, unpaid: 0, tokens: 0 });
        overviewTotalClients.textContent = String(clients.length);
        overviewTotalRequests.textContent = String(totals.requests);
        overviewPaidUnpaid.textContent = String(totals.paid) + ' / ' + String(totals.unpaid);
        overviewTotalTokens.textContent = String(totals.tokens);
        status.textContent = 'Loaded ' + clients.length + ' clients.';
        if (!clients.length) {
          rows.innerHTML = '<tr><td colspan="6" class="muted">No clients found.</td></tr>';
          resetProviderStatus();
          return;
        }

        const providerResponse = await fetch('/admin/providers', {
          headers: { Authorization: 'Bearer ' + adminKey },
        });
        if (providerResponse.ok) {
          const providers = await providerResponse.json();
          providerRows.innerHTML = providers.length
            ? providers.map((provider) => '<tr>' +
                '<td>' + provider.name + '</td>' +
                '<td><span class="pill">' + provider.health + '</span></td>' +
                '<td>' + (provider.disabled ? 'yes' : 'no') + '</td>' +
                '<td>' + (provider.has_quota ? 'available' : 'exhausted') + '</td>' +
              '</tr>').join('')
            : '<tr><td colspan="4" class="muted">No providers found for current filter.</td></tr>';
        } else {
          resetProviderStatus();
        }

        rows.innerHTML = clients.map(({ client, summary }) => {
          const active = client.is_active ? 'active' : 'inactive';
          const tokens = (summary.total_tokens_in || 0) + (summary.total_tokens_out || 0);
          return '<tr>' +
            '<td><button class="link client-link" data-client-id="' + client.id + '"><strong>' + client.name + '</strong></button><div class="muted">' + client.id + '</div></td>' +
            '<td>' + active + '</td>' +
            '<td>' + (summary.total_requests || 0) + '</td>' +
            '<td>' + (summary.paid_requests || 0) + '</td>' +
            '<td>' + (summary.unpaid_requests || 0) + '</td>' +
            '<td>' + tokens + '</td>' +
          '</tr>';
        }).join('');

        document.querySelectorAll('.client-link').forEach((button) => {
          button.addEventListener('click', () => {
            const client = clients.find(({ client }) => client.id === button.dataset.clientId)?.client;
            if (client) loadClientDetail(client);
          });
        });
      });
    </script>
  </body>
</html>
`
