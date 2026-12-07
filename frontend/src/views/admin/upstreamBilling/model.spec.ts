import { describe, expect, it } from 'vitest'
import type { UpstreamBillingReconciliation } from '@/api/admin/upstreamBilling'
import { buildAccountViews, toDayView } from './model'

function row(overrides: Partial<UpstreamBillingReconciliation> = {}): UpstreamBillingReconciliation {
  return {
    account_id: 170,
    usage_date: '2026-12-05',
    upstream_requests: 12,
    upstream_cost: 10,
    upstream_actual_cost: 4,
    local_requests: 10,
    local_cost: 8,
    local_waived_requests: 1,
    local_waived_cost: 2,
    anomaly_requests: 1,
    observed_rate: 0.4,
    cost_diff: 2,
    request_diff: 2,
    overcharge_estimate: 0,
    status: 'mismatch',
    message: '',
    checked_at: '2026-12-06T01:00:00Z',
    ...overrides
  }
}

describe('upstream billing audit amounts', () => {
  it('uses historical site charges and sums variances day by day', () => {
    const today = row({ status: 'in_progress', site_actual_cost: 900, site_waived_cost: 100 })
    const one = row({ expected_rate: 0.25, site_actual_cost: 12, site_waived_cost: 4 })
    const two = row({ expected_rate: 1, site_actual_cost: 5, site_waived_cost: 3 })
    const [account] = buildAccountViews([one, two, today])
    expect(account).toMatchObject({ siteActual: 17, siteWaived: 7, siteVarianceEstimate: 12 })
    expect(toDayView(row()).siteActual).toBeNull()
    expect(buildAccountViews([one, row()])[0].siteVarianceEstimate).toBeNull()
    expect(toDayView(row({ site_actual_cost: 0, site_waived_cost: 0 })).siteActual).toBe(0)
  })
  it('does not substitute the observed rate for an unknown expected rate', () => {
    const day = toDayView(row())
    expect(day.verdict).toBe('mismatch')
    expect(day.charged).toBe(4)
    expect(day.shouldPay).toBeNull()
    expect(day.diff).toBeNull()
  })

  it('excludes the open day from totals while keeping the latest balance', () => {
    const [account] = buildAccountViews([
      row({ expected_rate: 0.5 }),
      row({ usage_date: '2026-12-06', status: 'in_progress', upstream_actual_cost: 9, upstream_balance: 15 })
    ])
    expect(account).toMatchObject({ balance: 15, charged: 4, shouldPay: 4, waivedRequests: 1 })
    expect(account?.days).toHaveLength(2)
  })

  it('does not use zero as the local estimate when there is no local evidence', () => {
    const day = toDayView(row({ status: 'no_local_usage', local_requests: 0, local_cost: 0, expected_rate: 0.5 }))
    expect(day.shouldPay).toBeNull()
    expect(day.diff).toBeNull()
  })
})
