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
      overcharge: 'Upstream overcharge',
      overchargeHint: 'On flagged days, upstream charges above what our records expect (completed days)',
      waived: 'Upstream cost of waived requests',
      waivedHint: '{count} request(s) the upstream billed and we did not charge users for',
      cut: 'Sent but no usage received',
      cutHint: 'Completed-day requests sent upstream that ended before any usage arrived; the upstream may still bill them',
      attention: 'Upstreams needing attention',
      attentionHint: '{total} upstream account(s) in total',
      paused: 'Auto-paused',
      pausedHint: 'Stopped after repeated failures; resumes automatically'
    },
    accounts: {
      title: 'Upstream accounts',
      subtitle: 'Daily comparison of upstream bills with our records',
      empty: 'No upstream accounts to check yet',
      emptyHint: 'Only upstreams that are sub2api instances (upstream billing probe OK) can be checked automatically. Try "Check now".',
      balance: 'Upstream balance',
      charged: 'Upstream charged',
      shouldPay: 'Expected from our records',
      overcharge: 'Upstream overcharge',
      waived: 'Waived requests (billed upstream)',
      requestCount: '{count} request(s)',
      merged: '{count} accounts share this upstream key and are reconciled together',
      basis: 'All amounts use the upstream billing basis: charged comes from the upstream bill; expected = our usage records × the upstream rate; overcharge = the difference.',
      extraNote: 'The upstream recorded {count} more request(s) than we did. In the same period {cut} request(s) were sent upstream but ended before any usage arrived; export them from Request anomalies to review.',
      requests: 'Requests',
      upstream: 'Upstream',
      ours: 'Ours',
      days: 'Daily status',
      showDetail: 'Show daily details',
      hideDetail: 'Hide details',
      recheck: 'Re-check',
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
