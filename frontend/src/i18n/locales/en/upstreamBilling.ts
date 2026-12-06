export default {
  nav: {
    upstreamBilling: 'Upstream Billing Audit'
  },
  adminUpstreamBilling: {
    title: 'Upstream Billing Audit',
    description: 'Review requests the upstream may have billed abnormally and reconcile daily against upstream bills. Downstream users were not charged for these requests.',
    tabs: {
      reconcile: 'Daily reconciliation',
      anomalies: 'Anomaly ledger',
      autoPause: 'Auto-paused accounts'
    },
    filters: {
      account: 'Account ID',
      startDate: 'Start date',
      endDate: 'End date',
      status: 'Status',
      kind: 'Type',
      all: 'All',
      onlyIssue: 'Issues only',
      search: 'Search'
    },
    actions: {
      runAll: 'Reconcile all accounts now',
      runOne: 'Reconcile this account',
      markDisputed: 'Mark disputed',
      markResolved: 'Mark resolved',
      markIgnored: 'Ignore',
      reopen: 'Reopen',
      exportCsv: 'Export CSV'
    },
    reconcile: {
      date: 'Date',
      account: 'Account',
      upstreamRequests: 'Upstream requests',
      localRequests: 'Local requests',
      upstreamCost: 'Upstream standard cost',
      localCost: 'Local standard cost',
      upstreamActual: 'Upstream charged',
      rate: 'Observed / agreed rate',
      waived: 'Waived locally',
      overcharge: 'Claimable (est.)',
      balance: 'Upstream balance',
      status: 'Status',
      message: 'Details',
      empty: 'No reconciliation data. Only sub2api-compatible upstream accounts whose upstream billing probe succeeds are reconciled.',
      runDone: 'Reconciled {count} account(s)'
    },
    anomalies: {
      time: 'Time',
      account: 'Account',
      request: 'Request / upstream request',
      model: 'Model',
      kind: 'Type',
      tokens: 'Tokens (input / output / cache write / cache read)',
      estCost: 'Upstream cost (est.)',
      waived: 'Waived downstream',
      status: 'Status',
      detail: 'Details',
      summaryTitle: 'Summary by account',
      requests: 'Requests',
      empty: 'No anomalies',
      updated: 'Updated {count} record(s)',
      selectFirst: 'Select records first'
    },
    kind: {
      waived_upstream_incomplete: 'Upstream stream incomplete (waived)',
      waived_client_gone: 'Client left before content (waived)',
      upstream_error_event: 'Upstream in-stream error event'
    },
    status: {
      open: 'Open',
      disputed: 'Disputed',
      resolved: 'Resolved',
      ignored: 'Ignored',
      ok: 'Matched',
      mismatch: 'Upstream overbilled',
      rate_mismatch: 'Rate mismatch',
      in_progress: 'Day in progress',
      no_local_usage: 'No local usage'
    },
    autoPause: {
      account: 'Account ID',
      kind: 'Reason',
      pausedAt: 'Paused at',
      nextProbe: 'Next probe',
      attempts: 'Probe attempts',
      empty: 'No accounts are auto-paused',
      kindNoAvailable: 'Upstream has no available accounts',
      kindQuota: 'Upstream quota / balance limited'
    }
  }
}
