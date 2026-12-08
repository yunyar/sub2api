import type { SiteRequestReconciliation, UpstreamBillingReconciliation } from '@/api/admin/upstreamBilling'

// 所有金额统一为「上游计费口径」：上游标准成本 × 上游当天实际倍率，
// 也就是上游从余额里实际扣掉的钱。上游倍率与本地约定一致，不再换算到本站售价。

export type Verdict = 'ok' | 'mismatch' | 'partial' | 'noLocal' | 'noData'

export interface DayView {
  date: string
  verdict: Verdict
  /** 上游实扣 */
  charged: number
  /** 按我方用量记录应扣（我方标准成本 × 上游倍率） */
  shouldPay: number
  /** 上游实扣 − 应扣，可能为负 */
  diff: number
  /** 上游多扣：只统计被判定为有差异的日期（容差内的小波动不算） */
  overcharge: number
  upstreamRequests: number
  localRequests: number
  /** 上游比我方多出的请求数（没有对应的本地用量记录） */
  extraRequests: number
  waivedRequests: number
  /** 免扣请求在上游的成本（已计入应扣，只是没向用户收取） */
  waivedUpstream: number
  /** 我方已发往上游、没拿到用量就结束的请求 */
  cutRequests: number
  rate: number | null
  message: string
}

export interface AccountView {
  accountId: number
  memberIds: number[]
  name: string
  verdict: Verdict
  balance: number | null
  charged: number
  shouldPay: number
  overcharge: number
  upstreamRequests: number
  localRequests: number
  extraRequests: number
  waivedRequests: number
  waivedUpstream: number
  cutRequests: number
  rate: number | null
  checkedAt: string | null
  days: DayView[]
}

const STATUS_VERDICT: Record<string, Verdict> = {
  ok: 'ok',
  mismatch: 'mismatch',
  // 旧版本的「倍率不符」：上游倍率与本地一致后不再单独判定。
  rate_mismatch: 'ok',
  in_progress: 'partial',
  no_local_usage: 'noLocal'
}

const VERDICT_SEVERITY: Verdict[] = ['noLocal', 'mismatch', 'ok', 'partial', 'noData']

export function verdictFromStatus(status: string): Verdict {
  return STATUS_VERDICT[status] ?? 'noData'
}

export function dayRate(r: UpstreamBillingReconciliation): number | null {
  if (r.upstream_rate != null && r.upstream_rate > 0) return r.upstream_rate
  if (r.upstream_cost > 0) return r.upstream_actual_cost / r.upstream_cost
  if (r.expected_rate != null && r.expected_rate > 0) return r.expected_rate
  return null
}

export function toDayView(r: UpstreamBillingReconciliation): DayView {
  const rate = dayRate(r)
  const shouldPay = r.should_pay ?? r.local_cost * (rate ?? 1)
  const diff = r.upstream_actual_cost - shouldPay
  const verdict = verdictFromStatus(r.status)
  return {
    date: r.usage_date,
    verdict,
    charged: r.upstream_actual_cost,
    shouldPay,
    diff,
    overcharge: verdict === 'mismatch' || verdict === 'noLocal' ? Math.max(0, diff) : 0,
    upstreamRequests: r.upstream_requests,
    localRequests: r.local_requests,
    extraRequests: Math.max(0, r.upstream_requests - r.local_requests),
    waivedRequests: r.local_waived_requests,
    waivedUpstream: r.waived_upstream_cost ?? r.local_waived_cost * (rate ?? 1),
    cutRequests: r.cut_requests ?? 0,
    rate,
    message: r.message
  }
}

function worstVerdict(verdicts: Verdict[]): Verdict {
  if (verdicts.length === 0) return 'noData'
  for (const v of VERDICT_SEVERITY) {
    if (verdicts.includes(v)) return v
  }
  return 'noData'
}

