export default {
  nav: {
    upstreamBilling: 'Upstream Billing Audit'
  },
  adminUpstreamBilling: {
    timing: { title: 'Disconnect receipt v{v}', start: 'Gateway ingress', first: 'First content written', last: 'Last content written', observed: 'Disconnect observed', firstWait: 'First wait / limit', maxGap: 'Longest gap / limit' },
    proof: {
      title: 'Request evidence', identifiers: 'Request identifiers', settlement: 'Site billing', metering: 'Metered usage',
      pricing: 'Usage record #{id} · Costs before multiplier and waiver', multiplier: 'Site rate multiplier',
      search: 'Site or upstream request ID', delivered: 'Output tokens confirmed written by gateway',
      source: 'Metering comes from gateway records. Charges come from matched site usage records. A dash means evidence is unavailable. Gateway writes and client receipt are verified separately.',
      selectMatching: 'Select all {count} matching records'
    },
    views: { accounts: 'Daily accounts', anomalies: 'Request anomalies' },
    loadFailed: 'Could not load data. Refresh to try again.',
    title: 'Upstream Billing Audit',
    site: {
      gross: 'Site charge before waivers (customer side)', waived: 'Site amount waived (customer side)', charged: 'Site billed amount (customer side)',
      input: 'Input tokens', output: 'Metered output tokens', cacheRead: 'Cache read', cacheWrite: 'Cache write',
      detail: 'Error detail'
    },
    description: 'Check what each upstream actually charged us and whether it should have. Failed requests are already free for users; if the upstream still billed them, export the details to claim a refund.',
    range: {
      d7: 'Last 7 days',
      d30: 'Last 30 days'
    },
    runNow: 'Check now',
    running: 'Checking…',
    lastChecked: 'Last checked: {time}',
    neverChecked: 'Not checked yet',
    runDone: 'Checked {count} upstream account(s)',
    stats: {
      userCharged: 'Charged to users',
      userChargedHint: 'What {count} site request(s) actually charged users',
      upstreamCharged: 'Upstream cost (per request)',
      upstreamChargedHint: 'Each site request\'s standard cost × the upstream rate, summed request by request',
      margin: 'Difference',
      marginHint: 'Charged to users − upstream cost',
      loss: 'Shortfall on undercharged requests',
      lossHint: '{count} request(s) charged users less than their upstream cost (waivers, partial charges)',
      lifetime: 'Lifetime waivers',
      lifetimeHint: 'Since the first recorded waiver (customer-side amounts, ignores the date filter)',
      paused: 'Auto-paused',
      pausedHint: 'Stopped after repeated failures; resumes automatically'
    },
    accounts: {
      title: 'Upstream accounts',
      subtitle: 'Per-request reconciliation of this site',
      empty: 'No site requests in the selected dates',
      emptyHint: 'Pick another date range, or check back once there is traffic.',
      balance: 'Upstream balance',
      basis: 'Summed request by request on this site: upstream cost = the request\'s standard cost × the upstream rate, compared with what that request charged the user. Only this site\'s requests count; other sites sharing the upstream are excluded.',
      rateUpstream: 'Upstream rate {rate} (billing probe)',
      rateAccount: 'Upstream rate {rate} (local account multiplier)',
      okPill: 'No undercharges',
      lossPill: '{count} undercharged',
      userCharged: 'Charged to users',
      upstreamCharged: 'Upstream cost (per request)',
      margin: 'Difference',
      siteRequests: 'Site requests',
      loss: 'Shortfall',
      requestCount: '{count} request(s)',
      waivedUser: 'Waived from users (ledger)',
      cut: 'Sent upstream, no usage received',
      keyBill: 'Reference: the upstream key bill (for the {days} day(s) fetched) shows {amount} for {count} request(s). It covers the whole key, including other sites sharing it, and is not used for per-request reconciliation.',
      keyBillColumn: 'Key bill (reference)',
      showDetail: 'Show daily details',
      hideDetail: 'Hide details',
      recheck: 'Refresh upstream bill',
      date: 'Date',
      conclusion: 'Result'
    },
    verdict: {
      ok: 'No significant difference found',
      mismatch: 'Overcharge to review',
      partial: 'Today in progress',
      noLocal: 'No local records',
      noData: 'No data'
    },
    anomalies: {
      title: 'Failed requests',
      subtitle: 'These requests failed and users were not charged; the upstream may still have billed us',
      empty: 'No failed requests',
      emptyHint: 'Nothing needs attention for the current filter.',
      allAccounts: 'All upstream accounts',
      allKinds: 'All anomaly types',
      time: 'Time',
      account: 'Upstream account',
      userId: 'Customer ID',
      filterUser: 'Apply filter',
      what: 'What happened',
      usage: 'Upstream usage',
      upstreamCost: 'Upstream cost (upstream basis)',
      waived: 'Waived for user',
      status: 'Status',
      copy: 'Copy request IDs',
      copied: 'Copied',
      requestId: 'Request ID',
      upstreamRequestId: 'Upstream request ID',
      selected: '{count} selected',
      selectAll: 'Select all records on this page',
      selectRow: 'Select record {id}',
      clear: 'Clear selection',
      exportCsv: 'Export CSV',
      updated: 'Updated {count} record(s)',
      prev: 'Previous',
      next: 'Next',
      page: 'Page {page} of {pages}, {total} total'
    },
    filter: {
      open: 'Open',
      disputed: 'Disputed',
      resolved: 'Resolved',
      ignored: 'Ignored',
      all: 'All'
    },
    handling: {
      title: 'Review',
      batch: 'Review selected',
      selectStatus: 'Select a status',
      note: 'Review note',
      effect: 'Saving updates the audit status and note only. It does not adjust customer balances or send a dispute.'
    },
    share: {
      title: 'Customer screenshot preview',
      heading: 'Customer billing review',
      count: '{count} record(s) in this preview',
      fields: { time: 'Time', model: 'Model', reason: 'Reason', waived: 'Amount waived', requestId: 'Site request ID', charged: 'Site charge', delivered: 'Output tokens confirmed written' },
      reasons: {
        disconnect_timing_exceeded: 'Wait limit reached, charge waived',
        disconnect_timing_review: 'Disconnect under review, charge held',
        disconnect_timing_input_only: 'Disconnected within limits, verified input and cache only',
        disconnect_timing_verified: 'Disconnected within limits, verified usage billed',
        waived_upstream_incomplete: 'Response ended early',
        waived_client_gone: 'Disconnected before receiving a response',
        waived_unverified_usage: 'Disconnected mid-response, output usage unverified',
        waived_verified_usage: 'Disconnected mid-response',
        upstream_error_event: 'Request failed',
        cut_without_usage: 'Request not completed',
        other: 'Request anomaly'
      }
    },
    policy: {
      title: 'Disconnect waivers',
      scope: 'Claude Messages streams qualify for a full disconnect waiver at 60 seconds from gateway ingress to first content or a 45-second content gap. Queueing and retries count. Heartbeats do not reset either timer.',
      legacy: 'Use the previous waiver options for new requests',
      waive_before_content: 'Disconnected before any content arrived',
      waive_unverified_output: 'Disconnected after receiving some content, with unverified output usage',
      waive_verified_output: 'Disconnected with verified delivered output usage',
      effect: 'Within both limits, a confirmed peer disconnect bills verified input, cache, and verified output written to the connection. Ambiguous disconnects are held for review. Upstream failures are waived. Historical waivers retain their original amounts.',
      retry: 'Reload',
      saved: 'Disconnect waiver settings saved'
    },
    kind: {
      disconnect_timing_exceeded: 'Wait limit reached, charge waived',
      disconnect_timing_review: 'Disconnect under review, charge held',
      disconnect_timing_input_only: 'Within limits, input and cache only',
      disconnect_timing_verified: 'Within limits, verified usage billed',
      waived_unverified_usage: 'Client disconnected; unverifiable output was waived',
      waived_verified_usage: 'Client disconnected; verified usage was waived',
      waived_upstream_incomplete: 'Upstream dropped mid-stream; user did not get a full reply',
      waived_client_gone: 'Downstream connection closed before the gateway wrote content',
      upstream_error_event: 'Upstream returned an error (e.g. out of balance)',
      cut_without_usage: 'Sent upstream, ended before any usage arrived (upstream may still bill)'
    },
    usage: {
      cacheWrite: 'cache write {n}',
      output: 'output {n}',
      input: 'input {n}',
      none: '—'
    },
    paused: {
      title: 'Auto-paused accounts',
      since: 'Paused {time}',
      nextProbe: 'Next probe {time}',
      attempts: '{count} probe(s)',
      noAvailable: 'Upstream has no available accounts',
      quota: 'Upstream quota / balance exhausted'
    },
    help: {
      title: 'Where do these numbers come from?',
      line1: '"Upstream charged" comes from the upstream sub2api /v1/usage daily bill; "Expected" = our recorded standard cost × the upstream rate.',
      line2: 'A day is flagged when the upstream charged clearly more than expected or counted more requests than we did. Accounts sharing an upstream key are reconciled together. Today is only judged tomorrow.',
      line3: 'When a request fails (upstream dropped, user left before any content, upstream error) users are not charged and the request is listed here so you can export it to the upstream.'
    }
  }
}
