import { describe, expect, it } from 'vitest'
import type { UpstreamBillingReconciliation } from '@/api/admin/upstreamBilling'
import { buildAccountViews, buildSiteViews, rateByAccount, siteRateByAccount, toDayView } from './model'

function row(overrides: Partial<UpstreamBillingReconciliation> = {}): UpstreamBillingReconciliation {
  return {
    account_id: 166,
    usage_date: '2026-12-07',
    upstream_requests: 158037,
    upstream_cost: 13126.03,
    upstream_actual_cost: 10500.83,
    local_requests: 155598,
    local_cost: 12342.85,
    local_waived_requests: 323,
    local_waived_cost: 111.51,
    anomaly_requests: 323,
    observed_rate: 0.8,
    cost_diff: 0,
    request_diff: 0,
    overcharge_estimate: 0,
    status: 'mismatch',
    message: '',
    checked_at: '2026-12-08T01:00:00Z',
    ...overrides
  }
}

describe('upstream billing audit amounts (upstream basis)', () => {
  it('compares upstream charges and waivers on the same upstream basis', () => {
    const day = toDayView(row({ cut_requests: 2100, upstream_rate: 0.8 }))
    expect(day.shouldPay).toBeCloseTo(9874.28, 2)
    expect(day.overcharge).toBeCloseTo(626.55, 2)
    // 免扣请求只按上游口径展示：标准成本 × 上游倍率，不再混用本站售价。
    expect(day.waivedUpstream).toBeCloseTo(89.208, 3)
    expect(day.extraRequests).toBe(2439)
    expect(day.cutRequests).toBe(2100)
  })

  it('prefers the amounts computed by the server', () => {
    const day = toDayView(row({ upstream_rate: 0.8, should_pay: 9000, waived_upstream_cost: 1.5 }))
    expect(day.shouldPay).toBe(9000)
    expect(day.diff).toBeCloseTo(1500.83, 2)
    expect(day.waivedUpstream).toBe(1.5)
  })

  it('never reports an upstream undercharge as an overcharge', () => {
    const day = toDayView(row({ upstream_cost: 90, local_cost: 100, upstream_actual_cost: 72, observed_rate: 0.8 }))
    expect(day.diff).toBeCloseTo(-8, 6)
    expect(day.overcharge).toBe(0)
  })

  it('excludes the open day from totals while keeping the latest balance and merged members', () => {
    const [account] = buildAccountViews([
      row({ account_id: 170, member_account_ids: [170, 171], account_name: 'ccmax + ccmax (Fable)', usage_date: '2026-12-06', upstream_requests: 10, local_requests: 10, upstream_cost: 10, local_cost: 10, upstream_actual_cost: 7, observed_rate: 0.7, local_waived_requests: 0, local_waived_cost: 0, status: 'ok' }),
      row({ account_id: 170, member_account_ids: [170, 171], usage_date: '2026-12-08', status: 'in_progress', upstream_actual_cost: 9, upstream_balance: 15 })
    ])
    expect(account).toMatchObject({ balance: 15, charged: 7, overcharge: 0, waivedRequests: 0, memberIds: [170, 171], verdict: 'ok' })
    expect(account.shouldPay).toBeCloseTo(7, 6)
    expect(account.days).toHaveLength(2)
  })

  it('treats legacy rate mismatches as matched because the rates are identical', () => {
    expect(toDayView(row({ status: 'rate_mismatch' })).verdict).toBe('ok')
  })

  it('maps every merged account to its upstream rate', () => {
    const rates = rateByAccount([
      row({ account_id: 170, member_account_ids: [170, 171], usage_date: '2026-12-06', upstream_cost: 10, upstream_actual_cost: 7, observed_rate: undefined }),
      row({ account_id: 166, usage_date: '2026-12-07' })
    ])
    expect(rates.get(171)).toBeCloseTo(0.7, 6)
    expect(rates.get(166)).toBeCloseTo(10500.83 / 13126.03, 6)
  })
})

describe('site per-request reconciliation', () => {
  const site = (overrides: Record<string, unknown> = {}) => ({
    account_id: 170, member_account_ids: [170, 171], account_name: 'ccmax + ccmax (Fable)', usage_date: '2026-12-07', rate: 0.7,
    rate_source: 'upstream_probe', requests: 10, user_charged: 80, upstream_charged: 7, margin: 73, loss_requests: 1, loss_amount: 0.5,
    waived_requests: 1, waived_user_amount: 8, cut_requests: 2, key_bill_actual: 50, key_bill_requests: 900, ...overrides
  })

  it('sums each upstream across days and keeps the key bill only as a reference', () => {
    const [view] = buildSiteViews([site(), site({ usage_date: '2026-12-08', requests: 5, user_charged: 40, upstream_charged: 3.5, margin: 36.5, loss_requests: 0, loss_amount: 0, key_bill_actual: 20, key_bill_requests: 300 })])
    expect(view).toMatchObject({ accountId: 170, memberIds: [170, 171], requests: 15, userCharged: 120, lossRequests: 1, cutRequests: 4, keyBillActual: 70, keyBillRequests: 1200 })
    expect(view.upstreamCharged).toBeCloseTo(10.5, 6)
    expect(view.margin).toBeCloseTo(109.5, 6)
    expect(view.days.map((d) => d.date)).toEqual(['2026-12-08', '2026-12-07'])
  })

  it('sums the key bill only over the days that have one', () => {
    const [view] = buildSiteViews([site(), site({ usage_date: '2026-12-08', key_bill_actual: undefined, key_bill_requests: undefined })])
    expect(view).toMatchObject({ keyBillActual: 50, keyBillRequests: 900, keyBillDays: 1 })
    const [none] = buildSiteViews([site({ key_bill_actual: undefined, key_bill_requests: undefined })])
    expect(none.keyBillActual).toBeNull()
  })

  it('maps merged accounts to the upstream rate', () => {
    const rates = siteRateByAccount([site()])
    expect(rates.get(171)).toBe(0.7)
  })
})