/** 每个上游（同一「上游地址 + key」）一张卡片。金额只统计已结束的自然日。 */
export function buildAccountViews(rows: UpstreamBillingReconciliation[]): AccountView[] {
  const groups = new Map<number, UpstreamBillingReconciliation[]>()
  for (const r of rows) {
    const list = groups.get(r.account_id) ?? []
    list.push(r)
    groups.set(r.account_id, list)
  }
  const views: AccountView[] = []
  for (const [accountId, list] of groups) {
    const sorted = [...list].sort((a, b) => b.usage_date.localeCompare(a.usage_date))
    const days = sorted.map(toDayView)
    const done = days.filter((d) => d.verdict !== 'partial')
    const sum = (f: (d: DayView) => number) => done.reduce((acc, d) => acc + f(d), 0)
    const members = sorted.find((r) => r.member_account_ids?.length)?.member_account_ids ?? [accountId]
    const balanceRow = sorted.find((r) => r.upstream_balance != null)
    views.push({
      accountId,
      memberIds: [...members],
      name: sorted[0]?.account_name || `#${accountId}`,
      verdict: worstVerdict((done.length ? done : days).map((d) => d.verdict)),
      balance: balanceRow?.upstream_balance ?? null,
      charged: sum((d) => d.charged),
      shouldPay: sum((d) => d.shouldPay),
      overcharge: sum((d) => d.overcharge),
      upstreamRequests: sum((d) => d.upstreamRequests),
      localRequests: sum((d) => d.localRequests),
      extraRequests: sum((d) => d.extraRequests),
      waivedRequests: sum((d) => d.waivedRequests),
      waivedUpstream: sum((d) => d.waivedUpstream),
      cutRequests: sum((d) => d.cutRequests),
      rate: days.find((d) => d.rate != null)?.rate ?? null,
      checkedAt: sorted.reduce<string | null>((latest, r) => (!latest || r.checked_at > latest ? r.checked_at : latest), null),
      days
    })
  }
  const severity = (v: Verdict) => VERDICT_SEVERITY.indexOf(v)
  return views.sort((a, b) => severity(a.verdict) - severity(b.verdict) || b.overcharge - a.overcharge || a.accountId - b.accountId)
}

/** 每个本地账号对应的上游倍率，用于把单笔请求的标准成本换算到上游口径。 */
export function rateByAccount(rows: UpstreamBillingReconciliation[]): Map<number, number> {
  const out = new Map<number, number>()
  const sorted = [...rows].sort((a, b) => b.usage_date.localeCompare(a.usage_date))
  for (const r of sorted) {
    const rate = dayRate(r)
    if (rate == null) continue
    for (const id of r.member_account_ids?.length ? r.member_account_ids : [r.account_id]) {
      if (!out.has(id)) out.set(id, rate)
    }
  }
  return out
}

// ---- 本站请求逐条对账 ----

export interface SiteDayView {
  date: string
  requests: number
  userCharged: number
  upstreamCharged: number
  margin: number
  lossRequests: number
  lossAmount: number
  waivedRequests: number
  waivedUserAmount: number
  cutRequests: number
  keyBillActual: number | null
  keyBillRequests: number | null
}

export interface SiteUpstreamView {
  accountId: number
  memberIds: number[]
  name: string
  rate: number
  rateSource: string
  requests: number
  userCharged: number
  upstreamCharged: number
  margin: number
  lossRequests: number
  lossAmount: number
  waivedRequests: number
  waivedUserAmount: number
  cutRequests: number
  /** 已拉取到上游 key 账单的日期合计（参考）；一天都没有时为 null */
  keyBillActual: number | null
  keyBillRequests: number | null
  keyBillDays: number
  days: SiteDayView[]
}

