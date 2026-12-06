export default {
  nav: {
    upstreamBilling: 'Upstream Billing Audit'
  },
  adminUpstreamBilling: {
    views: { accounts: 'Daily accounts', anomalies: 'Request anomalies' },
    loadFailed: 'Could not load data. Refresh to try again.',
    title: 'Upstream Billing Audit',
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
      closedDays: 'Completed days only',
      waived: 'Waived for users',
      waivedHint: 'From recorded billing waivers',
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
      shouldPay: 'Local estimate',
      diff: 'Estimated difference',
      requests: 'Requests',
      upstream: 'Upstream',
      ours: 'Ours',
      rate: 'Billing rate',
      actual: 'Actual',
      agreed: 'Agreed',
      unknown: 'Unknown',
      days: 'Daily status',
      showDetail: 'Show daily details',
      hideDetail: 'Hide details',
      recheck: 'Re-check',
      date: 'Date',
      conclusion: 'Result',
      waivedNote: '{count} request(s) with recorded customer waivers'
    },
    verdict: {
      ok: 'No significant difference found',
      mismatch: 'Difference to review',
      rate: 'Rate mismatch',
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
      time: 'Time',
      account: 'Upstream account',
      what: 'What happened',
      usage: 'Upstream usage',
      upstreamCost: 'Upstream may charge',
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
      exportCsv: 'Export page CSV',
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
    action: {
      disputed: 'Mark disputed',
      resolved: 'Mark resolved',
      ignored: 'Ignore',
      open: 'Reopen'
    },
    kind: {
      waived_unverified_usage: 'Client disconnected; unverifiable output was waived',
      waived_upstream_incomplete: 'Upstream dropped mid-stream; user did not get a full reply',
      waived_client_gone: 'User gave up before receiving any content',
      upstream_error_event: 'Upstream returned an error (e.g. out of balance)'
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
      line1: '"Upstream charged" comes from the upstream sub2api /v1/usage daily bill; "Expected" = our recorded standard cost × the agreed rate.',
      line2: 'A day is flagged when the upstream charged clearly more than expected, counted more requests than we did, or used a higher rate than agreed. Today is only judged tomorrow.',
      line3: 'When a request fails (upstream dropped, user left before any content, upstream error) users are not charged and the request is listed here so you can export it to the upstream.'
    }
  }
}
