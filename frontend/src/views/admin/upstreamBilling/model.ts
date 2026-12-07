import type { UpstreamBillingReconciliation } from '@/api/admin/upstreamBilling'

export type Verdict = 'ok' | 'mismatch' | 'rate' | 'partial' | 'noLocal' | 'noData'

export interface DayView {
  date: string
  verdict: Verdict
  charged: number
  shouldPay: number | null
  diff: number | null
  upstreamRequests: number
  localRequests: number
  waivedRequests: number
  message: string
  siteActual: number | null
  siteWaived: number | null
  siteVarianceEstimate: number | null
}

export interface AccountView {
  accountId: number
  name: string
  verdict: Verdict
  balance: number | null
  charged: number | null
  shouldPay: number | null
  upstreamRequests: number
  localRequests: number
  observedRate: number | null
  expectedRate: number | null
  waivedRequests: number
  checkedAt: string | null
  days: DayView[]
  siteActual: number | null
  siteWaived: number | null
  siteVarianceEstimate: number | null
}

const STATUS_VERDICT: Record<string, Verdict> = {
  ok: 'ok',
  mismatch: 'mismatch',
  rate_mismatch: 'rate',
  in_progress: 'partial',
  no_local_usage: 'noLocal'
}

const VERDICT_SEVERITY: Verdict[] = ['noLocal', 'mismatch', 'rate', 'ok', 'partial', 'noData']

export function verdictFromStatus(status: string): Verdict {
  return STATUS_VERDICT[status] ?? 'noData'
}

export function toDayView(r: UpstreamBillingReconciliation): DayView {
  const verdict = verdictFromStatus(r.status)
  const shouldPay = verdict !== 'noLocal' && verdict !== 'noData' && r.expected_rate != null && r.expected_rate > 0
    ? r.local_cost * r.expected_rate
    : null
  const siteGross = siteSum([r.site_actual_cost, r.site_waived_cost])
  // Daily upstream statements have no customer/group attribution. Reweight each
  // day's relative variance by that same day's site charges before waivers.
  const siteVarianceEstimate = shouldPay != null && shouldPay > 0 && siteGross != null
    ? (r.upstream_actual_cost - shouldPay) / shouldPay * siteGross
    : null
  return {
    date: r.usage_date,
    siteActual: r.site_actual_cost ?? null,
    siteWaived: r.site_waived_cost ?? null,
    siteVarianceEstimate,
    verdict,
    charged: r.upstream_actual_cost,
    shouldPay,
    diff: shouldPay == null ? null : r.upstream_actual_cost - shouldPay,
    upstreamRequests: r.upstream_requests,
    localRequests: r.local_requests,
    waivedRequests: r.local_waived_requests,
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

/** 只用已结束的自然日计算金额与结论。 */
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
    const doneRows = sorted.filter((r) => verdictFromStatus(r.status) !== 'partial')
    const sum = (f: (d: DayView) => number) => done.reduce((acc, d) => acc + f(d), 0)
    const upstreamCost = doneRows.reduce((acc, r) => acc + r.upstream_cost, 0)
    const charged = sum((d) => d.charged)
    const shouldPay = done.length && done.every((d) => d.shouldPay != null)
      ? sum((d) => d.shouldPay ?? 0)
      : null
    const balanceRow = sorted.find((r) => r.upstream_balance != null)
    const expected = sorted.find((r) => r.expected_rate != null)?.expected_rate ?? null
    views.push({
      accountId,
      siteActual: siteSum(done.map(d => d.siteActual)),
      siteWaived: siteSum(done.map(d => d.siteWaived)),
      siteVarianceEstimate: siteSum(done.map(d => d.siteVarianceEstimate)),
      name: sorted[0]?.account_name || `#${accountId}`,
      verdict: worstVerdict((done.length ? done : days).map((d) => d.verdict)),
      balance: balanceRow?.upstream_balance ?? null,
      charged: done.length ? charged : null,
      shouldPay,
      upstreamRequests: sum((d) => d.upstreamRequests),
      localRequests: sum((d) => d.localRequests),
      observedRate: upstreamCost > 0 ? charged / upstreamCost : null,
      expectedRate: expected,
      waivedRequests: sum((d) => d.waivedRequests),
      checkedAt: sorted.reduce<string | null>((latest, r) => (!latest || r.checked_at > latest ? r.checked_at : latest), null),
      days
    })
  }
  const severity = (v: Verdict) => VERDICT_SEVERITY.indexOf(v)
  return views.sort((a, b) => severity(a.verdict) - severity(b.verdict) || a.accountId - b.accountId)
}

export function needsAttention(v: Verdict): boolean {
  return v === 'mismatch' || v === 'rate' || v === 'noLocal'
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