/** 每个上游一张卡片：本站请求逐条累计的上游扣额 vs 用户扣款。 */
export function buildSiteViews(rows: SiteRequestReconciliation[]): SiteUpstreamView[] {
  const groups = new Map<number, SiteRequestReconciliation[]>()
  for (const r of rows) {
    const list = groups.get(r.account_id) ?? []
    list.push(r)
    groups.set(r.account_id, list)
  }
  const views: SiteUpstreamView[] = []
  for (const [accountId, list] of groups) {
    const sorted = [...list].sort((a, b) => b.usage_date.localeCompare(a.usage_date))
    const days: SiteDayView[] = sorted.map((r) => ({
      date: r.usage_date,
      requests: r.requests,
      userCharged: r.user_charged,
      upstreamCharged: r.upstream_charged,
      margin: r.margin,
      lossRequests: r.loss_requests,
      lossAmount: r.loss_amount,
      waivedRequests: r.waived_requests,
      waivedUserAmount: r.waived_user_amount,
      cutRequests: r.cut_requests,
      keyBillActual: r.key_bill_actual ?? null,
      keyBillRequests: r.key_bill_requests ?? null
    }))
    const sum = (f: (d: SiteDayView) => number) => days.reduce((acc, d) => acc + f(d), 0)
    const billed = days.filter((d) => d.keyBillActual != null)
    views.push({
      accountId,
      memberIds: [...(sorted[0]?.member_account_ids?.length ? sorted[0].member_account_ids : [accountId])],
      name: sorted[0]?.account_name || `#${accountId}`,
      rate: sorted[0]?.rate ?? 1,
      rateSource: sorted[0]?.rate_source ?? '',
      requests: sum((d) => d.requests),
      userCharged: sum((d) => d.userCharged),
      upstreamCharged: sum((d) => d.upstreamCharged),
      margin: sum((d) => d.margin),
      lossRequests: sum((d) => d.lossRequests),
      lossAmount: sum((d) => d.lossAmount),
      waivedRequests: sum((d) => d.waivedRequests),
      waivedUserAmount: sum((d) => d.waivedUserAmount),
      cutRequests: sum((d) => d.cutRequests),
      keyBillActual: billed.length ? billed.reduce((acc, d) => acc + (d.keyBillActual ?? 0), 0) : null,
      keyBillRequests: billed.length ? billed.reduce((acc, d) => acc + (d.keyBillRequests ?? 0), 0) : null,
      keyBillDays: billed.length,
      days
    })
  }
  return views.sort((a, b) => b.lossAmount - a.lossAmount || b.upstreamCharged - a.upstreamCharged || a.accountId - b.accountId)
}

/** 本站每个账号对应的上游倍率（用于把单笔请求标准成本换算为上游扣额）。 */
export function siteRateByAccount(rows: SiteRequestReconciliation[]): Map<number, number> {
  const out = new Map<number, number>()
  for (const r of rows) {
    for (const id of r.member_account_ids?.length ? r.member_account_ids : [r.account_id]) {
      if (!out.has(id)) out.set(id, r.rate)
    }
  }
  return out
}

export function needsAttention(v: Verdict): boolean {
  return v === 'mismatch' || v === 'noLocal'
}

export function siteSum(amounts: (number | null | undefined)[]): number | null {
  return amounts.length && amounts.every((n): n is number => n != null)
    ? amounts.reduce((sum, n) => sum + n, 0)
    : null
}

export function formatMoney(v: number | null | undefined, digits = 2): string {
  if (v == null || Number.isNaN(v)) return '—'
  const sign = v < 0 ? '-' : ''
  return `${sign}$${Math.abs(v).toLocaleString('en-US', { minimumFractionDigits: digits, maximumFractionDigits: digits })}`
}

export function signedMoney(v: number): string {
  if (Math.abs(v) < 0.005) return formatMoney(0)
  return (v > 0 ? '+' : '') + formatMoney(v)
}

export function formatCount(n: number | null | undefined, locale: string): string {
  if (n == null) return '—'
  const zh = locale.startsWith('zh')
  if (zh) {
    if (Math.abs(n) >= 1e8) return `${(n / 1e8).toFixed(1)}亿`
    if (Math.abs(n) >= 1e4) return `${(n / 1e4).toFixed(1)}万`
    return n.toLocaleString('zh-CN')
  }
  if (Math.abs(n) >= 1e6) return `${(n / 1e6).toFixed(1)}M`
  if (Math.abs(n) >= 1e3) return `${(n / 1e3).toFixed(1)}K`
  return n.toLocaleString('en-US')
}
